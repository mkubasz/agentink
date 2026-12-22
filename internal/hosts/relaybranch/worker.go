package relaybranch

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// What a branch that was not checked whole says after the reason: held, what
// comes next; pushed, that it went out so.
const (
	againLater   = "; the hub checks again later"
	pushYourself = ": push some of them from the Mac yourself, then try again"
	pushedAnyway = "pushed with commits the hub did not check: "
)

// outcome is what one run of the worker made of a branch.
type outcome struct {
	state   string
	err     string
	retry   bool // a network failure: try again later
	commits int
	held    []api.BranchFinding
	copyRef string
	copied  bool // the hub's copy holds the commit
	pushed  bool
	raced   bool // the lease refused the push
}

// process moves one branch that moves (waiting, or held with its next check
// due) as far as it goes: the hub's copy, the checks, the push.
func (h *Handler) process(ctx context.Context, key string) {
	h.mu.Lock()

	r, ok := h.records[key]
	if !ok || !r.moves(h.now()) {
		h.mu.Unlock()

		return
	}

	snap := *r
	h.mu.Unlock()

	out := h.run(ctx, snap)
	if ctx.Err() != nil {
		return // the hub is closing: the record stays as it was, and the next start goes on
	}

	changed, told := h.finish(key, snap, out)
	if changed != nil {
		h.changed(ctx, *changed)
	}

	if told != nil {
		h.settle(ctx, *told, false)
	}
}

// finish stores the worker's result for the branch it started from. It returns
// the record to announce and the commit to tell the machine, after the lock.
func (h *Handler) finish(key string, snap record, out outcome) (changed, told *record) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r, ok := h.records[key]
	if !ok {
		return nil, nil
	}

	next := *r
	if out.pushed {
		next.Pushed = snap.Commit
	}

	if r.gen != snap.gen { // a new item, a drop or a revoke came meanwhile: they win
		return h.overtakenLocked(key, snap, next, out)
	}

	h.settleRecord(&next, out)

	if err := h.storeLocked(&next); err != nil {
		h.logger.Error("a branch's state was not stored", slog.String("branch", next.Branch), slog.Any("error", err))
	}

	if next.State != snap.State || next.Error != snap.Error || next.Commits != snap.Commits || !slices.Equal(next.Held, snap.Held) {
		changed = &next
	}

	if out.pushed {
		told = &next
	}

	return changed, told
}

// overtakenLocked keeps of the worker's result, for a branch that changed while
// it ran, only what is true all the same: the hub's copy and what was pushed.
// A push that happened is settled: a record still of that commit (a drop or a
// revoke came) says pushed, and the machine learns that GitHub has it. It
// returns the record to announce and the commit to tell, after the lock.
func (h *Handler) overtakenLocked(key string, snap, next record, out outcome) (changed, told *record) {
	if out.pushed {
		told = &record{Host: next.Host, Mission: snap.Mission, Branch: snap.Branch, Commit: snap.Commit}

		if next.Commit == snap.Commit && next.State != api.BranchPushed {
			next.State, next.Error, next.Held, next.RetryAt, next.Tries, next.Lease = api.BranchPushed, "", nil, time.Time{}, 0, ""
			next.Commits, next.At = cmp.Or(max(out.commits, 0), next.Commits), h.now()
			changed = &next
		}
	}

	if out.pushed || out.copyRef != "" {
		next.Copy = cmp.Or(out.copyRef, next.Copy)
		if err := h.storeLocked(&next); err != nil {
			h.logger.Error("a branch's state was not stored", slog.String("branch", next.Branch), slog.Any("error", err))
		}
	}

	if next.State == api.BranchWaiting {
		h.enqueueLocked(key)
	}

	return changed, told
}

func (h *Handler) settleRecord(next *record, out outcome) {
	next.Copy = cmp.Or(out.copyRef, next.Copy)
	next.Copied = next.Copied || out.copied // a later try that stops short of the copy loses nothing

	// A due check of a held branch that did not get through (GitHub or the
	// machine out of reach) keeps the hold and its buttons, says why this try
	// failed, and tries again.
	if next.State == api.BranchHeld && out.state == api.BranchWaiting && out.retry {
		next.Error = clip(out.err + againLater)
		next.RetryAt = h.now().Add(retries[min(next.Tries, len(retries)-1)])
		next.Tries++
		next.At = h.now()

		return
	}

	next.State, next.Error, next.Held = out.state, out.err, out.held

	if out.commits >= 0 {
		next.Commits = out.commits
	}

	next.RetryAt = time.Time{}

	if out.retry {
		next.RetryAt = h.now().Add(retries[min(next.Tries, len(retries)-1)])
		next.Tries++
	} else {
		next.Tries = 0
	}

	// Releases stay: a released workflow differs from main's in every later commit
	// until main has it (contract §8, "keeps releases"). The lease was for one push.
	if out.state == api.BranchPushed {
		next.Lease = ""
	}

	next.At = h.now()
}

