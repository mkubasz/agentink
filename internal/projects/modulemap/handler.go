// Package modulemap is the slice behind a project's module map (ADR 0021):
// the owner saves the whole map from the panel, everything else reads it.
package modulemap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/projects/domain"
)

// ErrStale is returned when the map changed after the edit started.
var ErrStale = errors.New("modulemap: the module map changed in the meantime; reload it and save again")

// Publisher is the bus the slice emits to.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves registered projects by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Handler reads and replaces module maps.
type Handler struct {
	bus      Publisher
	projects Projects
	maps     *domain.ModuleMaps
	now      func() time.Time

	mu sync.Mutex // one save at a time, so the revision check holds until the event is applied
}

// New wires the slice. now may be nil for the wall clock.
func New(bus Publisher, projects Projects, maps *domain.ModuleMaps, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{bus: bus, projects: projects, maps: maps, now: now}
}

// Get returns the project's map; a project whose map was never saved has an
// empty one at revision 0.
func (h *Handler) Get(slug string) (api.ProjectModulesResponse, error) {
	proj, err := h.projects.Get(slug)
	if err != nil {
		return api.ProjectModulesResponse{}, err
	}

	m := h.maps.Get(slug)
	resp := api.ProjectModulesResponse{ProjectModules: m, MissingPaths: MissingPaths(proj.Path, modulePaths(m.Modules))}
	resp.MissingDependencies = h.missingDependencies(m.Modules)

	return resp, nil
}

func modulePaths(modules []api.ProjectModule) []string {
	paths := make([]string, 0, len(modules))
	for _, m := range modules {
		paths = append(paths, m.Path)
	}

	return paths
}

// missingDependencies lists the paths that are not in the other projects now,
// each once, without the owner's note.
func (h *Handler) missingDependencies(modules []api.ProjectModule) []api.ModuleDependency {
	byProject := map[string][]string{}

	for _, m := range modules {
		for _, d := range m.Dependencies {
			if !slices.Contains(byProject[d.Project], d.Path) {
				byProject[d.Project] = append(byProject[d.Project], d.Path)
			}
		}
	}

	var missing []api.ModuleDependency

	for _, slug := range slices.Sorted(maps.Keys(byProject)) {
		paths := byProject[slug]
		if proj, err := h.projects.Get(slug); err == nil {
			paths = MissingPaths(proj.Path, paths)
		}

		for _, path := range paths {
			missing = append(missing, api.ModuleDependency{Project: slug, Path: path})
		}
	}

	return missing
}

// Set replaces the project's map. The command names the revision it started
// from; any other current revision is ErrStale.
func (h *Handler) Set(ctx context.Context, slug string, cmd Command) (api.ProjectModulesResponse, error) {
	if _, err := h.projects.Get(slug); err != nil {
		return api.ProjectModulesResponse{}, err
	}

	set := domain.ModulesSet{ProductionRef: cmd.ProductionRef, Modules: cmd.Modules}
	if err := set.Validate(slug); err != nil {
		return api.ProjectModulesResponse{}, err
	}

	if err := h.checkSuppliers(set.Modules); err != nil {
		return api.ProjectModulesResponse{}, err
	}

	if err := h.publish(ctx, slug, cmd.Revision, set); err != nil {
		return api.ProjectModulesResponse{}, err
	}

	return h.Get(slug)
}

func (h *Handler) checkSuppliers(modules []api.ProjectModule) error {
	for _, m := range modules {
		for _, d := range m.Dependencies {
			if _, err := h.projects.Get(d.Project); err != nil {
				return fmt.Errorf("%w: %q is not registered", domain.ErrBadDependency, d.Project)
			}
		}
	}

	return nil
}

func (h *Handler) publish(ctx context.Context, slug string, from int, set domain.ModulesSet) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	if cur := h.maps.Get(slug).Revision; cur != from {
		return fmt.Errorf("%w (revision %d, saved from %d)", ErrStale, cur, from)
	}

	set.Revision = from + 1

	data, err := json.Marshal(set)
	if err != nil {
		return fmt.Errorf("modulemap: encode event: %w", err)
	}

	now := h.now()
	e := eventlog.Envelope{
		ID: eventlog.NewID(now), Type: EventSet, At: now,
		Project: slug, Subject: "project/" + slug, Rev: 1, Data: data,
	}
	e.CorrelationID = e.ID

	if err := h.bus.Publish(ctx, e); err != nil {
		return fmt.Errorf("modulemap: publish: %w", err)
	}

	return nil
}

// MissingPaths lists the paths that are not found inside the project folder now.
// A link that leaves the folder counts as missing, and so does any link with an
// absolute target: os.Root follows none. So does a name in other letter case:
// some disks open it, but git and the map compare names letter by letter.
func MissingPaths(projectPath string, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}

	root, err := os.OpenRoot(projectPath)
	if err != nil {
		return paths
	}

	defer func() { _ = root.Close() }()

	var missing []string

	names := map[string][]string{}

	for _, path := range paths {
		if _, err := root.Stat(filepath.FromSlash(path)); err != nil || otherCase(root, path, names) {
			missing = append(missing, path)
		}
	}

	return missing
}

// otherCase reports whether a part of path is on the disk only in other letter
// case. names keeps the folders already read.
func otherCase(root *os.Root, path string, names map[string][]string) bool {
	dir := "."

	for part := range strings.SplitSeq(path, "/") {
		list, seen := names[dir]
		if !seen {
			if f, err := root.Open(dir); err == nil {
				list, _ = f.Readdirnames(-1)
				_ = f.Close()
			}

			names[dir] = list
		}

		if !slices.Contains(list, part) && slices.ContainsFunc(list, func(name string) bool { return strings.EqualFold(name, part) }) {
			return true
		}

		dir = filepath.Join(dir, part)
	}

	return false
}
