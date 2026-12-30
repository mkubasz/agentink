package syncskills

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

type sourceFile struct {
	data []byte
	perm fs.FileMode
}

type skillBundle struct {
	// skills maps skill name (e.g. "spec-flow", "ink", "spec-new") -> rel path -> file content.
	skills map[string]map[string]sourceFile
	// claudeCommands maps command filename (e.g. "spec.md") -> file content.
	claudeCommands map[string]sourceFile
}

type agentTarget struct {
	agent       string
	detectDir   string
	skillsDir   string
	commandsDir string
	claudeStyle bool
}

// Sync synchronizes managed skills from req.Source into the resolved agent targets.
func Sync(req Request) (Result, error) {
	if req.Source == nil {
		return Result{}, fmt.Errorf("%w: nil source filesystem", ErrInvalidSource)
	}

	scope := req.Scope
	if scope == "" {
		scope = ScopeGlobal
	}

	if scope != ScopeGlobal && scope != ScopeProject {
		return Result{}, fmt.Errorf("syncskills: unsupported scope %q", scope)
	}

	if strings.TrimSpace(req.Root) == "" {
		return Result{}, errors.New("syncskills: target root directory is empty")
	}

	root := filepath.Clean(req.Root)

	if scope == ScopeProject {
		if _, statErr := os.Stat(filepath.Join(root, "skills_embed.go")); statErr == nil {
			return Result{}, fmt.Errorf("%w (%s)", ErrSelfSyncProtected, root)
		}
	}

	bundle, err := loadBundle(req.Source)
	if err != nil {
		return Result{}, err
	}

	targets, err := selectTargets(scope, root, req.Agents, req.All)
	if err != nil {
		return Result{}, err
	}

	res := Result{
		Source:  req.SourceLabel,
		Scope:   scope,
		Root:    root,
		DryRun:  req.DryRun,
		Targets: make([]TargetResult, 0, len(targets)),
	}

	for _, tgt := range targets {
		tr, syncErr := syncTarget(tgt, bundle, req.DryRun)
		if syncErr != nil {
			return Result{}, syncErr
		}

		res.Targets = append(res.Targets, tr)
	}

	return res, nil
}

func loadBundle(src fs.FS) (skillBundle, error) {
	entries, err := fs.ReadDir(src, ".")
	if err != nil {
		return skillBundle{}, fmt.Errorf("%w: read root: %w", ErrInvalidSource, err)
	}

	bundle := skillBundle{
		skills:         make(map[string]map[string]sourceFile),
		claudeCommands: make(map[string]sourceFile),
	}

	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || !IsManagedSkill(name) {
			continue
		}

		files, walkErr := readSkillTree(src, name)
		if walkErr != nil {
			return skillBundle{}, walkErr
		}

		if len(files) > 0 {
			bundle.skills[name] = files
		}
	}

	sf, ok := bundle.skills[skillSpecFlow]
	if !ok {
		return skillBundle{}, fmt.Errorf("%w: missing %s directory", ErrInvalidSource, skillSpecFlow)
	}

	if _, hasSkillMD := sf["SKILL.md"]; !hasSkillMD {
		return skillBundle{}, fmt.Errorf("%w: missing %s/SKILL.md", ErrInvalidSource, skillSpecFlow)
	}

	bundle.claudeCommands = extractClaudeCommands(sf)

	return bundle, nil
}

func extractClaudeCommands(specFlowFiles map[string]sourceFile) map[string]sourceFile {
	cmds := make(map[string]sourceFile)

	for rel, file := range specFlowFiles {
		if path.Dir(rel) != "commands" || !strings.HasSuffix(rel, ".md") {
			continue
		}

		cmdName := path.Base(rel)
		if !strings.HasPrefix(cmdName, ".") {
			cmds[cmdName] = file
		}
	}

	return cmds
}