// run is the worker's part that needs no lock: git, ssh and GitHub.
func (h *Handler) run(ctx context.Context, r record) outcome {
	out := outcome{commits: -1, copyRef: r.Copy}

	checkout, err := h.projects.Checkout(ctx, r.Project)
	if err != nil {
		return fail(out, "the project "+r.Project+" is not on the Mac: "+err.Error())
	}

	fetchURL, pushURL, err := h.git.origin(ctx, checkout)
	if err != nil {
		return failed(out, "the project on the Mac: ", err)
	}

	s, err := h.git.settings(ctx, checkout)
	if err != nil {
		return failed(out, "the project on the Mac: ", err)
	}

	repo := h.repoPath(r.Project)
	if err := h.git.repo(ctx, repo); err != nil {
		return failed(out, "the hub's repository: ", err)
	}

	if err := h.git.fetchGitHub(ctx, repo, s, fetchURL); err != nil {
		return failed(out, "GitHub: ", err)
	}

	out, ok := h.copyOf(ctx, repo, r, out)
	if !ok {
		return out
	}

	if out = h.checkAndPush(ctx, repo, r, out, s, pushURL); !out.raced {
		return out
	}

	// GitHub's branch moved between the fetch and the push: what it holds now is
	// checked at once, like any commit of GitHub's own (§8.5).
	if err := h.git.fetchGitHub(ctx, repo, s, fetchURL); err != nil {
		return failed(out, "GitHub: ", err)
	}

	out.raced, out.err = false, "" // the race's word goes with it: the second try says its own
	if out = h.checkAndPush(ctx, repo, r, out, s, pushURL); out.raced {
		out.retry = true
	}

	return out
}

// copyOf makes sure the hub has the reported commit, from the machine when it
// does not have it yet.
func (h *Handler) copyOf(ctx context.Context, repo string, r record, out outcome) (outcome, bool) {
	if r.Copy != "" {
		if got, err := h.git.git(ctx, repo, "rev-parse", "--verify", "--quiet", r.Copy+"^{commit}"); err == nil && got == r.Commit {
			out.copied = true

			return out, true
		}
	}

	if r.Host == "" {
		return fail(out, "the commits stay on the revoked machine"), false
	}

	host, ok := h.hosts.Get(r.Host)

	switch {
	case !ok || host.Revoked:
		return fail(out, "the commits stay on "+r.Host), false
	case host.SSH == "":
		return wait(out, "the Mac has no SSH address for "+r.Host+": run `agentink-cli host ssh "+r.Host+" user@host[:port]`"), false
	}

	ref := "refs/hosts/" + r.Host + "/" + r.Branch
	if err := h.git.fetchHost(ctx, repo, r.Host, host.SSH, r.RepoDir, r.Branch); err != nil {
		if k := failKind(err); k == failFsck || k == failSize {
			return fail(out, r.Host+": "+err.Error()), false
		}

		out = wait(out, r.Host+": "+err.Error())
		out.retry = true

		return out, false
	}

	out.copyRef = ref

	got, err := h.git.git(ctx, repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return failed(out, "the hub's copy of the branch: ", err), false
	}

	if got != r.Commit {
		// The machine has a newer commit by now, and reports it.
		return wait(out, r.Host+" has a newer commit than it reported; waiting for its report"), false
	}

	out.copied = true

	return out, true
}

