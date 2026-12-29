package migrate

// Kind says where a path of the old data directory belongs once the layout is split.
type Kind string

// The kinds of path.
const (
	// KindProfile data belongs to one profile: users/<user>/profiles/<profile>/<path>.
	KindProfile Kind = "profile"
	// KindInstance data is shared by the whole instance: instance/<path>.
	KindInstance Kind = "instance"
	// KindDisposable data is rebuilt or recreated by the hub (index, render cache) and is left where it is.
	KindDisposable Kind = "disposable"
	// KindRuntime files belong to a running process (locks, sockets) and are left where they are.
	KindRuntime Kind = "runtime"
	// KindForeign data is state of another program that may share the directory (the host daemon) and is never moved.
	KindForeign Kind = "foreign"
)

// Entry classifies one top-level path of the old data directory.
type Entry struct {
	// Name is the path relative to the data directory.
	Name string
	Kind Kind
	// Writer names the code that creates it, for the architecture note.
	Writer string
	// Note carries the decision or the open point.
	Note string
	// Unsure marks a classification the owner has not confirmed.
	Unsure bool
}

// Inventory is every path the hub writes directly under its data directory, found by
// grepping DataDir across the repository (INK-69, "Path inventory"). A path that is not
// listed here is reported as unknown and left in place; the whole directory is in the backup.
func Inventory() []Entry {
	return append([]Entry(nil), inventory...)
}

// HubProject is the project whose log holds devices, hosts and world selections (Q8 = A:
// it moves whole to the instance store).
const HubProject = "hub"

// ProjectsDir is the old top-level directory of the per-project event logs.
const ProjectsDir = "projects"

var inventory = []Entry{
	{
		Name: "projects", Kind: KindProfile, Writer: "eventlog.Store (events.jsonl), renderpage (pages/), project markdown",
		Note: "each child moves to the profile; projects/hub moves whole to instance/projects/hub (Q8 = A); the emptied directory is removed last",
	},
	{Name: "decision-graph.jsonl", Kind: KindProfile, Writer: "app/knowledge.go (knowledge store)"},
	{Name: "business-reports.jsonl", Kind: KindProfile, Writer: "app/knowledge.go (report store)"},
	{Name: "orders.json", Kind: KindProfile, Writer: "app/orders.go (orders store)"},
	{Name: "improve.json", Kind: KindProfile, Writer: "app/orders.go (orders improve store)"},
	{Name: "scouts", Kind: KindProfile, Writer: "scout/domain report store, scout/manage (reports, sandbox labs)"},
	{Name: "missions", Kind: KindProfile, Writer: "agents/dispatchmission (default mission workspaces)"},
	{Name: "attachments", Kind: KindProfile, Writer: "app/workspace (uploaded attachments)"},
	{Name: "activity", Kind: KindProfile, Writer: "platform/activitylog (activity/<mission>/activity.jsonl, changes.json)"},
	{
		Name: "workflows", Kind: KindProfile, Writer: "app/app.go WorkflowDir, cli/spec sync (workflow library)",
		Note: "Q12 = B: per profile; the CLI reads <data>/workflows today and must follow the new path (H-track)",
	},
	{Name: "scout-equipment.json", Kind: KindInstance, Writer: "app/app.go openAuxiliaryVaults", Note: "Q11 = A: credentials stay per instance"},
	{Name: "steward.json", Kind: KindInstance, Writer: "app/app.go openAuxiliaryVaults", Note: "Q11 = A: the provider vault is host-level"},
	{
		Name: "hosts", Kind: KindInstance, Writer: "app/hosts.go (links/<host>/link.json), app/branches.go (relay branches)",
		Note: "the registry of enrolled machines is the instance's; per-profile link state is not split in this step", Unsure: true,
	},
	{Name: "hooks", Kind: KindInstance, Writer: "app/hooks.go (claude-settings.json, pi extension), hookprovider transcript state"},
	{Name: "dav", Kind: KindInstance, Writer: "app/app.go WebDAV share", Note: "instance until client tokens are bound to a profile (rollout step d)"},
	{Name: "profiles.json", Kind: KindInstance, Writer: "platform/config ProfilesFile default", Note: "agent profiles catalog, not tenancy profiles"},
	{Name: "skills.json", Kind: KindInstance, Writer: "platform/config SkillsFile default"},
	{Name: "hub.duckdb", Kind: KindDisposable, Writer: "app/app.go openHubStores", Note: "rebuilt from events.jsonl (ADR 0012); the profile gets its own index.duckdb; left in place, never read again"},
	{Name: "hub.duckdb.wal", Kind: KindDisposable, Writer: "DuckDB write-ahead log of hub.duckdb"},
	{Name: "render", Kind: KindDisposable, Writer: "app/app.go Typst render directory", Note: "render cache; left in place"},
	{Name: "inkd.lock", Kind: KindRuntime, Writer: "cmd/agentinkd lockData"},
	{Name: "agentink.sock", Kind: KindRuntime, Writer: "platform/config SocketPath fallback when XDG_RUNTIME_DIR is unset"},
	{
		Name: "host", Kind: KindForeign, Writer: "daemon (agentink-cli host): identity, spool, ledger, missions, questions",
		Note: "state of the remote-host daemon, which uses its own data directory; its projects/ root is a different thing from the hub's", Unsure: true,
	},
	{Name: "backups", Kind: KindRuntime, Writer: "backups local target (layout.BackupsDir)", Note: "INK-52 backup sets; never moved, never swept into a set"},
	{Name: "backup-stage", Kind: KindRuntime, Writer: "backups run (layout.BackupStageDir)", Note: "temporary files of a backup run"},
	{Name: "restore-pending", Kind: KindRuntime, Writer: "backups restore (layout.RestorePendingDir)", Note: "a verified restore waiting for the next start"},
	{Name: instanceName, Kind: KindInstance, Writer: "tenancy.InstanceDir (new layout)", Note: "already in the new layout"},
	{Name: "users", Kind: KindProfile, Writer: "tenancy.Scope.Dir (new layout; the session log is written there already)", Note: "already in the new layout"},
}
