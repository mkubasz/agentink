package specguard

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Validate checks the recorded plan, never actual subsequent edit ownership.
func (p Plan) Validate(root string) error {
	if err := validateHeader(p); err != nil {
		return err
	}

	requirements, err := indexIDs(p.Requirements, func(r Requirement) string { return r.ID })
	if err != nil {
		return err
	}

	checks, err := indexIDs(p.Checks, func(c Check) string { return c.ID })
	if err != nil {
		return err
	}

	tasks, err := indexIDs(p.Tasks, func(t Task) string { return t.ID })
	if err != nil {
		return err
	}

	if err := validateChecks(root, checks); err != nil {
		return err
	}

	if err := validateRequirements(requirements, checks); err != nil {
		return err
	}

	if err := validateTasks(root, tasks, requirements, checks); err != nil {
		return err
	}

	if err := validateDAG(tasks); err != nil {
		return err
	}

	if err := validateParallel(p.Parallel, tasks); err != nil {
		return err
	}

	if err := validateProgress(p.Progress, tasks, checks); err != nil {
		return err
	}

	return validateInherited(p.Inherited)
}

func validateHeader(p Plan) error {
	if p.Version != 1 || !idPattern.MatchString(p.Spec) || !idPattern.MatchString(p.Part) {
		return invalid("unknown version or invalid spec/part id")
	}

	if p.Kind != "change" && p.Kind != "fix" {
		return invalid("unknown plan kind")
	}

	if !bounded(len(p.Tasks)) || !bounded(len(p.Requirements)) || !bounded(len(p.Checks)) {
		return invalid("requirements, tasks and checks must each contain 1..512 entries")
	}

	return nil
}

func invalid(reason string) error { return fmt.Errorf("%w: %s", ErrInvalidPlan, reason) }

func bounded(n int) bool { return n > 0 && n <= 512 }

func indexIDs[T any](items []T, id func(T) string) (map[string]T, error) {
	out := make(map[string]T, len(items))
	for _, item := range items {
		key := id(item)
		if !idPattern.MatchString(key) {
			return nil, invalid("invalid id: " + key)
		}

		if _, exists := out[key]; exists {
			return nil, invalid("duplicate id: " + key)
		}

		out[key] = item
	}

	return out, nil
}

func knownRefs[T any](refs []string, values map[string]T, required bool) error {
	if required && len(refs) == 0 {
		return invalid("missing proof or requirement reference")
	}

	seen := map[string]bool{}

	for _, ref := range refs {
		_, ok := values[ref]
		if !ok || seen[ref] {
			return invalid("unknown or repeated reference: " + ref)
		}

		seen[ref] = true
	}

	return nil
}

func validStage(stage string) bool {
	return slices.Contains([]string{"execution", "local", "acceptance", "close"}, stage)
}

func validateChecks(root string, checks map[string]Check) error {
	for _, c := range checks {
		if err := validateInvocation(c); err != nil {
			return err
		}

		if err := validateCheckPolicy(c); err != nil {
			return err
		}

		if err := literalPath(root, c.Cwd, true); err != nil {
			return err
		}
	}

	return nil
}

func validateInvocation(c Check) error {
	if len(c.Argv) == 0 || strings.TrimSpace(c.Argv[0]) == "" || c.Timeout < 1 || c.Timeout > 3600 {
		return invalid("missing argv or invalid timeout: " + c.ID)
	}

	for _, arg := range c.Argv {
		if strings.ContainsRune(arg, 0) {
			return invalid("nul byte in argv: " + c.ID)
		}
	}

	for _, key := range c.Env {
		if key == "" || strings.ContainsAny(key, "=\x00") {
			return invalid("invalid declared environment name")
		}
	}

	return nil
}

func validateCheckPolicy(c Check) error {
	if !validStage(c.Stage) || !slices.Contains([]string{"agent", "owner"}, c.Starter) {
		return invalid("unknown stage or starter: " + c.ID)
	}

	if !slices.Contains([]string{"local", "devices", "paid", "shared"}, c.Place) || (c.Place != "local" && c.Starter != "owner") {
		return invalid("nonlocal checks must be owner-started: " + c.ID)
	}

	if !slices.Contains([]string{"exit-zero", "e2e-loop", "go-tests"}, c.Predicate) {
		return invalid("unknown acceptance predicate: " + c.ID)
	}

	return nil
}

func validateRequirements(requirements map[string]Requirement, checks map[string]Check) error {
	for _, r := range requirements {
		if strings.TrimSpace(r.Outcome) == "" || strings.TrimSpace(r.Basis) == "" || !validStage(r.Stage) {
			return invalid("missing outcome, basis or stage: " + r.ID)
		}

		if err := knownRefs(r.Checks, checks, true); err != nil {
			return err
		}
	}

	return nil
}