// checkAndPush checks every commit GitHub does not have and pushes when nothing
// holds the branch.
func (h *Handler) checkAndPush(ctx context.Context, repo string, r record, out outcome, s settings, pushURL string) outcome {
	c, err := h.git.check(ctx, checkIn{
		repo: repo, commit: r.Commit, specsDir: strings.Trim(h.projects.SpecsDir(r.Project), "/"),
		outside: r.Outside, outsideAll: r.OutsideAll,
	})
	if err != nil {
		return failed(out, "", err)
	}

	out.commits = len(c.unpushed)
	findings := c.findings

	// Its release lets out this commit unchecked, and no later one. Held or
	// pushed, the branch says why it was not checked whole.
	if c.unchecked != "" {
		findings = append(findings, api.BranchFinding{Finding: findingID(api.FindingUnchecked, r.Commit), Kind: api.FindingUnchecked})
		out.err = clip(c.unchecked)
	}

	if r.NotHere {
		findings = append(findings, api.BranchFinding{Finding: findingID(api.FindingNotLaunched, r.Mission), Kind: api.FindingNotLaunched})
	}

	lease, remote := h.remote(ctx, repo, r)
	if remote != nil {
		findings = append(findings, *remote)
	}

	for _, f := range findings {
		if !slices.Contains(r.Released, f.Finding) {
			out.held = append(out.held, f)
		}
	}

	if len(out.held) > 0 {
		out.state, out.retry = api.BranchHeld, c.retry // a check that ran out of time is tried again

		switch {
		case c.retry:
			out.err = clip(c.unchecked + againLater)
		case slices.ContainsFunc(out.held, unchecked):
			out.err = clip(c.unchecked + pushYourself) // a retry alone finds as many commits
		}

		return out
	}

	if err := h.git.push(ctx, repo, s, pushURL, r.Commit, r.Branch, lease); err != nil {
		if failKind(err) == failStale {
			out = wait(out, "GitHub's branch moved while the hub pushed: "+err.Error())
			out.raced = true

			return out
		}

		return failed(out, "GitHub: ", err)
	}

	// What the hub pushed is GitHub's now, for the next check, until the next fetch says more.
	_, _ = h.git.git(ctx, repo, "update-ref", "refs/remotes/origin/"+r.Branch, r.Commit)

	out.state, out.pushed = api.BranchPushed, true
	if c.unchecked != "" {
		out.err = clip(pushedAnyway + c.unchecked)
	}

	return out
}

// remote is GitHub's own commit of the branch: absent, an ancestor of the
// commit, or the one last pushed is the lease; any other is a finding, and its
// release overwrites that commit and no other.
func (h *Handler) remote(ctx context.Context, repo string, r record) (string, *api.BranchFinding) {
	theirs, err := h.git.git(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+r.Branch+"^{commit}")
	if err != nil || theirs == "" {
		return "", nil
	}

	if theirs == r.Pushed || theirs == r.Lease {
		return theirs, nil
	}

	if _, err := h.git.git(ctx, repo, "merge-base", "--is-ancestor", theirs, r.Commit); err == nil {
		return theirs, nil
	}

	subject, _ := h.git.git(ctx, repo, "log", "-1", "--format=%s", theirs, "--")

	return theirs, &api.BranchFinding{
		Finding: findingID(api.FindingRemote, theirs), Kind: api.FindingRemote, Commit: theirs, Subject: cleanSubject(subject),
	}
}

func fail(out outcome, why string) outcome {
	out.state, out.err, out.retry = api.BranchFailed, clip(why), false

	return out
}

func wait(out outcome, why string) outcome {
	out.state, out.err = api.BranchWaiting, clip(why)

	return out
}

// failed is a failure of git: one of the network, or a call over its time, is
// tried again; any other waits for the owner.
func failed(out outcome, prefix string, err error) outcome {
	if failKind(err) == failNetwork {
		out = wait(out, prefix+err.Error())
		out.retry = true

		return out
	}

	return fail(out, prefix+err.Error())
}

// sweep, once a day, takes away the records and refs of branches that are out
// and done with, and a project's repository nobody needs any more.
func (h *Handler) sweep(ctx context.Context) {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := h.now()
	if !h.swept.IsZero() && now.Sub(h.swept) < sweepEvery {
		return
	}

	h.swept = now

	for key, r := range h.records {
		if !r.out() {
			continue
		}

		closed := r.SpecID != "" && h.projects.SpecClosed(r.Project, r.SpecID)
		if !closed && (r.SpecID != "" || now.Sub(r.At) < sweepAge) {
			continue
		}

		repo := h.repoPath(r.Project)
		if r.Copy != "" {
			_, _ = h.git.git(ctx, repo, "update-ref", "-d", r.Copy)
		}

		if err := os.Remove(h.recordPath(r)); err != nil && !os.IsNotExist(err) {
			h.logger.Warn("a branch's record stays", slog.String("branch", r.Branch), slog.Any("error", err))

			continue
		}

		delete(h.records, key)
	}

	h.sweepRepos()
}

// sweepRepos removes the repository of a project that no machine has and no
// record needs.
func (h *Handler) sweepRepos() {
	repos, _ := os.ReadDir(filepath.Join(h.dir, "git"))

	for _, e := range repos {
		project, ok := strings.CutSuffix(e.Name(), ".git")
		if !ok || h.needed(project) {
			continue
		}

		if err := os.RemoveAll(h.repoPath(project)); err != nil {
			h.logger.Warn("a project's repository stays", slog.String("project", project), slog.Any("error", fmt.Errorf("relaybranch: %w", err)))
		}
	}
}

func (h *Handler) needed(project string) bool {
	for _, r := range h.records {
		if r.Project == project {
			return true
		}
	}

	for _, host := range h.hosts.List() {
		if host.Reach != api.HostRevoked && slices.Contains(host.Projects, project) {
			return true
		}
	}

	return false
}
