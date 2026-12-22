package api

// Reach of a registered machine: whether the hub can talk to it now. It says
// nothing about the missions there, which go on without the hub.
const (
	HostNeverJoined  = "never_joined"
	HostConnected    = "connected"
	HostReconnecting = "reconnecting"
	HostUnknown      = "unknown"
	HostIncompatible = "incompatible"
	HostRevoked      = "revoked"
)

// HostWarnInstallMismatch means that another installation came with this
// machine's token: the machine was copied, or the token was taken.
const HostWarnInstallMismatch = "install_mismatch"

// HostTime is how a time is written on the host link and in Host: RFC 3339, UTC,
// milliseconds.
const HostTime = "2006-01-02T15:04:05.000Z"

// Host is a registered machine (ADR 0022).
type Host struct {
	Name         string          `json:"name"`
	Reach        string          `json:"reach"`
	LastSeen     string          `json:"last_seen,omitempty"`
	Version      string          `json:"version,omitempty"`
	Protocol     int             `json:"protocol,omitempty"`
	Projects     []string        `json:"projects"`
	Limit        int             `json:"limit"`
	Live         int             `json:"live"`
	WaitingItems int             `json:"waiting_items"`
	Attention    []HostAttention `json:"attention"`
	SSH          string          `json:"ssh,omitempty"`
	Warnings     []string        `json:"warnings"`
}

// HostAttention is something of a machine that the owner has to look at.
type HostAttention struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // refused_item, rejected_text, field_kept or activity_gap
	SpecID string `json:"spec_id,omitempty"`
	Name   string `json:"name"`
	Reason string `json:"reason,omitempty"`
	Path   string `json:"path,omitempty"`
	At     string `json:"at"`
	// Count, From and To are an activity_gap's numbers: how many entries were dropped,
	// and the times of the first and the last, as At.
	Count int    `json:"count,omitempty"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
}

// HostsResponse is GET /v1/hosts.
type HostsResponse struct {
	Hosts []Host `json:"hosts"`
}

// AddHostRequest is POST /v1/hosts. For a machine that is registered already it
// gives a new code; the address and the projects are added to what it has.
type AddHostRequest struct {
	Name     string   `json:"name"`
	SSH      string   `json:"ssh,omitempty"`
	Projects []string `json:"projects,omitempty"`
}

// AddHostResponse carries the one-use code exactly once.
type AddHostResponse struct {
	Host      Host   `json:"host"`
	Code      string `json:"code"`
	ExpiresAt string `json:"expires_at"`
	Listen    string `json:"listen,omitempty"` // the hub's port for machines; empty when it is off
}

// What the machine itself knows of its link, beside HostConnected and
// HostIncompatible.
const (
	LinkConnecting      = "connecting"
	LinkTokenUnknown    = "token_unknown"
	LinkInstallMismatch = "install_mismatch"
)

// HostSelf is GET /v1/host on the machine's own socket.
type HostSelf struct {
	Host         string        `json:"host"`
	Hub          string        `json:"hub"`
	Link         string        `json:"link"`
	Problem      string        `json:"problem,omitempty"`
	LastContact  string        `json:"last_contact,omitempty"`
	Version      string        `json:"version"`
	Limit        int           `json:"limit"`
	WaitingItems int           `json:"waiting_items"`
	Projects     []string      `json:"projects"`
	Refused      []HostRefused `json:"refused"`
	Kept         []HostKept    `json:"kept,omitempty"`
}

// HostKept is a mission's directory that could go and stays, and why.
type HostKept struct {
	Dir    string `json:"dir"`
	Branch string `json:"branch"`
	Reason string `json:"reason"`
}

// HostRefused is an item that the hub did not take; it is kept on the machine.
type HostRefused struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	At     string `json:"at"`
}

// HostRetryRequest is POST /v1/host/retry: one item, or everything of a project.
type HostRetryRequest struct {
	ID      string `json:"id,omitempty"`
	Project string `json:"project,omitempty"`
}

// HostRetryResponse says how many items go out again.
type HostRetryResponse struct {
	Retried int `json:"retried"`
}

// HostProjectRequest is POST /v1/host/projects on the machine's own socket. Dir and
// URL are optional: the daemon has a directory of its own for clones, and needs no
// address where the repository is there already.
type HostProjectRequest struct {
	Slug string `json:"slug"`
	Dir  string `json:"dir,omitempty"`
	URL  string `json:"url,omitempty"`
}

// HostProjectResponse says where the project is now, and if the hub lets this
// machine work on it.
type HostProjectResponse struct {
	Slug    string `json:"slug"`
	Dir     string `json:"dir"`
	Allowed bool   `json:"allowed"`
}

// HostPreview is what the launch dialog says about the chosen machine.
type HostPreview struct {
	Reach string `json:"reach"`
	// MissingCommits counts the commits of the Mac's main that GitHub's has not:
	// the machine starts from StartRef, without them (INK-19, D14 A).
	MissingCommits int    `json:"missing_commits"`
	StartRef       string `json:"start_ref"`
	SpecBusy       bool   `json:"spec_busy"`
	LimitFull      bool   `json:"limit_full"`
}

// HostBranchPrefix starts the name of every branch a machine's mission works on;
// the hub pushes no other.
const HostBranchPrefix = "agentink/"

// HostBranch is the branch of a mission on a machine: its spec's, or its own.
func HostBranch(spec, mission string) string {
	if spec != "" {
		return HostBranchPrefix + spec
	}

	return HostBranchPrefix + mission
}

// The states of a mission's branch on its way to GitHub (INK-19 contract, section 8).
const (
	BranchNone    = "none"
	BranchWaiting = "waiting"
	BranchHeld    = "held"
	BranchFailed  = "failed"
	BranchPushed  = "pushed"
	BranchDropped = "dropped"
)

// The kinds of finding that hold a push until the owner releases it.
const (
	FindingSecret      = "secret"
	FindingSpecFile    = "spec_file"
	FindingCIFile      = "ci_file"
	FindingTerminal    = "terminal_commit"
	FindingRemote      = "remote_changed"
	FindingNotLaunched = "not_launched_here"
	// FindingUnchecked: the hub did not check every commit (too many, or the
	// check ran out of time). Its release pushes those commits unchecked (DQ8);
	// an empty release checks again.
	FindingUnchecked = "unchecked"
)

// MissionBranch is the branch of a mission on a machine, as the hub moves it to
// GitHub; every mission of the branch shows the same.
type MissionBranch struct {
	Name    string          `json:"name"`
	State   string          `json:"state"`
	Commit  string          `json:"commit"`
	Commits int             `json:"commits"`
	At      string          `json:"at"`
	Error   string          `json:"error"`
	Held    []BranchFinding `json:"held"`
	Copied  bool            `json:"copied,omitempty"` // the hub holds Commit: it is no longer on the machine only
}

// BranchFinding is one reason a push waits. A secret never carries its value.
type BranchFinding struct {
	Finding string `json:"finding"`
	Kind    string `json:"kind"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Rule    string `json:"rule,omitempty"`
	Commit  string `json:"commit,omitempty"`
	Subject string `json:"subject,omitempty"`
	Final   bool   `json:"final,omitempty"` // no release lets it out: the hub says, the panel shows no button
}

