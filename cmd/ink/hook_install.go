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
	fsFlags := flag.NewFlagSet("ink hook install", flag.ContinueOnError)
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

	anyExplicit := *onlyClaude || *onlyAgy || *onlyPi
	wantClaude := *onlyClaude || (!anyExplicit && *project == "" && *dir == "")
	wantPi := *onlyPi || (!anyExplicit && *project == "" && *dir == "")
	wantAgy := *onlyAgy || !anyExplicit || *project != "" || *dir != ""

	inkBin := c.resolveInkBinary()
	results := make([]agentsdomain.HookInstallResult, 0, 5)

	if wantClaude {
		home, err := c.homeDir()
		if err != nil {
			return err
		}

		res, err := agentsdomain.InstallClaudeGlobalHooks(home, inkBin, *dryRun)
		if err != nil {
			return err
		}

		results = append(results, res)
	}

	if wantPi {
		home, err := c.homeDir()
		if err != nil {
			return err
		}

		res, err := agentsdomain.InstallPiGlobalHooks(home, inkBin, *dryRun)
		if err != nil {
			return err
		}

		results = append(results, res)
	}

	if wantAgy {
		dirs, err := c.resolveAgyHookDirs(*project, *dir)
		if err != nil {
			return err
		}

		for _, d := range dirs {
			res, err := agentsdomain.InstallAgyProjectHooks(d, inkBin, *dryRun)
			if err != nil {
				return err
			}

			results = append(results, res)
		}
	}

	return c.print(results, func() string {
		if len(results) == 0 {
			return "no hook targets matched\n"
		}

		var b strings.Builder
		for _, r := range results {
			fmt.Fprintf(&b, "%-6s  %-13s  %s\n", r.Agent, r.Status, r.Path)
		}

		return b.String()
	})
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
		abs := dir
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(c.cwd, abs)
		}

		abs = filepath.Clean(abs)

		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("hook install: --dir %s is not a directory", dir)
		}

		return []string{abs}, nil
	}

	// Best-effort: install into all registered projects from inkd, plus cwd if inside a repo.
	seen := map[string]struct{}{}
	dirs := make([]string, 0, 4)
	addDir := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}

		clean := filepath.Clean(p)
		if _, dup := seen[clean]; dup {
			return
		}

		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seen[clean] = struct{}{}
			dirs = append(dirs, clean)
		}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	if projects, err := c.client.Projects(ctx); err == nil {
		for _, p := range projects {
			addDir(p.Path)
		}
	}

	if c.cwd != "" {
		if _, err := os.Stat(filepath.Join(c.cwd, ".git")); err == nil {
			addDir(c.cwd)
		}
	}

	return dirs, nil
}