func readSkillTree(src fs.FS, skillName string) (map[string]sourceFile, error) {
	files := make(map[string]sourceFile)

	err := fs.WalkDir(src, skillName, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		base := path.Base(p)
		if p != skillName && strings.HasPrefix(base, ".") {
			if d.IsDir() {
				return fs.SkipDir
			}

			return nil
		}

		if d.IsDir() {
			return nil
		}

		rel := strings.TrimPrefix(p, skillName+"/")
		if !fs.ValidPath(rel) {
			return fmt.Errorf("%w: invalid path %q", ErrInvalidSource, p)
		}

		data, err := fs.ReadFile(src, p)
		if err != nil {
			return fmt.Errorf("%w: read %s: %w", ErrInvalidSource, p, err)
		}

		perm := fs.FileMode(0o644)
		if info, statErr := d.Info(); statErr == nil && info.Mode()&0o111 != 0 {
			perm = 0o755
		}

		files[rel] = sourceFile{data: data, perm: perm}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%w: walk %s: %w", ErrInvalidSource, skillName, err)
	}

	return files, nil
}

func selectTargets(scope, root string, explicit []string, all bool) ([]agentTarget, error) {
	if len(explicit) > 0 {
		parsed, err := ParseAgents(explicit)
		if err != nil {
			return nil, err
		}

		return dedupeTargets(buildTargets(scope, root, parsed)), nil
	}

	if all {
		agents := canonicalOrder
		if scope == ScopeProject {
			agents = []string{AgentAgents, AgentClaude}
		}

		return buildTargets(scope, root, agents), nil
	}

	// Auto-detect only already-existing agent directories.
	candidates := canonicalOrder
	if scope == ScopeProject {
		candidates = []string{AgentAgents, AgentClaude, AgentCodex}
	}

	var detected []agentTarget

	for _, t := range buildTargets(scope, root, candidates) {
		if isExistingDir(t.detectDir) {
			detected = append(detected, t)
		}
	}

	return detected, nil
}

func buildTargets(scope, root string, agents []string) []agentTarget {
	out := make([]agentTarget, 0, len(agents))

	for _, a := range agents {
		out = append(out, targetForAgent(scope, root, a))
	}

	return out
}

func targetForAgent(scope, root, agent string) agentTarget {
	switch agent {
	case AgentClaude:
		base := filepath.Join(root, ".claude")

		return agentTarget{
			agent:       AgentClaude,
			detectDir:   base,
			skillsDir:   filepath.Join(base, "skills"),
			commandsDir: filepath.Join(base, "commands"),
			claudeStyle: true,
		}
	case AgentAgy:
		if scope == ScopeProject {
			base := filepath.Join(root, ".agents")

			return agentTarget{
				agent:     AgentAgy,
				detectDir: base,
				skillsDir: filepath.Join(base, "skills"),
			}
		}

		base := filepath.Join(root, ".gemini", "antigravity-cli")

		return agentTarget{
			agent:     AgentAgy,
			detectDir: base,
			skillsDir: filepath.Join(base, "skills"),
		}
	case AgentPi:
		if scope == ScopeProject {
			base := filepath.Join(root, ".agents")

			return agentTarget{
				agent:     AgentPi,
				detectDir: base,
				skillsDir: filepath.Join(base, "skills"),
			}
		}

		base := filepath.Join(root, ".pi", "agent")

		return agentTarget{
			agent:     AgentPi,
			detectDir: base,
			skillsDir: filepath.Join(base, "skills"),
		}
	case AgentCodex:
		base := filepath.Join(root, ".codex")

		return agentTarget{
			agent:     AgentCodex,
			detectDir: base,
			skillsDir: filepath.Join(base, "skills"),
		}
	default:
		base := filepath.Join(root, ".agents")

		return agentTarget{
			agent:     AgentAgents,
			detectDir: base,
			skillsDir: filepath.Join(base, "skills"),
		}
	}
}

func dedupeTargets(targets []agentTarget) []agentTarget {
	seen := make(map[string]bool, len(targets))
	out := make([]agentTarget, 0, len(targets))

	for _, t := range targets {
		key := t.skillsDir + "\x00" + t.commandsDir
		if seen[key] {
			continue
		}

		seen[key] = true

		out = append(out, t)
	}

	return out
}

