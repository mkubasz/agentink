package report

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	kdomain "github.com/mkubasz/agentink/internal/knowledge/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

var safeGitRefRe = regexp.MustCompile(`^[A-Za-z0-9._/~^-]{1,80}$`)

func normalizeGitRefs(fromRef, toRef string) (string, string, error) {
	from := strings.TrimSpace(fromRef)
	to := strings.TrimSpace(toRef)

	if to == "" {
		to = "HEAD"
	}

	if from != "" {
		if strings.HasPrefix(from, "-") || !safeGitRefRe.MatchString(from) {
			return "", "", fmt.Errorf("knowledge: invalid from_ref %q", from)
		}
	}

	if strings.HasPrefix(to, "-") || !safeGitRefRe.MatchString(to) {
		return "", "", fmt.Errorf("knowledge: invalid to_ref %q", to)
	}

	return from, to, nil
}

func collectProjectChanges(
	ctx context.Context,
	repoPath, fromRef, toRef, since string,
	specs []api.SpecSummary,
) (api.ReportChangeSummary, []string, []string) {
	summary := api.ReportChangeSummary{
		FromRef: fromRef,
		ToRef:   toRef,
		Specs:   summarizeReportSpecs(specs),
	}

	if strings.TrimSpace(repoPath) == "" {
		return summary, nil, nil
	}

	if _, err := os.Stat(filepath.Join(repoPath, ".git")); err != nil {
		cur := kdomain.DiscoverRepoComponents(repoPath)

		return summary, cur, cur
	}

	resolvedFrom := resolveDefaultFromRef(ctx, repoPath, fromRef)
	summary.FromRef = resolvedFrom
	summary.ToRef = toRef

	summary.RecentCommits = collectRecentCommits(ctx, repoPath, resolvedFrom, toRef, since)
	summary.CommitCount = len(summary.RecentCommits)

	addedSet, modSet, adrSet := collectDiffStats(ctx, repoPath, resolvedFrom, toRef, &summary)

	beforeMods, afterMods := resolveBeforeAfterModules(ctx, repoPath, resolvedFrom, toRef)
	applyModuleChangeSets(&summary, beforeMods, afterMods, addedSet, modSet, adrSet)

	return summary, beforeMods, afterMods
}

func resolveDefaultFromRef(ctx context.Context, repoPath, fromRef string) string {
	if fromRef != "" {
		return fromRef
	}

	if gitRefExists(ctx, repoPath, "HEAD~5") {
		return "HEAD~5"
	}

	if root, err := gitRun(ctx, repoPath, "rev-list", "--max-parents=0", "HEAD"); err == nil {
		if lines := strings.Fields(root); len(lines) > 0 {
			return lines[0]
		}
	}

	return ""
}

func collectRecentCommits(ctx context.Context, repoPath, fromRef, toRef, since string) []api.ReportCommit {
	logArgs := []string{"log", "--max-count=20", "--date=short", "--pretty=format:%h\t%ad\t%an\t%s"}
	if since != "" {
		logArgs = append(logArgs, "--since="+since)
	}

	if fromRef != "" && fromRef != toRef {
		logArgs = append(logArgs, fromRef+".."+toRef)
	} else {
		logArgs = append(logArgs, toRef)
	}

	out, err := gitRun(ctx, repoPath, logArgs...)
	if err != nil {
		return nil
	}

	var commits []api.ReportCommit

	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}

		parts := strings.SplitN(line, "\t", 4)
		if len(parts) < 4 {
			continue
		}

		commits = append(commits, api.ReportCommit{
			Hash:    parts[0],
			Date:    parts[1],
			Author:  parts[2],
			Subject: parts[3],
		})
	}

	return commits
}

func collectDiffStats(
	ctx context.Context,
	repoPath, fromRef, toRef string,
	summary *api.ReportChangeSummary,
) (addedSet, modSet, adrSet map[string]struct{}) {
	addedSet = make(map[string]struct{})
	modSet = make(map[string]struct{})
	adrSet = make(map[string]struct{})

	if fromRef == "" || fromRef == toRef {
		return addedSet, modSet, adrSet
	}

	out, err := gitRun(ctx, repoPath, "diff", "--name-status", fromRef, toRef)
	if err != nil {
		return addedSet, modSet, adrSet
	}

	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}

		status := fields[0]
		filePath := fields[len(fields)-1]
		mod := moduleOfPath(filePath)

		switch {
		case strings.HasPrefix(status, "A"):
			summary.FilesAdded++

			if mod != "" {
				addedSet[mod] = struct{}{}
			}

			if strings.HasPrefix(filePath, "docs/adr/") && strings.HasSuffix(filePath, ".md") {
				adrSet[filepath.Base(filePath)] = struct{}{}
			}
		case strings.HasPrefix(status, "D"):
			summary.FilesDeleted++
		default:
			summary.FilesModified++

			if mod != "" {
				modSet[mod] = struct{}{}
			}
		}
	}

	return addedSet, modSet, adrSet
}

