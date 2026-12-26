package telemetry

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// What ties a changed path to a mission (ADR 0034).
const (
	EvidenceHook    = "hook"   // a file tool of the mission wrote it
	EvidenceCommit  = "commit" // it is in a commit that a command of the mission made
	EvidenceModTime = "mtime"  // it was written while a command of the mission ran
	// EvidenceOwnDirectory is for what nothing else explains: it lies in the
	// directory that was made for the mission alone.
	EvidenceOwnDirectory = "directory"
)

// The groups of a mission's changes, and why a path is not the mission's.
const (
	ChangeGroupMission = "mission"
	ChangeGroupOther   = "other"
	ChangeGroupBefore  = "before"

	WhyUnknown       = "unknown"        // written in the folder, nothing says by whom
	WhyCommitOutside = "commit_outside" // it came with a commit made elsewhere
	WhyMissionPrefix = "mission:"       // followed by the id of the mission that wrote it
)

const (
	// longestCommand is the longest command that says anything about a file: a
	// server that runs for hours would claim every file saved meanwhile.
	longestCommand = 10 * time.Minute
	commitSlack    = 1500 * time.Millisecond // git keeps whole seconds
	modTimeSlack   = 500 * time.Millisecond
	// formatSlack is how long after a file tool's write the same file may still be
	// written by a formatter that the agent's own hooks start.
	formatSlack = 5 * time.Second
	// sameSession is why a session "starts" when its context was only made shorter.
	sameSession = "compact"
)