func syncTarget(tgt agentTarget, bundle skillBundle, dryRun bool) (TargetResult, error) {
	skillNames := targetSkillNames(tgt, bundle)
	paths := []string{tgt.skillsDir}

	if tgt.commandsDir != "" {
		paths = append(paths, tgt.commandsDir)
	}

	tr := TargetResult{
		Agent:  tgt.agent,
		Paths:  paths,
		Skills: skillNames,
	}

	for _, name := range skillNames {
		destSkillDir := filepath.Join(tgt.skillsDir, name)
		if err := syncSkillDir(destSkillDir, bundle.skills[name], dryRun, &tr); err != nil {
			return TargetResult{}, fmt.Errorf("syncskills: %s/%s: %w", tgt.agent, name, err)
		}
	}

	if !tgt.claudeStyle {
		if err := removeStaleManagedSkills(tgt.skillsDir, bundle.skills, dryRun, &tr); err != nil {
			return TargetResult{}, fmt.Errorf("syncskills: %s/cleanup-skills: %w", tgt.agent, err)
		}
	}

	if tgt.commandsDir != "" && len(bundle.claudeCommands) > 0 {
		if err := syncCommandFiles(tgt.commandsDir, bundle.claudeCommands, dryRun, &tr); err != nil {
			return TargetResult{}, fmt.Errorf("syncskills: %s/commands: %w", tgt.agent, err)
		}

		if err := removeStaleManagedCommands(tgt.commandsDir, bundle.claudeCommands, dryRun, &tr); err != nil {
			return TargetResult{}, fmt.Errorf("syncskills: %s/cleanup-commands: %w", tgt.agent, err)
		}
	}

	tr.Status = computeTargetStatus(tr, dryRun)

	return tr, nil
}

func targetSkillNames(tgt agentTarget, bundle skillBundle) []string {
	var names []string

	if tgt.claudeStyle {
		for _, n := range []string{skillInk, skillSpecFlow} {
			if _, ok := bundle.skills[n]; ok {
				names = append(names, n)
			}
		}

		return names
	}

	for name := range bundle.skills {
		names = append(names, name)
	}

	sort.Strings(names)

	return names
}

func computeTargetStatus(tr TargetResult, dryRun bool) string {
	changed := tr.Added + tr.Updated + tr.Removed
	if changed == 0 {
		return StatusUpToDate
	}

	if dryRun {
		return StatusWouldSync
	}

	return StatusSynced
}

func syncSkillDir(destDir string, expected map[string]sourceFile, dryRun bool, tr *TargetResult) error {
	info, lerr := os.Lstat(destDir)
	if lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
		return fmt.Errorf("lstat %s: %w", destDir, lerr)
	}

	if lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		return syncSymlinkedSkillDir(destDir, expected, dryRun, tr)
	}

	existedAsDir := lerr == nil && info.IsDir()

	if lerr == nil && !info.IsDir() && !dryRun {
		if err := os.Remove(destDir); err != nil {
			return fmt.Errorf("remove non-dir %s: %w", destDir, err)
		}
	}

	return syncRegularSkillDir(destDir, expected, existedAsDir, dryRun, tr)
}

func syncRegularSkillDir(destDir string, expected map[string]sourceFile, existedAsDir, dryRun bool, tr *TargetResult) error {
	for _, rel := range sortedKeys(expected) {
		destFile := filepath.Join(destDir, filepath.FromSlash(rel))
		if err := syncSingleFile(destFile, expected[rel], dryRun, tr); err != nil {
			return err
		}
	}

	if existedAsDir {
		return removeStaleFiles(destDir, expected, dryRun, tr)
	}

	return nil
}

func syncSymlinkedSkillDir(destDir string, expected map[string]sourceFile, dryRun bool, tr *TargetResult) error {
	if symlinkDirMatches(destDir, expected) {
		tr.Unchanged += len(expected)

		return nil
	}

	// Never write through a symlink: replace the symlink itself with a fresh copy.
	if !dryRun {
		if err := os.Remove(destDir); err != nil {
			return fmt.Errorf("remove stale symlink %s: %w", destDir, err)
		}
	}

	for _, rel := range sortedKeys(expected) {
		destFile := filepath.Join(destDir, filepath.FromSlash(rel))
		recordChange(tr, ActionUpdate, destFile)

		if !dryRun {
			if err := writeFileAtomic(destFile, expected[rel].data, expected[rel].perm); err != nil {
				return err
			}
		}
	}

	return nil
}

