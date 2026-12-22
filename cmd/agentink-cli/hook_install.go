package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
)

func (c *cli) hookCmd(args []string) error {
	if len(args) == 0 || args[0] != "install" {
		return usageError{"hook takes <claude|agy|pi> (stdin adapter) or `hook install [--claude] [--agy] [--pi] [--project P|--dir D] [--dry-run]`"}
	}

	return c.hookInstall(args[1:])
}

func (c *cli) hookInstall(args []string) error {
	fsFlags := flag.NewFlagSet("agentink-cli hook install", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)

	onlyClaude := fsFlags.Bool("claude", false, "install/update global Claude Code hooks (~/.claude/settings.json)")
	onlyAgy := fsFlags.Bool("agy", false, "install/update Antigravity CLI workspace hooks (.agents/hooks.json)")
	onlyPi := fsFlags.Bool("pi", false, "install/update global Pi Coding Agent hook extension (~/.pi/agent/extensions/agentink-hook.js)")
	project := fsFlags.String("project", "", "target registered project slug for .agents/hooks.json")
	dir := fsFlags.String("dir", "", "target local directory for .agents/hooks.json")
	dryRun := fsFlags.Bool("dry-run", false, "preview changes without writing files")

	pos, err := parseInterspersed(fsFlags, args)
	if err != nil || len(pos) != 0 {
		return usageError{"hook install takes no positional arguments (flags: --claude, --agy, --pi, --project, --dir, --dry-run)"}
	}

	if *project != "" && *dir != "" {
		return usageError{"hook install: cannot combine --project and --dir"}
	}

	want := hookInstallTargets(*onlyClaude, *onlyAgy, *onlyPi, *project != "" || *dir != "")

	inkBin := c.resolveInkBinary()
	results := make([]agentsdomain.HookInstallResult, 0, 5)

	if want.claude {
		res, err := c.installGlobalHook(agentsdomain.InstallClaudeGlobalHooks, inkBin, *dryRun)
		if err != nil {
			return err
		}

		results = append(results, res)
	}

	if want.pi {
		res, err := c.installGlobalHook(agentsdomain.InstallPiGlobalHooks, inkBin, *dryRun)
		if err != nil {
			return err
		}

		results = append(results, res)
	}

	if want.agy {
		agyResults, err := c.installAgyHooks(*project, *dir, inkBin, *dryRun)
		if err != nil {
			return err
		}

		results = append(results, agyResults...)
	}

	return c.print(results, func() string { return formatHookResults(results) })
}

func formatHookResults(results []agentsdomain.HookInstallResult) string {
	if len(results) == 0 {
		return "no hook targets matched\n"
	}

	var b strings.Builder
	for _, r := range results {
		fmt.Fprintf(&b, "%-6s  %-13s  %s\n", r.Agent, r.Status, r.Path)
	}

	return b.String()
}

// hookTargetSet says which agents `agentink-cli hook install` writes hooks for.
type hookTargetSet struct {
	claude, pi, agy bool
}

// hookInstallTargets picks the agents to install for: those named by a flag,
// else everything; a --project or --dir narrows the default to agy, whose
// hooks live in a project directory.
func hookInstallTargets(onlyClaude, onlyAgy, onlyPi, scoped bool) hookTargetSet {
	anyExplicit := onlyClaude || onlyAgy || onlyPi
	global := !anyExplicit && !scoped

	return hookTargetSet{
		claude: onlyClaude || global,
		pi:     onlyPi || global,
		agy:    onlyAgy || !anyExplicit || scoped,
	}
}

// installGlobalHook runs a per-user installer against the home directory.
func (c *cli) installGlobalHook(
	install func(homeDir, inkBin string, dryRun bool) (agentsdomain.HookInstallResult, error),
	inkBin string,
	dryRun bool,
) (agentsdomain.HookInstallResult, error) {
	home, err := c.homeDir()
	if err != nil {
		return agentsdomain.HookInstallResult{}, err
	}

	return install(home, inkBin, dryRun)
}

func (c *cli) installAgyHooks(project, dir, inkBin string, dryRun bool) ([]agentsdomain.HookInstallResult, error) {
	dirs, err := c.resolveAgyHookDirs(project, dir)
	if err != nil {
		return nil, err
	}

	results := make([]agentsdomain.HookInstallResult, 0, len(dirs))

	for _, d := range dirs {
		res, err := agentsdomain.InstallAgyProjectHooks(d, inkBin, dryRun)
		if err != nil {
			return nil, err
		}

		results = append(results, res)
	}

	return results, nil
}

func (c *cli) resolveInkBinary() string {
	if p := strings.TrimSpace(c.getenv("AGENTINK_BIN")); p != "" {
		return p
	}

	if exe, err := os.Executable(); err == nil && exe != "" {
		if abs, err := filepath.Abs(exe); err == nil {
			return abs
		}

		return exe
	}

	return ""
}

func (c *cli) homeDir() (string, error) {
	if home := strings.TrimSpace(c.getenv("HOME")); home != "" {
		return filepath.Clean(home), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("hook install: resolve home directory: %w", err)
	}

	return filepath.Clean(home), nil
}

func (c *cli) resolveAgyHookDirs(project, dir string) ([]string, error) {
	if project != "" {
		ctx, cancel := c.ctx()
		defer cancel()

		proj, err := c.projectFor(ctx, project)
		if err != nil {
			return nil, err
		}

		return []string{proj.Path}, nil
	}

	if dir != "" {
		abs, err := c.existingDir(dir)
		if err != nil {
			return nil, err
		}

		return []string{abs}, nil
	}

	return c.discoverAgyHookDirs(), nil
}

// existingDir resolves --dir against the working directory and requires it to
// be a directory.
func (c *cli) existingDir(dir string) (string, error) {
	abs := dir
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(c.cwd, abs)
	}

	abs = filepath.Clean(abs)

	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("hook install: --dir %s is not a directory", dir)
	}

	return abs, nil
}

// discoverAgyHookDirs is the best-effort default: every registered project from
// agentink-service, plus the working directory when it is inside a repository.
func (c *cli) discoverAgyHookDirs() []string {
	found := &dirSet{seen: map[string]struct{}{}, dirs: make([]string, 0, 4)}

	ctx, cancel := c.ctx()
	defer cancel()

	if projects, err := c.client.Projects(ctx); err == nil {
		for _, p := range projects {
			found.add(p.Path)
		}
	}

	if c.cwd != "" {
		if _, err := os.Stat(filepath.Join(c.cwd, ".git")); err == nil {
			found.add(c.cwd)
		}
	}

	return found.dirs
}

// dirSet collects existing directories once each, in the order added.
type dirSet struct {
	seen map[string]struct{}
	dirs []string
}

func (s *dirSet) add(p string) {
	p = strings.TrimSpace(p)
	if p == "" {
		return
	}

	clean := filepath.Clean(p)
	if _, dup := s.seen[clean]; dup {
		return
	}

	if info, err := os.Stat(clean); err == nil && info.IsDir() {
		s.seen[clean] = struct{}{}
		s.dirs = append(s.dirs, clean)
	}
}
