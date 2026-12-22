// Package relaybranch takes a mission's branch from a registered machine to
// GitHub through the Mac (INK-19 contract, section 8): the machine says a branch
// is ready, the hub fetches it over SSH into a repository of its own, checks
// every commit GitHub does not have, holds it for the owner on a finding, and
// pushes only refs/heads/agentink/… with the owner's access. The machine never
// writes to GitHub.
package relaybranch

import (
	"errors"
	"slices"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// EventMissionBranchChanged is on the project's log: the branch as the panel
// shows it.
const EventMissionBranchChanged = "MissionBranchChanged"

// Errors of the owner's calls.
var (
	ErrNoBranch       = errors.New("relaybranch: the mission has no branch on a machine")
	ErrChanged        = errors.New("relaybranch: the branch changed since it was shown; look again")
	ErrSpecFile       = errors.New("relaybranch: a spec file never goes to GitHub; take it out of the branch")
	ErrUnknownMission = errors.New("relaybranch: no such mission")
)

// Release lets exactly the findings shown go out; none checks again a failed
// branch, or one held because the hub did not check every commit.
type Release struct {
	MissionID string
	Findings  []string
}

// Drop gives the branch up at the commit shown: the owner does not want it out.
type Drop struct {
	MissionID string
	Commit    string
}

// Taken is the answer to a machine's branch item: accepted, a duplicate, or a
// refusal with its reason.
type Taken struct {
	Duplicate bool
	Refused   string
}

// Mission is what the hub knows of a mission whose branch a machine reports.
type Mission struct {
	Host, Project, SpecID, Origin string
	// Launched is false for a mission the hub only knows from a machine's list.
	Launched bool
}

// The retries of a fetch from a machine and of a push that failed on the
// network (section 8, step 8): after 1, 5 and 15 minutes, then every hour.
var retries = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

const (
	sweepAge   = 30 * 24 * time.Hour
	sweepEvery = 24 * time.Hour
)

// record is a branch's state, one file each, written before the hub answers the
// machine; the worker starts from these files.
type record struct {
	Project    string              `json:"project"`
	Branch     string              `json:"branch"`
	SpecID     string              `json:"spec_id,omitempty"`
	Host       string              `json:"host"` // empty once the machine was revoked
	Mission    string              `json:"mission"`
	NotHere    bool                `json:"not_here,omitempty"` // the last mission was only listed by the machine
	RepoDir    string              `json:"repo_dir"`
	Commit     string              `json:"commit"`
	Outside    []api.OutsideCommit `json:"outside,omitempty"`
	OutsideAll bool                `json:"outside_all,omitempty"`

	State    string              `json:"state"`
	Error    string              `json:"error,omitempty"`
	Commits  int                 `json:"commits"`
	Held     []api.BranchFinding `json:"held,omitempty"`
	Released []string            `json:"released,omitempty"`
	Pushed   string              `json:"pushed,omitempty"` // the commit last pushed
	Lease    string              `json:"lease,omitempty"`  // GitHub's commit a released remote_changed may overwrite
	Copy     string              `json:"copy,omitempty"`   // the ref of the hub's copy
	Copied   bool                `json:"copied,omitempty"` // the hub's copy holds Commit
	Tries    int                 `json:"tries,omitempty"`
	RetryAt  time.Time           `json:"retry_at,omitzero"`
	At       time.Time           `json:"at"`

	gen uint64 // changes with every write that is not the worker's
}

func (r *record) key() string { return r.Project + "/" + r.Branch }

func (r *record) view() api.MissionBranch {
	held := make([]api.BranchFinding, 0, len(r.Held))
	for _, f := range r.Held {
		f.Final = final(f.Kind)
		held = append(held, f)
	}

	return api.MissionBranch{
		Name: r.Branch, State: r.State, Commit: r.Commit, Commits: r.Commits,
		At: r.At.UTC().Format(api.HostTime), Error: r.Error, Held: held, Copied: r.Copied,
	}
}

func (r *record) out() bool { return r.State == api.BranchPushed || r.State == api.BranchDropped }

// moves says whether the worker takes the branch up now: a waiting one, and a
// held one whose check ran out of time, once its retry is due.
func (r *record) moves(now time.Time) bool {
	return r.State == api.BranchWaiting || (r.State == api.BranchHeld && r.retrying() && !r.RetryAt.After(now))
}

// retrying says whether the worker takes the branch up by itself at RetryAt.
func (r *record) retrying() bool {
	return !r.RetryAt.IsZero() && (r.State == api.BranchWaiting || r.State == api.BranchHeld)
}

// again says whether an empty release tries the branch again: a failed one, and
// one held because the hub did not check every commit.
func (r *record) again() bool {
	return r.State == api.BranchFailed || (r.State == api.BranchHeld && slices.ContainsFunc(r.Held, unchecked))
}

func unchecked(f api.BranchFinding) bool { return f.Kind == api.FindingUnchecked }

// final is the one place that says which findings no release lets out: a spec
// file. Release refuses them and the panel offers no button for them; commits
// the hub did not check go out when the owner says so (DQ8).
func final(kind string) bool { return kind == api.FindingSpecFile }