// symlinkDirMatches checks whether a symlinked skill directory already points to
// an identical set of files and bytes (preserving intra-repo .claude -> .agents symlinks).
func symlinkDirMatches(linkDir string, expected map[string]sourceFile) bool {
	resolved, err := filepath.EvalSymlinks(linkDir)
	if err != nil {
		return false
	}

	st, err := os.Stat(resolved)
	if err != nil || !st.IsDir() {
		return false
	}

	actualCount := 0

	walkErr := filepath.WalkDir(resolved, func(p string, d fs.DirEntry, err error) error {
		matched, walkStepErr := verifySymlinkEntry(resolved, p, d, err, expected)
		if walkStepErr != nil {
			return walkStepErr
		}

		if matched {
			actualCount++
		}

		return nil
	})

	return walkErr == nil && actualCount == len(expected)
}

func verifySymlinkEntry(resolved, p string, d fs.DirEntry, err error, expected map[string]sourceFile) (bool, error) {
	if err != nil {
		return false, err
	}

	if p != resolved && strings.HasPrefix(d.Name(), ".") {
		if d.IsDir() {
			return false, filepath.SkipDir
		}

		return false, nil
	}

	if d.IsDir() {
		return false, nil
	}

	rel, relErr := filepath.Rel(resolved, p)
	if relErr != nil {
		return false, relErr
	}

	want, ok := expected[filepath.ToSlash(rel)]
	if !ok {
		return false, errMismatch
	}

	got, readErr := os.ReadFile(p) //nolint:gosec // reading resolved symlink target inside validated skill dir
	if readErr != nil || !bytes.Equal(got, want.data) {
		return false, errMismatch
	}

	return true, nil
}

var errMismatch = errors.New("mismatch")

func syncCommandFiles(commandsDir string, commands map[string]sourceFile, dryRun bool, tr *TargetResult) error {
	for _, name := range sortedKeys(commands) {
		destFile := filepath.Join(commandsDir, name)
		want := commands[name]

		if err := syncCommandFile(destFile, want, dryRun, tr); err != nil {
			return err
		}
	}

	return nil
}

func syncCommandFile(destFile string, want sourceFile, dryRun bool, tr *TargetResult) error {
	info, err := os.Lstat(destFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("lstat %s: %w", destFile, err)
	}

	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		got, readErr := os.ReadFile(destFile) //nolint:gosec // checking existing command symlink target
		if readErr == nil && bytes.Equal(got, want.data) {
			tr.Unchanged++

			return nil
		}

		recordChange(tr, ActionUpdate, destFile)

		if dryRun {
			return nil
		}

		if rmErr := os.Remove(destFile); rmErr != nil {
			return fmt.Errorf("remove stale symlink %s: %w", destFile, rmErr)
		}

		return writeFileAtomic(destFile, want.data, want.perm)
	}

	return syncSingleFile(destFile, want, dryRun, tr)
}

func removeStaleManagedSkills(skillsDir string, expected map[string]map[string]sourceFile, dryRun bool, tr *TargetResult) error {
	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		return fmt.Errorf("readdir %s: %w", skillsDir, err)
	}

	for _, e := range entries {
		name := e.Name()
		if !IsManagedSkill(name) {
			continue
		}

		if _, ok := expected[name]; ok {
			continue
		}

		stalePath := filepath.Join(skillsDir, name)
		recordChange(tr, ActionRemove, stalePath)

		if !dryRun {
			if rmErr := os.RemoveAll(stalePath); rmErr != nil {
				return fmt.Errorf("remove stale skill %s: %w", stalePath, rmErr)
			}
		}
	}

	return nil
}