func resolveBeforeAfterModules(ctx context.Context, repoPath, fromRef, toRef string) ([]string, []string) {
	beforeMods := listGitModulesAtRef(ctx, repoPath, fromRef)
	afterMods := listGitModulesAtRef(ctx, repoPath, toRef)

	if len(afterMods) == 0 {
		afterMods = kdomain.DiscoverRepoComponents(repoPath)
	}

	if len(beforeMods) == 0 {
		beforeMods = append([]string(nil), afterMods...)
	}

	return beforeMods, afterMods
}

func applyModuleChangeSets(
	summary *api.ReportChangeSummary,
	beforeMods, afterMods []string,
	addedSet, modSet, adrSet map[string]struct{},
) {
	beforeSet := toSet(beforeMods)
	afterSet := toSet(afterMods)

	for m := range afterSet {
		if _, existed := beforeSet[m]; !existed {
			summary.AddedModules = append(summary.AddedModules, m)
		} else if _, touched := modSet[m]; touched {
			summary.ModifiedModules = append(summary.ModifiedModules, m)
		} else if _, touched := addedSet[m]; touched {
			summary.ModifiedModules = append(summary.ModifiedModules, m)
		}
	}

	for m := range beforeSet {
		if _, still := afterSet[m]; !still {
			summary.RemovedModules = append(summary.RemovedModules, m)
		}
	}

	for adr := range adrSet {
		summary.AddedADRs = append(summary.AddedADRs, adr)
	}

	sort.Strings(summary.AddedModules)
	sort.Strings(summary.ModifiedModules)
	sort.Strings(summary.RemovedModules)
	sort.Strings(summary.AddedADRs)
}

func gitRefExists(ctx context.Context, repoPath, ref string) bool {
	_, err := gitRun(ctx, repoPath, "rev-parse", "--verify", "--quiet", ref)

	return err == nil
}

func gitRun(ctx context.Context, repoPath string, args ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "git", args...) //nolint:gosec // fixed git executable with safeGitRefRe-validated args, no shell
	cmd.Dir = repoPath

	var stdout bytes.Buffer

	cmd.Stdout = &stdout

	if err := cmd.Run(); err != nil {
		return "", err
	}

	return stdout.String(), nil
}

func listGitModulesAtRef(ctx context.Context, repoPath, ref string) []string {
	if ref == "" {
		return nil
	}

	out, err := gitRun(ctx, repoPath, "ls-tree", "-r", "--name-only", ref)
	if err != nil {
		return nil
	}

	seen := make(map[string]struct{})

	for _, line := range strings.Split(out, "\n") {
		if mod := moduleOfPath(strings.TrimSpace(line)); mod != "" {
			seen[mod] = struct{}{}
		}
	}

	mods := make([]string, 0, len(seen))
	for m := range seen {
		mods = append(mods, m)
	}

	sort.Strings(mods)

	return mods
}

func moduleOfPath(p string) string {
	p = filepath.ToSlash(strings.TrimSpace(p))

	parts := strings.Split(p, "/")
	if len(parts) < 2 {
		return ""
	}

	switch parts[0] {
	case "internal":
		if parts[1] == "platform" && len(parts) >= 3 {
			return "platform/" + parts[2]
		}

		if parts[1] == "arch" {
			return ""
		}

		return "internal/" + parts[1]
	case "cmd":
		return "cmd/" + parts[1]
	case "worker", kdomain.ComponentSandboxes, kdomain.ComponentContracts:
		return parts[0]
	case "packages", "apps", "services":
		return parts[0] + "/" + parts[1]
	default:
		return ""
	}
}

func summarizeReportSpecs(specs []api.SpecSummary) []api.ReportSpecChange {
	out := make([]api.ReportSpecChange, 0, min(len(specs), 25))
	for _, s := range specs {
		out = append(out, api.ReportSpecChange{
			SpecID:     s.ID,
			Title:      s.Title,
			Column:     s.Column,
			Status:     s.Status,
			TasksDone:  s.TasksDone,
			TasksTotal: s.TasksTotal,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Status != out[j].Status {
			return out[i].Status < out[j].Status
		}

		return out[i].SpecID < out[j].SpecID
	})

	return out
}
