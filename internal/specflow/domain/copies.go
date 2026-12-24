package domain

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

// maxLogLine is how much of a log line is shown, in characters.
const maxLogLine = 200

var logDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?: \d{2}:\d{2})?`)

// SpecCopy is a spec as one checkout of its project has it, in short.
type SpecCopy struct {
	Folder string // the checkout
	Branch string // empty on a bare commit
	Step   string
	Status string
	Newest string // the newest line of the log
	// Building means that the spec has come to the first stage that needs an
	// accepted plan, or that the hub has a plan or a result of it.
	Building bool

	date  string // of Newest
	lines int
}

// Copies are the spec's copies in all checkouts of the project, the one with the
// newest log line first, then the one with the most lines, then one on a branch.
// None is no error.
func (c *Checks) Copies(ctx context.Context, proj api.Project, specID string) ([]SpecCopy, error) {
	ctx, cancel := context.WithTimeout(ctx, gitLimit)
	defer cancel()

	own, err := gitrepo.CheckoutOf(ctx, proj.Path, proj.Path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotACheckout, err)
	}

	list, err := gitrepo.Output(ctx, own.Root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("specflow: %w", err)
	}

	var (
		out   []SpecCopy
		begun = c.begun(proj.Slug, specID)
	)

	for entry := range strings.SplitSeq(string(list), "\n\n") {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("specflow: %w", err)
		}

		if one, ok := readCopy(proj, own.Prefix, entry, specID); ok {
			one.Building = one.Building || begun
			out = append(out, one)
		}
	}

	slices.SortStableFunc(out, func(a, b SpecCopy) int {
		return cmp.Or(strings.Compare(b.date, a.date), cmp.Compare(b.lines, a.lines), cmp.Compare(min(len(b.Branch), 1), min(len(a.Branch), 1)))
	})

	return out, nil
}

// readCopy reads the spec in one entry of git's list of worktrees, if it is there.
// One that cannot be read is still a copy: whoever takes it is told why.
func readCopy(proj api.Project, prefix, entry, specID string) (SpecCopy, bool) {
	first, rest, _ := strings.Cut(entry, "\n")

	dir, ok := strings.CutPrefix(first, "worktree ")
	if !ok { // the end of the list
		return SpecCopy{}, false
	}

	root, err := filepath.EvalSymlinks(dir)
	if err != nil { // the directory is gone, git remembers it until it prunes
		return SpecCopy{}, false
	}

	out := SpecCopy{Folder: root}

	for line := range strings.SplitSeq(rest, "\n") {
		if branch, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			out.Branch = branch
		}
	}

	dir = filepath.Join(root, filepath.FromSlash(prefix))

	rel, text, err := specguard.FindSpec(dir, specguard.SpecsDir(proj.SpecsDir), specID)
	if errors.Is(err, specguard.ErrNoSpec) {
		return SpecCopy{}, false
	} else if err != nil {
		return out, true
	}

	spec, _ := ParseSpecFile(proj.Slug, rel, []byte(text), false)

	at := SpecCheckout{Project: proj.Slug, Spec: spec}
	if err := at.readSettings(proj, dir); err != nil {
		return out, true
	}

	out.Step, out.Status, out.lines = spec.Summary.Step, spec.Summary.Status, len(spec.AgentContext.LogLines)
	out.Building = workflowkit.PlanNeeded(at.Workflow, out.Step, out.Status)

	for _, line := range spec.AgentContext.LogLines {
		if date := logDate.FindString(line); date >= out.date {
			out.date, out.Newest = date, line
		}
	}

	if r := []rune(out.Newest); len(r) > maxLogLine {
		out.Newest = string(r[:maxLogLine]) + "…"
	}

	return out, true
}

// begun reports whether the hub has a plan or a result of the spec.
func (c *Checks) begun(project, specID string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	r := c.specs[checksKey(project, specID)]

	return r != nil && (r.plan != nil || len(r.results) > 0)
}