func removeStaleManagedCommands(commandsDir string, expected map[string]sourceFile, dryRun bool, tr *TargetResult) error {
	entries, err := os.ReadDir(commandsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		return fmt.Errorf("readdir %s: %w", commandsDir, err)
	}

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !isManagedSpecCommand(name) {
			continue
		}

		if _, ok := expected[name]; ok {
			continue
		}

		stalePath := filepath.Join(commandsDir, name)
		recordChange(tr, ActionRemove, stalePath)

		if !dryRun {
			if rmErr := os.Remove(stalePath); rmErr != nil {
				return fmt.Errorf("remove stale command %s: %w", stalePath, rmErr)
			}
		}
	}

	return nil
}

func isManagedSpecCommand(name string) bool {
	return name == "spec.md" || (strings.HasPrefix(name, "spec-") && strings.HasSuffix(name, ".md"))
}

func syncSingleFile(destFile string, want sourceFile, dryRun bool, tr *TargetResult) error {
	info, err := os.Lstat(destFile)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("lstat %s: %w", destFile, err)
		}

		recordChange(tr, ActionAdd, destFile)

		if dryRun {
			return nil
		}

		return writeFileAtomic(destFile, want.data, want.perm)
	}

	if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
		recordChange(tr, ActionUpdate, destFile)

		if dryRun {
			return nil
		}

		if rmErr := os.RemoveAll(destFile); rmErr != nil {
			return fmt.Errorf("replace %s: %w", destFile, rmErr)
		}

		return writeFileAtomic(destFile, want.data, want.perm)
	}

	existing, readErr := os.ReadFile(destFile) //nolint:gosec // reading target skill file for byte comparison
	if readErr != nil {
		return fmt.Errorf("read %s: %w", destFile, readErr)
	}

	if bytes.Equal(existing, want.data) {
		tr.Unchanged++

		return nil
	}

	recordChange(tr, ActionUpdate, destFile)

	if dryRun {
		return nil
	}

	return writeFileAtomic(destFile, want.data, want.perm)
}

func removeStaleFiles(destDir string, expected map[string]sourceFile, dryRun bool, tr *TargetResult) error {
	var (
		staleFiles []string
		dirs       []string
	)

	err := filepath.WalkDir(destDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		if p == destDir {
			return nil
		}

		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}

			return nil
		}

		if d.IsDir() {
			dirs = append(dirs, p)

			return nil
		}

		rel, relErr := filepath.Rel(destDir, p)
		if relErr != nil {
			return relErr
		}

		if _, ok := expected[filepath.ToSlash(rel)]; !ok {
			staleFiles = append(staleFiles, p)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("walk %s: %w", destDir, err)
	}

	sort.Strings(staleFiles)

	for _, p := range staleFiles {
		recordChange(tr, ActionRemove, p)

		if !dryRun {
			if rmErr := os.Remove(p); rmErr != nil {
				return fmt.Errorf("remove stale %s: %w", p, rmErr)
			}
		}
	}

	if !dryRun {
		pruneEmptyDirs(dirs)
	}

	return nil
}

func pruneEmptyDirs(dirs []string) {
	// Reverse depth order so children are removed before parents.
	slices.SortFunc(dirs, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}

		return strings.Compare(b, a)
	})

	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err == nil && len(entries) == 0 {
			_ = os.Remove(d)
		}
	}
}

func writeFileAtomic(destPath string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // standard directory permissions for user/repo skill dirs
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".ink-sync-*")
	if err != nil {
		return fmt.Errorf("create temp in %s: %w", dir, err)
	}

	tmpName := tmp.Name()
	cleanup := true

	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()

		return fmt.Errorf("write %s: %w", destPath, err)
	}

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()

		return fmt.Errorf("chmod %s: %w", destPath, err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", destPath, err)
	}

	if err := os.Rename(tmpName, destPath); err != nil {
		return fmt.Errorf("rename %s: %w", destPath, err)
	}

	cleanup = false

	return nil
}

func recordChange(tr *TargetResult, action, p string) {
	switch action {
	case ActionAdd:
		tr.Added++
	case ActionUpdate:
		tr.Updated++
	case ActionRemove:
		tr.Removed++
	}

	tr.Changes = append(tr.Changes, Change{Action: action, Path: p})
}

func isExistingDir(p string) bool {
	info, err := os.Stat(p)

	return err == nil && info.IsDir()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}
