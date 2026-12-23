package relaybranch

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

const (
	maxSubject = 120
	noTree     = "none"
)

var (
	// repoDirRe is the only thing a machine says about where its branch is.
	repoDirRe = regexp.MustCompile(`^/[A-Za-z0-9._/-]*$`)
	// partRe is a spec's or a mission's id in a branch's name; a mission a machine
	// listed has the machine's id, so the hub checks it before git sees it.
	partRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	// specFileRe is a spec, or a file of a spec, by its name in the specs folder.
	specFileRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{1,15}-[0-9]+(?:[-.][^/]*)?\.md$`)
	hunkRe     = regexp.MustCompile(`^(@@+) .*\+([0-9]+)(?:,[0-9]+)? @@+`)
)

// goodPart says whether an id may name a branch.
func goodPart(id string) bool {
	return partRe.MatchString(id) && !strings.Contains(id, "..") && !strings.HasSuffix(id, ".") && !strings.HasSuffix(id, ".lock")
}

// goodRepoDir says whether a machine's path may go into an address.
func goodRepoDir(dir string) bool {
	return repoDirRe.MatchString(dir) && !strings.Contains(dir, "..") && path.Clean(dir) == dir
}

// findingID is what a release names: the kind and what was found, never the
// commit it is in, so a rebase keeps a release.
func findingID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))

	return hex.EncodeToString(sum[:])
}

// checkIn is what one check of a branch needs.
type checkIn struct {
	repo       string
	commit     string
	specsDir   string // in the repository, without a slash at either end
	outside    []api.OutsideCommit
	outsideAll bool
}

// checked is what the check of a branch found.
type checked struct {
	unpushed  []string
	findings  []api.BranchFinding
	unchecked string // why not every commit was checked: a finding holds the branch for it
	retry     bool   // the check ran out of time: another may not; too many commits stay too many
}

func (c *checked) add(f api.BranchFinding) {
	if !slices.ContainsFunc(c.findings, func(x api.BranchFinding) bool { return x.Finding == f.Finding }) {
		c.findings = append(c.findings, f)
	}
}

// check looks at every commit of the branch that is on no branch of GitHub, up
// to a number of commits, and at the commits the machine says were made outside
// a turn, all within one time budget; a branch beyond either is unchecked, never
// clean. What it found until then holds all the same.
func (g *Git) check(ctx context.Context, in checkIn) (checked, error) {
	out, err := g.git(ctx, in.repo, "rev-list", in.commit, "--not", "--remotes=origin", "--")
	if err != nil {
		return checked{}, err
	}

	var c checked
	if out != "" {
		c.unpushed = strings.Split(out, "\n")
	}

	budget := cmp.Or(g.CheckBudget, checkBudget)

	bounded, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	// A call the budget ended may have failed, or failed quietly and found nothing.
	over := func() bool { return bounded.Err() != nil && ctx.Err() == nil }

	if n, most := len(c.unpushed), cmp.Or(g.MaxCommits, maxCommits); n > most {
		c.unchecked = strconv.Itoa(n) + " commits new to GitHub, more than the " + strconv.Itoa(most) + " the hub checks"
	} else if err := g.checkCommits(bounded, in, &c); err != nil && !over() {
		return checked{}, err
	}

	for _, f := range g.terminal(bounded, in, c.unpushed) {
		c.add(f)
	}

	if over() && c.unchecked == "" {
		c.unchecked, c.retry = "the check took longer than "+budget.String(), true
	}

	return c, nil
}

// checkCommits adds what each commit holds, up to the first failure.
func (g *Git) checkCommits(ctx context.Context, in checkIn, c *checked) error {
	for _, commit := range c.unpushed {
		// Each commit by its own merge base: one made before main was merged in
		// has the older .github of where it left main.
		found, err := g.checkCommit(ctx, in, commit)
		for _, f := range found {
			c.add(f)
		}

		if err != nil {
			return err
		}

		if err := ctx.Err(); err != nil {
			return err
		}
	}

	return nil
}

// absent says whether git said only that what was asked for is not there: the
// exit status 1 of rev-parse --verify --quiet, or of a merge-base with none.
func absent(err error) bool {
	var ge *gitError

	return errors.As(err, &ge) && ge.code == 1
}

// mergeBases are the trees of .github that GitHub's default branch has where
// the commit left it; only git's word that there is none makes them none.
func (g *Git) mergeBases(ctx context.Context, repo, commit string) (map[string]string, error) {
	trees := map[string]string{}

	if _, err := g.git(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/HEAD^{commit}"); err != nil {
		if absent(err) {
			return trees, nil
		}

		return nil, err
	}

	out, err := g.git(ctx, repo, "merge-base", "--all", commit, "refs/remotes/origin/HEAD")
	if err != nil {
		if absent(err) {
			return trees, nil
		}

		return nil, err
	}

	for _, base := range strings.Fields(out) {
		if trees[base], err = g.tree(ctx, repo, base); err != nil {
			return nil, err
		}
	}

	return trees, nil
}

// tree is a commit's .github: noTree only when git says it has none.
func (g *Git) tree(ctx context.Context, repo, commit string) (string, error) {
	out, err := g.git(ctx, repo, "rev-parse", "--verify", "--quiet", commit+":.github")

	switch {
	case absent(err) || (err == nil && out == ""):
		return noTree, nil
	case err != nil:
		return "", err
	default:
		return out, nil
	}
}

// checkCommit is what one commit holds; on a failure, what it found until then.
func (g *Git) checkCommit(ctx context.Context, in checkIn, commit string) ([]api.BranchFinding, error) {
	// -r names files, not folders; -z keeps a name such as ż.yml as it is; -c
	// names in a merge only what differs from every parent.
	names, err := g.git(ctx, in.repo, "-c", "core.quotePath=false", "diff-tree", "-r", "--root", "-c", "-z", "--name-only", "--no-commit-id", commit, "--")
	if err != nil {
		return nil, err
	}

	var out []api.BranchFinding

	for _, file := range strings.Split(strings.Trim(names, "\x00"), "\x00") {
		if file != "" && isSpecFile(in.specsDir, file) {
			out = append(out, api.BranchFinding{Finding: findingID(api.FindingSpecFile, file), Kind: api.FindingSpecFile, File: file})
		}
	}

	secrets, err := g.secrets(ctx, in.repo, commit)
	if err != nil {
		return out, err
	}

	out = append(out, secrets...)

	bases, err := g.mergeBases(ctx, in.repo, commit)
	if err != nil {
		return out, err
	}

	f, ok, err := g.ciFile(ctx, in.repo, commit, bases)
	if ok {
		out = append(out, f)
	}

	return out, err
}

func isSpecFile(specsDir, file string) bool {
	return path.Dir(file) == specsDir && specFileRe.MatchString(path.Base(file))
}

// ciFile compares the whole .github of a commit with that of where the branch
// left GitHub's default branch: a new, changed or deleted file, under any name,
// and a merge that brings an older file back.
func (g *Git) ciFile(ctx context.Context, repo, commit string, bases map[string]string) (api.BranchFinding, bool, error) {
	tree, err := g.tree(ctx, repo, commit)
	if err != nil {
		return api.BranchFinding{}, false, err
	}

	base, baseTree := "", noTree

	for b, t := range bases {
		if t == tree {
			return api.BranchFinding{}, false, nil
		}

		base, baseTree = b, t
	}

	if len(bases) == 0 && tree == noTree {
		return api.BranchFinding{}, false, nil
	}

	var names string

	switch {
	case baseTree == noTree:
		names, _ = g.git(ctx, repo, "-c", "core.quotePath=false", "ls-tree", "-r", "-z", "--name-only", commit, "--", ".github")
	case tree == noTree:
		names, _ = g.git(ctx, repo, "-c", "core.quotePath=false", "ls-tree", "-r", "-z", "--name-only", base, "--", ".github")
	default:
		names, _ = g.git(ctx, repo, "-c", "core.quotePath=false", "diff-tree", "-r", "-z", "--name-only", base, commit, "--", ".github")
	}

	file, _, _ := strings.Cut(strings.Trim(names, "\x00"), "\x00")
	if file == "" {
		file = ".github"
	}

	return api.BranchFinding{Finding: findingID(api.FindingCIFile, tree), Kind: api.FindingCIFile, File: file}, true, nil
}

// secrets runs the shapes of keys over every block of lines a commit adds, as
// one text, so that a key over several lines is found.
func (g *Git) secrets(ctx context.Context, repo, commit string) ([]api.BranchFinding, error) {
	patch, err := g.git(ctx, repo, "-c", "core.quotePath=false", "diff-tree", "-r", "--root", "-c", "-p", "-U0",
		"--no-commit-id", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", commit, "--")
	if err != nil {
		return nil, err
	}

	var out []api.BranchFinding

	for _, b := range addedBlocks(patch) {
		for _, shape := range redact.KeyShapes() {
			for _, m := range shape.Find(b.text) {
				line := b.line + strings.Count(b.text[:m.At], "\n")
				id := findingID(api.FindingSecret, b.file, shape.Rule, m.Text)
				out = append(out, api.BranchFinding{Finding: id, Kind: api.FindingSecret, File: b.file, Line: line, Rule: shape.Rule})
			}
		}
	}

	return out, nil
}

// block is lines a commit adds one after another in a file.
type block struct {
	file string
	line int
	text string
}

// addedBlocks reads a patch, also a combined one of a merge: a line is added
// when every parent's column says so. A file's name is read only in its header,
// between its diff line and its first hunk: an added line may read +++ too.
func addedBlocks(patch string) []block {
	var (
		out     []block
		file    string
		header  bool
		parents = 1
		next    int
		cur     *block
	)

	flush := func() {
		if cur != nil {
			out = append(out, *cur)
			cur = nil
		}
	}

	for _, line := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(line, "diff "):
			flush()

			file, header, next = "", true, 0
		case header && strings.HasPrefix(line, "+++ "):
			file = patchPath(strings.TrimPrefix(line, "+++ "))
		case hunkRe.MatchString(line):
			flush()

			m := hunkRe.FindStringSubmatch(line)
			header, parents = false, len(m[1])-1
			next, _ = strconv.Atoi(m[2])
		case file != "" && next > 0 && len(line) >= parents:
			cols := line[:parents]
			if strings.Contains(cols, "-") {
				flush()

				continue
			}

			if strings.Trim(cols, "+") != "" {
				flush()

				next++

				continue
			}

			if cur == nil {
				cur = &block{file: file, line: next}
			} else {
				cur.text += "\n"
			}

			cur.text += line[parents:]
			next++
		}
	}

	flush()

	return out
}

// patchPath is the path of a "+++" line: b/<path>, quoted when git had to.
func patchPath(s string) string {
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			s = u
		}
	}

	if s == "/dev/null" {
		return ""
	}

	return strings.TrimPrefix(s, "b/")
}

// terminal is a finding for each unpushed commit the machine says it did not see
// appear in a mission's turn.
func (g *Git) terminal(ctx context.Context, in checkIn, unpushed []string) []api.BranchFinding {
	var out []api.BranchFinding

	if in.outsideAll {
		out = append(out, api.BranchFinding{
			Finding: findingID(api.FindingTerminal, "all", in.commit), Kind: api.FindingTerminal,
			Subject: "more than 1000 commits outside a mission's turn",
		})
	}

	for _, o := range in.outside {
		if !slices.Contains(unpushed, o.Commit) {
			continue
		}

		subject, _ := g.git(ctx, in.repo, "log", "-1", "--format=%s", o.Commit, "--")
		subject = cleanSubject(subject)

		// A merge has no patch: its commit names it.
		key := o.Patch
		if key == "" {
			key = o.Commit
		}

		out = append(out, api.BranchFinding{
			Finding: findingID(api.FindingTerminal, key, subject), Kind: api.FindingTerminal, Commit: o.Commit, Subject: subject,
		})
	}

	return out
}

// cleanSubject is a commit's subject fit for the panel and the log: printable,
// masked and short. Cleaned first: a sequence inside a secret would hide it from
// the mask.
func cleanSubject(s string) string {
	s = strings.TrimSpace(redact.Patterns(plaintext.Line(s)))

	if r := []rune(s); len(r) > maxSubject {
		return string(r[:maxSubject-1]) + "…"
	}

	return s
}
