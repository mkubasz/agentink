package domain

import "strings"

// The names directly under instance/ or a profile directory that a set never holds and a restore
// carries over or drops: locks, the migration journal, this machine's run history, temporary files
// and the derived index. They are the same for the snapshotter and the restore, so they live here.

var instanceRootSkip = map[string]bool{
	"migrate.lock": true, "migration.json": true, "migration.json.partial": true, "backup-history.jsonl": true,
}

var profileRootSkip = map[string]bool{"index.duckdb": true, "index.duckdb.wal": true, "index.duckdb.tmp": true, ReservedDir: true}

// ReservedDir is the directory name, inside a profile's part of a set, that holds generated parts
// (the index export and the schema snapshot). A real file of that name is never swept.
const ReservedDir = ".backup"

func rootSkipped(name string, skip map[string]bool) bool {
	return skip[name] || IsTempName(name) || strings.HasSuffix(name, ".partial") || strings.HasSuffix(name, ".lock")
}

// InstanceRootSkipped reports whether a direct child of instance/ is not part of a set. A restore
// keeps such a file where it is.
func InstanceRootSkipped(name string) bool { return rootSkipped(name, instanceRootSkip) }

// ProfileRootSkipped reports whether a direct child of a profile directory is not part of a set.
// A restore drops the derived index; the hub rebuilds it when the profile opens.
func ProfileRootSkipped(name string) bool { return rootSkipped(name, profileRootSkip) }

// IsTempName reports whether a name is a temporary file of atomicfile, skipped at any depth.
func IsTempName(name string) bool { return strings.HasPrefix(name, ".tmp-") }
