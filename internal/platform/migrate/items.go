package migrate

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

func destFor(kind Kind, name, profileDir, instDir string) string {
	if kind == KindProfile {
		return filepath.Join(profileDir, name)
	}

	if kind == KindInstance {
		return filepath.Join(instDir, name)
	}

	return ""
}

// addEntry plans one top-level inventory path (never projects/).
func (p *Plan) addEntry(s Snapshot, e Entry, top map[string]Node, exists func(string) bool, profileDir, instDir string) {
	if e.Name == instanceName || e.Name == "users" {
		return // the new layout's own directories are not part of the old one
	}

	src := filepath.Join(s.DataDir, e.Name)
	node, present := top[e.Name]

	if e.Kind != KindProfile && e.Kind != KindInstance {
		if present {
			p.Items = append(p.Items, Item{Name: e.Name, Source: src, Kind: e.Kind, Op: OpLeave, State: StateLeft, Bytes: node.Bytes, Files: node.Files, Symlink: node.Symlink, Note: e.Note})
		}

		return
	}

	dst := destFor(e.Kind, e.Name, profileDir, instDir)
	it := Item{Name: e.Name, Source: src, Dest: dst, Kind: e.Kind, Op: OpMove, Bytes: node.Bytes, Files: node.Files, Symlink: node.Symlink, Note: e.Note}

	switch dstExists := exists(dst); {
	case present && dstExists:
		if canReplaceEmptyDir(s, node, dst) {
			it.State = StatePending
		} else {
			it.State = StateConflict
		}
	case present:
		it.State = StatePending
	case dstExists:
		it.State = StateDone
	default:
		return // neither side exists: nothing to do
	}

	p.addMove(s, it)
}

func canReplaceEmptyDir(s Snapshot, node Node, dst string) bool {
	return node.Dir && !node.Symlink && s.EmptyDir != nil && s.EmptyDir(dst)
}

// addMove records a move and its warnings and the filesystem check.
func (p *Plan) addMove(s Snapshot, it Item) {
	if it.Symlink {
		p.Warnings = append(p.Warnings, it.Name+" is a symbolic link: it is moved as a link and its target is not followed")
	}

	if it.State == StatePending && s.SameDevice != nil && !s.SameDevice(it.Source, it.Dest) {
		it.CrossDevice = true
	}

	p.Items = append(p.Items, it)
}

// addProjects plans the children of projects/: the hub log to the instance, every other project to the profile.
func (p *Plan) addProjects(s Snapshot, top map[string]Node, exists func(string) bool, profileDir, instDir string) error {
	node := top[ProjectsDir]
	if node.Symlink {
		return fmt.Errorf("%w: resolve %s first, links are never followed", ErrSymlinkProjects, filepath.Join(s.DataDir, ProjectsDir))
	}

	if !node.Dir {
		return fmt.Errorf("%w: %s is not a directory", ErrMixedLayout, filepath.Join(s.DataDir, ProjectsDir))
	}

	children := slices.Clone(s.Projects)
	slices.SortFunc(children, func(a, b Node) int { return strings.Compare(a.Name, b.Name) })

	for _, c := range children {
		src := filepath.Join(s.DataDir, ProjectsDir, c.Name)

		if !slug.MatchString(c.Name) || (!c.Dir && !c.Symlink) {
			p.Items = append(p.Items, Item{
				Name: filepath.Join(ProjectsDir, c.Name), Source: src, Kind: KindUnknown, Op: OpLeave, State: StateLeft, Bytes: c.Bytes, Files: c.Files,
				Note: "not a project directory (the event store ignores it); left in place",
			})
			p.Warnings = append(p.Warnings, fmt.Sprintf("%s/%s is not a project directory and stays where it is", ProjectsDir, c.Name))

			continue
		}

		kind, dst := KindProfile, filepath.Join(profileDir, ProjectsDir, c.Name)
		note := ""

		if c.Name == HubProject {
			kind, dst, note = KindInstance, filepath.Join(instDir, ProjectsDir, HubProject), "devices, hosts and world selections; moves whole (Q8 = A)"
		}

		it := Item{Name: filepath.Join(ProjectsDir, c.Name), Source: src, Dest: dst, Kind: kind, Op: OpMove, Bytes: c.Bytes, Files: c.Files, Symlink: c.Symlink, Note: note}
		it.State = StatePending

		if exists(dst) {
			it.State = StateConflict
		}

		p.addMove(s, it)
	}

	return nil
}

// addUnknown reports every top-level path the inventory does not list.
func (p *Plan) addUnknown(top []Node, known map[string]bool) {
	nodes := slices.Clone(top)
	slices.SortFunc(nodes, func(a, b Node) int { return strings.Compare(a.Name, b.Name) })

	for _, n := range nodes {
		if known[n.Name] {
			continue
		}

		p.Items = append(p.Items, Item{
			Name: n.Name, Source: filepath.Join(p.DataDir, n.Name), Kind: KindUnknown, Op: OpLeave, State: StateLeft, Bytes: n.Bytes, Files: n.Files, Symlink: n.Symlink,
			Note: "not in the inventory; left in place and covered by the backup",
		})
		p.Warnings = append(p.Warnings, n.Name+" is not in the path inventory and stays where it is")
	}
}

// verdict turns conflicts and cross-filesystem moves into the error that stops the plan.
func (p *Plan) verdict() error {
	var errs []error

	if c := p.Conflicts(); len(c) > 0 {
		errs = append(errs, fmt.Errorf("%w: %s (resolve by hand or roll back)", ErrConflict, names(c)))
	}

	if x := p.filter(func(i Item) bool { return i.CrossDevice }); len(x) > 0 {
		errs = append(errs, fmt.Errorf("%w: %s (put the data directory on one filesystem)", ErrCrossDevice, names(x)))
	}

	return errors.Join(errs...)
}

func names(items []Item) string {
	out := make([]string, 0, len(items))
	for _, i := range items {
		out = append(out, i.Name)
	}

	return strings.Join(out, ", ")
}