// commandUnescaper reads a tool's input as text: it is JSON, and often clipped,
// so it cannot be parsed.
var commandUnescaper = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\"`, `"`)

// committingGitRe finds a git command that makes commits, behind git's own flags.
var committingGitRe = regexp.MustCompile(`(?:^|[^\w.-])git(?:\s+(?:-[Cc]\s+(?:"[^"]*"|'[^']*'|\S+)|--?[\w-]+(?:=(?:"[^"]*"|'[^']*'|\S+))?))*\s+(?:commit|merge|rebase|cherry-pick|revert|am|pull)(?:[^\w-]|$)`)

type shellCommand struct {
	from, to time.Time
	commits  bool
	asked    bool // it needs a permission; its own end says that it got one
	refused  bool // it asked, and what it ran in ended first
}

// holds reports whether the moment lies in the command, within slack; a command
// that is too long, or never ran, holds none.
func (c shellCommand) holds(at time.Time, slack time.Duration) bool {
	return !c.refused && c.to.Sub(c.from) <= longestCommand && !at.Before(c.from.Add(-slack)) && !at.After(c.to.Add(slack))
}

type fileWrite struct {
	path     string // as the tool named it; empty for a call that failed
	from, to time.Time
	seq      int64
	ended    bool
}

type callKey struct{ session, call, subagent, tool string }

// agentSession is one session of an agent. A mission has several when its agent
// starts another one, or starts again.
type agentSession struct {
	order int       // of its first record among the mission's sessions
	last  time.Time // of its latest record
}

// MissionTrace is what a mission's activity says about the files it wrote: when
// its shell commands ran and which files its file tools named.
type MissionTrace struct {
	MissionID string
	Cwd       string // the mission's folder, for relative paths

	sessions map[string]agentSession
	commands []shellCommand
	running  map[callKey]shellCommand
	cut      map[callKey]int // index in commands, of those whose own end never came
	writes   []fileWrite
	writing  map[callKey]int // index in writes
}

// NewMissionTrace is a trace with no activity yet.
func NewMissionTrace(missionID, cwd string) *MissionTrace {
	return &MissionTrace{
		MissionID: missionID, Cwd: cwd,
		sessions: map[string]agentSession{}, running: map[callKey]shellCommand{}, cut: map[callKey]int{}, writing: map[callKey]int{},
	}
}

// End closes the commands that still ran when the mission ended. An agent may work
// on after that: the hub takes a mission for ended when it loses sight of it.
func (t *MissionTrace) End(at time.Time) {
	for key, cmd := range t.running {
		if !cmd.from.After(at) {
			t.closeRunning(key, at)
		}
	}
}

// Add reads one record; records come in the order they were stored.
func (t *MissionTrace) Add(rec api.MissionActivity) {
	defer t.seen(rec) // what follows looks at the records before it

	switch rec.Kind {
	case api.ActivityToolStart, api.ActivityToolEnd, api.ActivityToolFailed:
	case api.ActivityTurnEnd, api.ActivitySubagentStop, api.ActivitySessionEnd:
		t.closeOutlived(rec, func(string) time.Time { return rec.At })

		return
	case api.ActivitySessionStart:
		// When a session was cut off is not known, only that it ran at its last record.
		if rec.Text == nil || rec.Text.Text != sameSession {
			t.closeOutlived(rec, func(session string) time.Time { return t.sessions[session].last })
		}

		return
	case api.ActivityPermissionRequest:
		t.askRunning(rec)

		return
	default:
		return
	}

	tool := strings.ToLower(rec.Tool)
	key := callKey{session: rec.AgentSessionID, call: rec.ToolCallID, subagent: rec.SubagentID, tool: tool}

	switch {
	case isShellTool(tool):
		t.addCommand(key, rec)
	case writeTools[tool]:
		t.addWrite(key, rec)
	}
}

// seen keeps the latest time of the record's session: an agent's words may be
// recorded late, with the time at which they were said.
func (t *MissionTrace) seen(rec api.MissionActivity) {
	s, ok := t.sessions[rec.AgentSessionID]
	if !ok {
		s.order = len(t.sessions)
	}

	if rec.At.After(s.last) {
		s.last = rec.At
	}

	t.sessions[rec.AgentSessionID] = s
}

func (t *MissionTrace) addCommand(key callKey, rec api.MissionActivity) {
	commits := rec.Input != nil && committingGitRe.MatchString(commandUnescaper.Replace(rec.Input.Text))

	if rec.Kind == api.ActivityToolStart {
		t.running[key] = shellCommand{from: rec.At, commits: commits, asked: activity.IsAgyPermissionToolStart(rec)}
		delete(t.cut, key)

		return
	}

	if i, ok := t.cut[key]; ok { // it ran on after all
		delete(t.cut, key)
		t.commands[i].to, t.commands[i].refused = rec.At, false

		return
	}

	cmd, ok := t.running[key]
	if !ok {
		return // nothing says when it began
	}

	delete(t.running, key)

	cmd.to, cmd.commits = rec.At, cmd.commits || commits
	t.commands = append(t.commands, cmd)
}

func (t *MissionTrace) addWrite(key callKey, rec api.MissionActivity) {
	i, open := t.writing[key]
	delete(t.writing, key)

	if !open {
		if rec.Input == nil || toolInputPath(rec.Input.Text) == "" {
			return
		}

		i = len(t.writes)
		t.writes = append(t.writes, fileWrite{path: toolInputPath(rec.Input.Text), from: rec.At})
	}

	w := &t.writes[i]
	w.to, w.seq = rec.At, rec.Seq

	switch rec.Kind {
	case api.ActivityToolStart:
		t.writing[key] = i
	case api.ActivityToolEnd:
		w.ended = true
	case api.ActivityToolFailed:
		w.path = "" // it wrote nothing
	}
}

// askRunning marks the commands that a permission request may be about: it does
// not name its call.
func (t *MissionTrace) askRunning(rec api.MissionActivity) {
	for key, cmd := range t.running {
		if key.session == rec.AgentSessionID && key.subagent == rec.SubagentID && key.tool == strings.ToLower(rec.Tool) {
			cmd.asked = true
			t.running[key] = cmd
		}
	}
}

// closeOutlived ends the commands that cannot run any more after a record of a turn
// or a session, each at the time that its session gives.
func (t *MissionTrace) closeOutlived(rec api.MissionActivity, at func(session string) time.Time) {
	for key := range t.running {
		if t.outlives(rec, key) {
			t.closeRunning(key, at(key.session))
		}
	}
}

// outlives reports whether a record of a turn or a session comes after the command
// has ended: the turn of an agent does not end while its commands run. A subagent
// may outlive its parent's turn, but not the session. A command may start another
// session, which ends with it: its records say nothing about the command, but the
// end of the turn or the session around it says that both are over.
func (t *MissionTrace) outlives(rec api.MissionActivity, key callKey) bool {
	root := rec.SubagentID == ""
	if key.session != rec.AgentSessionID {
		around, known := t.sessions[rec.AgentSessionID]

		return root && known && around.order < t.sessions[key.session].order
	}

	return key.subagent == rec.SubagentID || root && rec.Kind != api.ActivityTurnEnd
}

// closeRunning ends a command whose own end has not come. One that asked for a
// permission was refused.
func (t *MissionTrace) closeRunning(key callKey, at time.Time) {
	cmd := t.running[key]
	delete(t.running, key)

	cmd.to, cmd.refused = at, cmd.asked
	t.cut[key] = len(t.commands)
	t.commands = append(t.commands, cmd)
}

// Touched maps repository-relative paths to the file tool calls that named them.
// roots are the repository root and its other spellings; a path outside all of
// them is dropped.
func (t *MissionTrace) Touched(roots ...string) map[string]AgentTouch {
	touched := map[string]AgentTouch{}

	if len(roots) == 0 {
		return touched
	}

	for _, w := range t.writes {
		rel, ok := relativeToRoots(w.path, t.Cwd, roots)
		if !ok {
			continue
		}

		touch := touched[rel]
		if w.seq >= touch.LastSeq {
			touch.LastSeq, touch.LastAt = w.seq, w.to
		}

		if w.ended {
			touch.Writes++
			touch.WroteAt = w.to
		}

		touched[rel] = touch
	}

	return touched
}

// moment is when something was written, as one look sees it.
type moment struct {
	at, look   time.Time
	slack      time.Duration
	committing bool // only by a command that commits
}

// ran reports whether a command ran at that moment, with those that still run.
func (t *MissionTrace) ran(m moment) bool {
	return slices.ContainsFunc(t.commands, m.fits) || t.stillRuns(m, false)
}

// stillRuns reports whether a command with no end yet, one that asked for a
// permission or one that did not, could have been at work at that moment.
func (t *MissionTrace) stillRuns(m moment, asked bool) bool {
	for _, c := range t.running {
		if c.to = m.look; c.asked == asked && m.fits(c) {
			return true
		}
	}

	return false
}

func (m moment) fits(c shellCommand) bool {
	return (c.commits || !m.committing) && c.holds(m.at, m.slack)
}

// byTime is the one mission whose command ran at that moment, empty for none or
// for several. While a command that asked for a permission could have run then,
// the answer is open: its end will say.
func byTime(traces []*MissionTrace, m moment) (mission string, open bool) {
	if slices.ContainsFunc(traces, func(t *MissionTrace) bool { return t.stillRuns(m, true) }) {
		return "", true
	}

	for _, t := range traces {
		if !t.ran(m) {
			continue
		}

		if mission != "" {
			return "", false
		}

		mission = t.MissionID
	}

	return mission, false
}

// FileLook is one path of a RepoLook, as it is on disk.
type FileLook struct {
	Path        string
	Status      string
	Untracked   bool
	Uncommitted bool
	SHA256      string // empty for a deleted file
	Size        int64
	ModTime     time.Time
}

// CommitLook is one commit made since the mission's start.
type CommitLook struct {
	ID string
	At time.Time // the committer's time
	// InHead says that the folder stands on it. Another branch's commit changed
	// nothing here, so it counts only when the mission made it.
	InHead bool
	Files  map[string]string // path to its change status
}

// RepoLook is what one look at a mission's folder found: every path that is not
// committed or that one of the commits holds, and the commits since the start,
// the newest first.
type RepoLook struct {
	At      time.Time
	Own     bool     // the folder was made for the mission alone
	Roots   []string // the repository root and its other spellings
	Files   []FileLook
	Commits []CommitLook
}

// ChangedPath is what the looks at a mission's folder have found about one path.
type ChangedPath struct {
	Status      string    `json:"status"`
	Untracked   bool      `json:"untracked,omitempty"`
	Uncommitted bool      `json:"uncommitted,omitempty"`
	SHA256      string    `json:"sha256,omitempty"`
	Size        int64     `json:"size,omitempty"`
	ModTime     time.Time `json:"mtime,omitzero"`
	// Listed says that the last look still found the path changed. Evidence is
	// kept for one that is not: the change may come back.
	Listed bool `json:"listed,omitempty"`
	// Commit is the newest commit since the start that holds the path and Oldest
	// the oldest; First and Last are the mission's own. Elsewhere says that Last
	// is not in HEAD: the mission left it on another branch.
	Commit    string    `json:"commit,omitempty"`
	Oldest    string    `json:"oldest_commit,omitempty"`
	Elsewhere bool      `json:"elsewhere,omitempty"`
	CommitAt  time.Time `json:"commit_at,omitzero"`
	First     string    `json:"first_commit,omitempty"`
	Last      string    `json:"last_commit,omitempty"`
	Evidence  []string  `json:"evidence,omitempty"`
	Others    []string  `json:"others,omitempty"` // missions with evidence of their own, the latest last
	// Shared marks a path of the mission that somebody else also changed, and Own
	// is the last content known to be the mission's.
	Shared bool   `json:"shared,omitempty"`
	Own    string `json:"own_sha256,omitempty"`
	// Here says that the path was written in this folder, not only brought in by
	// a commit.
	Here bool `json:"here,omitempty"`

	undecided bool // the newest commit may be of a command that still asks
}

// ChangeLog is the record of what changed in a mission's folder since its start,
// kept beside the mission's activity. Evidence in it is never withdrawn.
type ChangeLog struct {
	StartedAt time.Time `json:"started_at"`
	// Before holds the sha256 of each path that was not committed at the start;
	// it is nil when nobody looked then.
	Before    map[string]string      `json:"before"`
	Paths     map[string]ChangedPath `json:"paths,omitempty"`
	EndedAt   *time.Time             `json:"ended_at,omitempty"`
	Truncated bool                   `json:"truncated,omitempty"`
	// Incomplete says that a look failed or came too late, so evidence may be missing.
	Incomplete bool `json:"incomplete,omitempty"`
}

// Start records what was not committed when the mission began. The look comes a
// moment later: what was written in between did not stand there before.
func (l *ChangeLog) Start(look RepoLook) {
	l.Before = make(map[string]string, len(look.Files))

	for _, f := range look.Files {
		if !f.ModTime.After(l.StartedAt) {
			l.Before[f.Path] = f.SHA256
		}
	}
}

// Observe adds one look to the log. writers are the traces of the missions whose
// commands could write in this folder and committers of those that could commit
// to its repository; the mission's own is in both. When commands of two missions
// fit, neither is named: the hub does not guess.
func (l *ChangeLog) Observe(mission string, look RepoLook, writers, committers []*MissionTrace) {
	paths := make(map[string]ChangedPath, len(l.Paths)+len(look.Files))

	for path, p := range l.Paths {
		p.Listed = false
		paths[path] = p
	}

	seen := make(map[string]bool, len(look.Files))

	for _, f := range look.Files {
		p := paths[f.Path]
		p.Status, p.Untracked, p.Uncommitted = f.Status, f.Untracked, f.Uncommitted
		p.SHA256, p.Size, p.ModTime = f.SHA256, f.Size, f.ModTime
		p.Commit, p.CommitAt, p.Oldest, p.First, p.Last, p.Elsewhere = "", time.Time{}, "", "", "", false
		p.Listed, p.undecided = f.Uncommitted, false
		paths[f.Path] = p
		seen[f.Path] = true
	}

	addCommits(paths, seen, mission, look, committers)

	touched := make(map[string]map[string]AgentTouch, len(writers))
	for _, t := range writers {
		touched[t.MissionID] = t.Touched(look.Roots...)
	}

	for path := range seen {
		switch p := paths[path]; {
		case p.Listed:
			p = l.attribute(path, l.creditCalls(path, p, mission, writers, touched), mission, look, writers)
			if look.Own {
				p = p.inOwnDirectory(mission)
			}

			paths[path] = p
		case len(p.Evidence) == 0 && len(p.Others) == 0:
			delete(paths, path)
		}
	}

	l.Paths = paths
}

func addCommits(paths map[string]ChangedPath, seen map[string]bool, mission string, look RepoLook, committers []*MissionTrace) {
	for _, c := range slices.Backward(look.Commits) {
		by, open := byTime(committers, moment{at: c.At, look: look.At, slack: commitSlack, committing: true})

		if !c.InHead && by != mission {
			continue
		}

		for path := range c.Files {
			if !seen[path] {
				continue
			}

			p := paths[path]
			p.Listed = true

			p.Commit, p.CommitAt, p.Oldest, p.undecided = c.ID, c.At, cmp.Or(p.Oldest, c.ID), open
			if by == mission {
				p.First, p.Last, p.Elsewhere = cmp.Or(p.First, c.ID), c.ID, !c.InHead
			}

			p.credit(mission, by, EvidenceCommit)
			paths[path] = p
		}
	}
}

// creditCalls names the missions whose file tools wrote the path since the start.
func (l *ChangeLog) creditCalls(path string, p ChangedPath, mission string, writers []*MissionTrace, touched map[string]map[string]AgentTouch) ChangedPath {
	for _, t := range writers {
		if touch := touched[t.MissionID][path]; touch.Writes > 0 && !touch.WroteAt.Before(l.StartedAt) {
			p.credit(mission, t.MissionID, EvidenceHook)
		}
	}

	return p
}

// attribute weighs what the time of the last write says.
func (l *ChangeLog) attribute(path string, p ChangedPath, mission string, look RepoLook, writers []*MissionTrace) ChangedPath {
	if p.ModTime.Before(l.StartedAt.Add(-modTimeSlack)) {
		return p // deleted, or last written before the mission
	}

	// Git writes a file too, when it checks out a commit made earlier: that
	// write says nothing about who made the change.
	written := p.Uncommitted || !p.ModTime.After(p.CommitAt.Add(commitSlack))
	p.Here = p.Here || written

	// A call with no end may have been refused, so it counts only for a file
	// written just then.
	fits := func(t *MissionTrace) bool { return t.wrote(path, look.Roots, p.ModTime, modTimeSlack) }
	for _, t := range writers {
		if fits(t) {
			p.credit(mission, t.MissionID, EvidenceHook)
		}
	}

	known := slices.ContainsFunc(writers, fits)

	if m := (moment{at: p.ModTime, look: look.At, slack: modTimeSlack}); written && !known {
		by, open := byTime(writers, m)
		p.credit(mission, by, EvidenceModTime)

		fits = func(t *MissionTrace) bool { return t.ran(m) }
		known = open || slices.ContainsFunc(writers, fits)
	}

	return p.share(known || p.undecided, slices.ContainsFunc(writers, func(t *MissionTrace) bool {
		return t.MissionID == mission && (fits(t) || t.wrote(path, look.Roots, p.ModTime, formatSlack))
	}))
}

// inOwnDirectory gives the mission what was written in the directory made for it. A
// commit from elsewhere that it merged there is not its work.
func (p ChangedPath) inOwnDirectory(mission string) ChangedPath {
	if !p.Uncommitted && !p.Here {
		return p
	}

	p.Evidence = slices.DeleteFunc(slices.Clone(p.Evidence), func(e string) bool { return e == EvidenceOwnDirectory })
	if len(p.Evidence) == 0 {
		p.credit(mission, mission, EvidenceOwnDirectory)
	}

	p.Own, p.Shared = p.SHA256, false

	return p
}

// share marks a path of the mission whose last content came from nobody known.
// The disk says nothing about a version that lies on another branch.
func (p ChangedPath) share(known, own bool) ChangedPath {
	if p.Elsewhere && !p.Uncommitted {
		return p
	}

	own = own || (!p.Uncommitted && p.Last != "" && p.Last == p.Commit)

	switch {
	case own:
		p.Own = p.SHA256
	case len(p.Evidence) > 0 && !known && p.SHA256 != p.Own:
		p.Shared = true
	}

	return p
}

// credit adds evidence for a mission; by is empty when nobody can be named.
func (p *ChangedPath) credit(mission, by, evidence string) {
	switch by {
	case "":
	case mission:
		if !slices.Contains(p.Evidence, evidence) {
			p.Evidence = append(slices.Clone(p.Evidence), evidence)
		}
	default:
		p.Others = append(slices.DeleteFunc(slices.Clone(p.Others), func(id string) bool { return id == by }), by)
	}
}

// wrote reports whether a file tool call that named path was writing at that
// moment.
func (t *MissionTrace) wrote(path string, roots []string, at time.Time, after time.Duration) bool {
	return slices.ContainsFunc(t.writes, func(w fileWrite) bool {
		if at.Before(w.from.Add(-modTimeSlack)) || at.After(w.to.Add(after)) {
			return false
		}

		rel, ok := relativeToRoots(w.path, t.Cwd, roots)

		return ok && rel == path
	})
}

// Listed is the paths that the last look found changed, sorted.
func (l *ChangeLog) Listed() []string {
	var paths []string

	for path, p := range l.Paths {
		if p.Listed {
			paths = append(paths, path)
		}
	}

	slices.Sort(paths)

	return paths
}

// Group says where a path belongs: with the mission's own, with what was there
// before it, or with the rest and why.
func (l *ChangeLog) Group(path string) (group, why string) {
	p := l.Paths[path]

	switch {
	case l.asAtStart(path, p):
		return ChangeGroupBefore, "" // also when the mission wrote it and took that back
	case len(p.Evidence) > 0:
		return ChangeGroupMission, ""
	case l.olderThanStart(p):
		return ChangeGroupBefore, ""
	case len(p.Others) > 0:
		return ChangeGroupOther, WhyMissionPrefix + p.Others[len(p.Others)-1]
	case p.Commit != "" && !p.Uncommitted && !p.Here:
		return ChangeGroupOther, WhyCommitOutside
	default:
		return ChangeGroupOther, WhyUnknown
	}
}

// asAtStart reports whether the path holds what the look at the start found there,
// not committed then or since.
func (l *ChangeLog) asAtStart(path string, p ChangedPath) bool {
	sha, ok := l.Before[path]

	return ok && sha == p.SHA256 && p.Uncommitted && p.Commit == ""
}

// olderThanStart stands in for asAtStart when nobody looked at the start.
func (l *ChangeLog) olderThanStart(p ChangedPath) bool {
	return l.Before == nil && p.Uncommitted && p.Commit == "" && !p.ModTime.IsZero() && p.ModTime.Before(l.StartedAt.Add(-modTimeSlack))
}

// IsShared reports whether somebody else also changed a path of the mission.
func (p ChangedPath) IsShared() bool {
	return len(p.Evidence) > 0 && (p.Shared || len(p.Others) > 0)
}

// LeftAt reports whether the commit is the mission's last of the path, left on a
// branch the folder is not on.
func (p ChangedPath) LeftAt(commit string) bool {
	return p.Elsewhere && commit == p.Last
}