// BranchItem is a machine's word that a branch is ready: the clone it is in, its
// last commit, and the unpushed commits that did not appear in a mission's turn.
type BranchItem struct {
	RepoDir    string          `json:"repo_dir"`
	Commit     string          `json:"commit"`
	Outside    []OutsideCommit `json:"outside,omitempty"`
	OutsideAll bool            `json:"outside_all,omitempty"`
}

// OutsideCommit is a commit made outside a mission's turn; Patch is empty for a merge.
type OutsideCommit struct {
	Commit  string `json:"commit"`
	Patch   string `json:"patch"`
	Subject string `json:"subject"`
}

// PushReleaseRequest is POST /v1/missions/{id}/push/release: exactly the findings
// shown, or none to try a failed push again.
type PushReleaseRequest struct {
	Findings []string `json:"findings"`
}

// PushDropRequest is POST /v1/missions/{id}/push/drop: the commit shown.
type PushDropRequest struct {
	Commit string `json:"commit"`
}

// HostAddressRequest is POST /v1/hosts/{name}/ssh.
type HostAddressRequest struct {
	SSH string `json:"ssh"`
}

// HostMissionItem is a machine's report about one of its missions: the only thing
// that moves a mission there from one state to the next.
type HostMissionItem struct {
	Status      string   `json:"status"` // launching, running, finished, failed or stopped
	Note        string   `json:"note,omitempty"`
	Reason      string   `json:"reason,omitempty"`
	ExitCode    *int     `json:"exit_code,omitempty"`
	RemoteDir   string   `json:"remote_dir,omitempty"`
	StartCommit string   `json:"start_commit,omitempty"`
	Skipped     []string `json:"skipped,omitempty"`
}
