package domain

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// EventModulesSet is the type of the event that replaces a project's module
// map (ADR 0021).
const EventModulesSet = "ProjectModulesSet"

// Levels of a module's importance and priority.
const (
	LevelHigh = "high"
	LevelLow  = "low"
)

// DefaultProductionRef is where a project's changes count as shipped until the
// owner names another ref.
const DefaultProductionRef = "origin/main"

// Bounds of one map. The lengths are in characters.
const (
	MaxModules            = 200
	MaxModuleDependencies = 20
	MaxModulePath         = 400
	MaxModuleName         = 80
	MaxModuleNote         = 280
)

// Validation errors of a module map.
var (
	ErrBadModulePath    = errors.New("projects: module path must be a file or a folder inside the project, relative to it")
	ErrDuplicateModule  = errors.New("projects: module path is in the map twice")
	ErrBadLevel         = errors.New("projects: importance and priority are high or low")
	ErrModuleTooLong    = errors.New("projects: module text is too long")
	ErrTooManyModules   = errors.New("projects: too many entries in the module map")
	ErrBadProductionRef = errors.New("projects: production ref must be a branch or a tag, such as origin/main")
	ErrBadDependency    = errors.New("projects: a dependency names another registered project")
)

// IsModuleError reports whether err is the owner's input and not the hub's
// fault.
func IsModuleError(err error) bool {
	return slices.ContainsFunc([]error{
		ErrBadModulePath, ErrDuplicateModule, ErrBadLevel, ErrModuleTooLong,
		ErrTooManyModules, ErrBadProductionRef, ErrBadDependency,
	}, func(target error) bool { return errors.Is(err, target) })
}

var productionRefRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,79}$`)

// ModulesSet is the payload of ProjectModulesSet: the whole map at a revision.
type ModulesSet struct {
	Revision      int                 `json:"revision"`
	ProductionRef string              `json:"production_ref"`
	Modules       []api.ProjectModule `json:"modules"`
}

// Validate checks the map of project, fills the defaults and puts the modules
// in the order everything shows them in: in progress first, then the
// important ones, then by path.
func (s *ModulesSet) Validate(project string) error {
	s.ProductionRef = strings.TrimSpace(s.ProductionRef)
	if s.ProductionRef == "" {
		s.ProductionRef = DefaultProductionRef
	}

	if !productionRefRe.MatchString(s.ProductionRef) || strings.Contains(s.ProductionRef, "..") {
		return fmt.Errorf("%w: %q", ErrBadProductionRef, s.ProductionRef)
	}

	if len(s.Modules) > MaxModules {
		return fmt.Errorf("%w: at most %d modules", ErrTooManyModules, MaxModules)
	}

	seen := make(map[string]bool, len(s.Modules))
	out := make([]api.ProjectModule, 0, len(s.Modules))

	for _, raw := range s.Modules {
		m, err := normalizeModule(project, raw)
		if err != nil {
			return err
		}

		if seen[m.Path] {
			return fmt.Errorf("%w: %q", ErrDuplicateModule, m.Path)
		}

		seen[m.Path] = true
		out = append(out, m)
	}

	sort.SliceStable(out, func(i, j int) bool { return moduleLess(out[i], out[j]) })

	s.Modules = out

	return nil
}

func moduleLess(a, b api.ProjectModule) bool {
	if a.Priority != b.Priority {
		return a.Priority == LevelHigh
	}

	if a.Importance != b.Importance {
		return a.Importance == LevelHigh
	}

	return a.Path < b.Path
}

func normalizeModule(project string, m api.ProjectModule) (api.ProjectModule, error) {
	var err error

	if m.Path, err = cleanModulePath(m.Path); err != nil {
		return m, err
	}

	if m.Importance, err = cleanLevel(m.Importance); err != nil {
		return m, err
	}

	if m.Priority, err = cleanLevel(m.Priority); err != nil {
		return m, err
	}

	if m.Name, err = cleanModuleText("name", m.Name, MaxModuleName); err != nil {
		return m, err
	}

	if m.Name == "" {
		m.Name = m.Path
	}

	if m.Note, err = cleanModuleText("note", m.Note, MaxModuleNote); err != nil {
		return m, err
	}

	m.Dependencies, err = normalizeDependencies(project, m.Dependencies)

	return m, err
}

func normalizeDependencies(project string, deps []api.ModuleDependency) ([]api.ModuleDependency, error) {
	if len(deps) > MaxModuleDependencies {
		return nil, fmt.Errorf("%w: at most %d dependencies in a module", ErrTooManyModules, MaxModuleDependencies)
	}

	out := make([]api.ModuleDependency, 0, len(deps))

	for _, d := range deps {
		d.Project = strings.TrimSpace(d.Project)
		if d.Project == project || !slugRe.MatchString(d.Project) {
			return nil, fmt.Errorf("%w: %q", ErrBadDependency, d.Project)
		}

		var err error

		if d.Path, err = cleanModulePath(d.Path); err != nil {
			return nil, err
		}

		if d.Note, err = cleanModuleText("dependency note", d.Note, MaxModuleNote); err != nil {
			return nil, err
		}

		if !slices.ContainsFunc(out, func(o api.ModuleDependency) bool { return o.Project == d.Project && o.Path == d.Path }) {
			out = append(out, d)
		}
	}

	if len(out) == 0 {
		return nil, nil
	}

	return out, nil
}

// cleanModulePath accepts a path inside the project and nothing that could
// leave it, end a prompt line or close the code span it is printed in.
func cleanModulePath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" || utf8.RuneCountInString(p) > MaxModulePath || !utf8.ValidString(p) ||
		strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\`") || strings.ContainsFunc(p, unicode.IsControl) {
		return "", fmt.Errorf("%w: %q", ErrBadModulePath, raw)
	}

	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%w: %q", ErrBadModulePath, raw)
	}

	return clean, nil
}

func cleanLevel(raw string) (string, error) {
	switch strings.TrimSpace(raw) {
	case LevelHigh:
		return LevelHigh, nil
	case LevelLow, "":
		return LevelLow, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrBadLevel, raw)
	}
}

// cleanModuleText makes the owner's text one line; it ends up in a list and in
// a prompt line.
func cleanModuleText(field, raw string, limit int) (string, error) {
	text := strings.Join(strings.Fields(strings.ToValidUTF8(raw, "")), " ")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}

		return r
	}, text)

	if n := utf8.RuneCountInString(text); n > limit {
		return "", fmt.Errorf("%w: %s has %d characters, at most %d", ErrModuleTooLong, field, n, limit)
	}

	return text, nil
}

// MatchModule finds the module a project-relative path belongs to: the path
// itself or a folder above it, the longest one when several match.
func MatchModule(modules []api.ProjectModule, file string) (api.ProjectModule, bool) {
	var best api.ProjectModule

	for _, m := range modules {
		if PathInside(m.Path, file) && len(m.Path) > len(best.Path) {
			best = m
		}
	}

	return best, best.Path != ""
}

// IsCritical reports whether the owner marked the module as more important.
func IsCritical(m api.ProjectModule) bool { return m.Importance == LevelHigh }

// CriticalModule finds the critical module a project-relative path belongs to.
// The longest path decides, so a part of one the owner marked as less important
// is not in it.
func CriticalModule(modules []api.ProjectModule, file string) (api.ProjectModule, bool) {
	m, ok := MatchModule(modules, file)

	return m, ok && IsCritical(m)
}

// PathInside reports whether file is dir or lies under it, by whole segments.
func PathInside(dir, file string) bool {
	return file == dir || strings.HasPrefix(file, dir+"/")
}

// ModuleMaps is the projection of every ProjectModulesSet event: the current
// map of each project. It is safe for concurrent use.
type ModuleMaps struct {
	mu     sync.RWMutex
	bySlug map[string]api.ProjectModules
}

// NewModuleMaps returns an empty projection.
func NewModuleMaps() *ModuleMaps { return &ModuleMaps{bySlug: map[string]api.ProjectModules{}} }

// Apply folds one event; events of other types are ignored.
func (p *ModuleMaps) Apply(e eventlog.Envelope) error {
	if e.Type != EventModulesSet {
		return nil
	}

	var d ModulesSet
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("projects: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	at := e.At

	p.mu.Lock()
	defer p.mu.Unlock()

	p.bySlug[e.Project] = api.ProjectModules{
		Project: e.Project, Revision: d.Revision, ProductionRef: d.ProductionRef, Modules: d.Modules, UpdatedAt: &at,
	}

	return nil
}

// Get returns a copy of the project's map; a project whose map was never saved
// gets an empty one at revision 0.
func (p *ModuleMaps) Get(slug string) api.ProjectModules {
	p.mu.RLock()
	defer p.mu.RUnlock()

	m, ok := p.bySlug[slug]
	if !ok {
		return api.ProjectModules{Project: slug, ProductionRef: DefaultProductionRef, Modules: []api.ProjectModule{}}
	}

	modules := make([]api.ProjectModule, len(m.Modules))
	for i, mod := range m.Modules {
		mod.Dependencies = slices.Clone(mod.Dependencies)
		modules[i] = mod
	}

	m.Modules = modules

	return m
}

// ModuleConsumer is a project with a module that depends on Path.
type ModuleConsumer struct {
	Project string
	Path    string
}

// Consumers lists who depends on a path in the project, sorted by project.
func (p *ModuleMaps) Consumers(slug string) []ModuleConsumer {
	p.mu.RLock()
	defer p.mu.RUnlock()

	var out []ModuleConsumer

	for consumer, m := range p.bySlug {
		for _, mod := range m.Modules {
			for _, d := range mod.Dependencies {
				if d.Project == slug {
					out = append(out, ModuleConsumer{Project: consumer, Path: d.Path})
				}
			}
		}
	}

	slices.SortFunc(out, func(a, b ModuleConsumer) int {
		return cmp.Or(strings.Compare(a.Project, b.Project), strings.Compare(a.Path, b.Path))
	})

	return out
}
