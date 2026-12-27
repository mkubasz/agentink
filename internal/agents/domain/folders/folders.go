// Package folders says which folder a mission writes in (the one-mission-per-folder rule).
package folders

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

// Folders says which folder a mission writes in, for the rule that one mission at a
// time works in a folder.
type Folders struct {
	// Projects are the registered ones.
	Projects interface{ List() []api.Project }
	// DataDir is the hub's own data folder.
	DataDir string

	mu    sync.Mutex
	roots []string          // the registered ones that known was read with
	known map[string]string // a mission's directory to its folder
}

// Of is the folder that a mission in dir holds: a directory of a mission's own, else
// the project around it. It is empty for the hub's own data folder, where missions
// without a project work side by side.
func (f *Folders) Of(dir string) string {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		resolved = dir // it is not made yet
	}

	if own, ok := gitworktree.Around(resolved); ok {
		return own
	}

	return f.around(dir)
}

// Project is the folder of the registered project that dir lies in, or dir itself.
func (f *Folders) Project(dir string) string {
	return cmp.Or(f.around(dir), dir)
}

// around is the registered project around dir, or dir itself with its links resolved.
// It is empty in the hub's own data folder.
func (f *Folders) around(dir string) string {
	var roots []string

	for _, p := range f.Projects.List() {
		if p.Path != "" {
			roots = append(roots, p.Path)
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.known == nil || !slices.Equal(roots, f.roots) {
		f.roots, f.known = roots, map[string]string{}
	}

	if folder, ok := f.known[dir]; ok {
		return folder
	}

	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return folderAround(filepath.Clean(dir), f.DataDir, roots)
	}

	folder := folderAround(resolved, f.DataDir, roots)
	if resolved == dir { // a link may lead elsewhere the next time
		f.known[dir] = folder
	}

	return folder
}

// folderAround is the innermost of the roots and the data folder that holds dir. It
// compares directories, not names: a disk may take two spellings for one.
func folderAround(dir, dataDir string, roots []string) string {
	data, _ := os.Stat(dataDir)
	infos := make([]os.FileInfo, len(roots))

	for i, root := range roots {
		infos[i], _ = os.Stat(root)
	}

	for at := dir; ; at = filepath.Dir(at) {
		if info, err := os.Stat(at); err == nil {
			is := func(other os.FileInfo) bool { return other != nil && os.SameFile(info, other) }

			if i := slices.IndexFunc(infos, is); i >= 0 {
				return roots[i]
			}

			if is(data) {
				return ""
			}
		}

		if at == filepath.Dir(at) {
			return dir
		}
	}
}