func validateTasks(root string, tasks map[string]Task, requirements map[string]Requirement, checks map[string]Check) error {
	for _, t := range tasks {
		if strings.TrimSpace(t.Title) == "" || len(t.Writes) == 0 {
			return invalid("missing title or planned writes: " + t.ID)
		}

		if err := knownRefs(t.Requirements, requirements, true); err != nil {
			return err
		}

		if err := knownRefs(t.Proofs, checks, true); err != nil {
			return err
		}

		if err := knownRefs(t.Needs, tasks, false); err != nil {
			return err
		}

		for _, path := range t.Writes {
			if err := literalPath(root, path, false); err != nil {
				return err
			}
		}
	}

	return nil
}

func literalPath(root, name string, cwd bool) error {
	clean := strings.TrimSuffix(name, "/")
	if clean == "." && cwd {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			return invalid("repository root must exist and be a directory")
		}

		return nil
	}

	if ambiguousPath(clean) {
		return invalid("ambiguous or nonliteral path: " + name)
	}

	parts := strings.Split(clean, "/")
	if parts[0] == ".." || parts[0] == ".git" {
		return invalid("path escapes source tree: " + name)
	}

	return checkPathComponents(root, clean, cwd)
}

func ambiguousPath(name string) bool {
	return name == "" || name == "." || filepath.IsAbs(name) || strings.ContainsAny(name, "\\:*?[]\x00") || filepath.ToSlash(filepath.Clean(name)) != name
}

func checkPathComponents(root, name string, cwd bool) error {
	current := root
	for _, part := range strings.Split(name, "/") {
		current = filepath.Join(current, part)

		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			if cwd {
				return invalid("check cwd does not exist: " + name)
			}

			return nil
		}

		if err != nil {
			return fmt.Errorf("%w: path: %w", ErrInvalidPlan, err)
		}

		if info.Mode()&os.ModeSymlink != 0 {
			return invalid("symlink makes planned path ambiguous: " + name)
		}
	}

	if cwd {
		info, err := os.Stat(current)
		if err != nil || !info.IsDir() {
			return invalid("check cwd is not a directory: " + name)
		}
	}

	return nil
}

func validateDAG(tasks map[string]Task) error {
	state := map[string]int{}

	var visit func(string) error

	visit = func(id string) error {
		if state[id] == 1 {
			return invalid("dependency cycle at " + id)
		}

		if state[id] == 2 {
			return nil
		}

		state[id] = 1
		for _, parent := range tasks[id].Needs {
			if err := visit(parent); err != nil {
				return err
			}
		}

		state[id] = 2

		return nil
	}
	for id := range tasks {
		if err := visit(id); err != nil {
			return err
		}
	}

	return nil
}

func dependsOn(tasks map[string]Task, id, ancestor string) bool {
	seen := map[string]bool{}

	pending := []string{id}
	for len(pending) > 0 {
		last := len(pending) - 1
		current := pending[last]
		pending = pending[:last]

		if seen[current] {
			continue
		}

		seen[current] = true
		for _, dep := range tasks[current].Needs {
			if dep == ancestor {
				return true
			}

			pending = append(pending, dep)
		}
	}

	return false
}

func overlaps(a, b string) bool {
	a, b = strings.TrimSuffix(a, "/"), strings.TrimSuffix(b, "/")

	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func validateParallel(groups [][]string, tasks map[string]Task) error {
	for _, group := range groups {
		if len(group) < 2 {
			return invalid("parallel group must contain at least two tasks")
		}

		if err := knownRefs(group, tasks, true); err != nil {
			return err
		}

		for i, a := range group {
			for _, b := range group[i+1:] {
				if dependsOn(tasks, a, b) || dependsOn(tasks, b, a) {
					return invalid("dependent tasks in parallel: " + a + ", " + b)
				}

				if tasksOverlap(tasks[a], tasks[b]) {
					return invalid("parallel write collision: " + a + ", " + b)
				}
			}
		}
	}

	return nil
}

func tasksOverlap(a, b Task) bool {
	for _, left := range a.Writes {
		for _, right := range b.Writes {
			if overlaps(left, right) {
				return true
			}
		}
	}

	return false
}

func validateProgress(p Progress, tasks map[string]Task, checks map[string]Check) error {
	if err := knownRefs(p.Completed, tasks, false); err != nil {
		return err
	}

	seen := map[string]bool{}

	for _, result := range p.Results {
		_, exists := checks[result.Check]
		if !exists || seen[result.Check] || !slices.Contains([]string{"passed", "failed", "notProvable"}, result.Status) {
			return invalid("unknown or conflicting progress result")
		}

		if result.Run != "" && !idPattern.MatchString(result.Run) {
			return invalid("invalid run identity in progress")
		}

		seen[result.Check] = true
	}

	return nil
}

func validateInherited(items []Obligation) error {
	seen := map[string]bool{}

	for _, item := range items {
		key := item.Spec + ":" + item.Part + ":" + item.Requirement
		if !idPattern.MatchString(item.Spec) || !idPattern.MatchString(item.Part) || !idPattern.MatchString(item.Requirement) || strings.TrimSpace(item.Source) == "" || seen[key] {
			return invalid("invalid or duplicated inherited obligation")
		}

		seen[key] = true
	}

	return nil
}
