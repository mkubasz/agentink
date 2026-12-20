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
	Reach     string `json:"reach"`
	SpecBusy  bool   `json:"spec_busy"`
	LimitFull bool   `json:"limit_full"`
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
