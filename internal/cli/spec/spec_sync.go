package spec

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/platform/migrate"
	"github.com/mkubasz/agentink/internal/platform/tenancy"

	"github.com/mkubasz/agentink"
	"github.com/mkubasz/agentink/internal/agents/domain/observed"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
	"github.com/mkubasz/agentink/internal/specflow/syncskills"
)

const maxDryRunChangesPerTarget = 20

func (c *cli) specSync(args []string) error {
	fsFlags := flag.NewFlagSet("agentink-cli spec sync", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)

	var agentsFlag clikit.StringSliceFlag

	fsFlags.Var(&agentsFlag, "agent", "target agent (claude|agents|agy|codex; repeatable or comma-separated)")
	all := fsFlags.Bool("all", false, "install/update all supported agents for the target scope")
	project := fsFlags.String("project", "", "sync into a registered project repository (via agentinkd)")
	dir := fsFlags.String("dir", "", "sync into a local repository directory")
	from := fsFlags.String("from", "", "override source directory (repo root or skills dir) instead of embedded skills")
	preset := fsFlags.String("preset", "", "render skills from a workflow preset (e.g. spec-flow, spec-flow-lean, quick-fix, research-first)")
	stock := fsFlags.Bool("stock", false, "force built-in stock embedded skills, ignoring project .agentink/workflow.json")
	dryRun := fsFlags.Bool("dry-run", false, "preview changes without writing to disk")

	pos, err := clikit.ParseInterspersed(fsFlags, args)
	if err != nil || len(pos) != 0 {
		return clikit.Usage("spec sync takes no positional arguments (flags: --agent, --all, --project, --dir, --from, --preset, --stock, --dry-run)")
	}

	if *project != "" && *dir != "" {
		return clikit.Usage("spec sync: cannot combine --project and --dir")
	}

	if *all && len(agentsFlag) > 0 {
		return clikit.Usage("spec sync: cannot combine --all and --agent")
	}

	parsedAgents, err := syncskills.ParseAgents([]string(agentsFlag))
	if err != nil {
		if errors.Is(err, syncskills.ErrUnknownAgent) {
			return clikit.Usage(err.Error())
		}

		return err
	}

	scope, root, err := c.resolveSyncTarget(*project, *dir)
	if err != nil {
		return err
	}

	srcFS, srcLabel, err := c.resolveSyncSource(*from, scope, root, *preset, *stock)
	if err != nil {
		return err
	}

	res, err := syncskills.Sync(syncskills.Request{
		Source:      srcFS,
		SourceLabel: srcLabel,
		Scope:       scope,
		Root:        root,
		Agents:      parsedAgents,
		All:         *all,
		DryRun:      *dryRun,
	})
	if err != nil {
		return err
	}

	c.syncAgentHooks(scope, root, res.Targets, *dryRun)

	return c.Print(res, func() string {
		return formatSpecSyncResult(res)
	})
}

func (c *cli) syncAgentHooks(scope, root string, targets []syncskills.TargetResult, dryRun bool) {
	inkBin := c.InkBinary()

	for _, t := range targets {
		switch {
		case scope == syncskills.ScopeGlobal && t.Agent == "claude":
			_, _ = observed.InstallClaudeGlobalHooks(root, inkBin, dryRun)
		case scope == syncskills.ScopeGlobal && t.Agent == "pi":
			_, _ = observed.InstallPiGlobalHooks(root, inkBin, dryRun)
		case scope == syncskills.ScopeProject && (t.Agent == "agents" || t.Agent == "agy"):
			_, _ = observed.InstallAgyProjectHooks(root, inkBin, dryRun)
		}
	}
}

func (c *cli) resolveSyncTarget(project, dir string) (string, string, error) {
	if project != "" {
		ctx, cancel := c.Ctx()
		defer cancel()

		proj, err := c.ProjectFor(ctx, project)
		if err != nil {
			return "", "", err
		}

		return syncskills.ScopeProject, proj.Path, nil
	}

	if dir != "" {
		abs := dir
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(c.Cwd, abs)
		}

		abs = filepath.Clean(abs)

		info, err := os.Stat(abs)
		if err != nil {
			return "", "", fmt.Errorf("spec sync: --dir %s: %w", dir, err)
		}

		if !info.IsDir() {
			return "", "", fmt.Errorf("spec sync: --dir %s is not a directory", dir)
		}

		return syncskills.ScopeProject, abs, nil
	}

	home := strings.TrimSpace(c.Getenv("HOME"))
	if home == "" {
		var err error

		home, err = os.UserHomeDir()
		if err != nil {
			return "", "", fmt.Errorf("spec sync: resolve home directory: %w", err)
		}
	}

	return syncskills.ScopeGlobal, filepath.Clean(home), nil
}

func (c *cli) resolveSyncSource(from, scope, root, presetID string, stock bool) (fs.FS, string, error) {
	if strings.TrimSpace(from) != "" {
		abs := from
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(c.Cwd, abs)
		}

		return syncskills.ResolveSourceDir(filepath.Clean(abs))
	}

	base, err := agentink.EmbeddedSkillsFS()
	if err != nil {
		return nil, "", err
	}

	if stock {
		return base, "embedded-stock", nil
	}

	if pid := strings.TrimSpace(presetID); pid != "" {
		return c.resolvePresetSyncSource(base, pid)
	}

	// Non-destructive project sync: when a repository has its own .agentink/workflow.json
	// or .agentink/spec-flow.yaml, render skills from the project's custom workflow instead
	// of clobbering it with stock spec-flow.
	if scope == syncskills.ScopeProject && strings.TrimSpace(root) != "" {
		return resolveProjectSyncSource(base, root)
	}

	return base, "embedded", nil
}

func (c *cli) resolvePresetSyncSource(base fs.FS, presetID string) (fs.FS, string, error) {
	lib := workflowkit.NewWorkflowLibrary(c.workflowLibraryDir())

	preset, err := lib.Get(presetID)
	if err != nil {
		return nil, "", err
	}

	overlay, err := syncskills.BuildCustomSkillFS(base, preset.Definition, preset.Content, preset.ContentYAML)
	if err != nil {
		return nil, "", err
	}

	return overlay, "preset:" + preset.ID, nil
}

func resolveProjectSyncSource(base fs.FS, root string) (fs.FS, string, error) {
	wf, source, content, contentYAML, hasCustom, loadErr := workflowkit.LoadProjectWorkflowBundle(root)
	if loadErr != nil {
		// Fall back cleanly to embedded skills if project config is absent/unreadable.
		return base, "embedded", nil //nolint:nilerr // deliberate fallback to embedded skills
	}

	if source != "file" && !hasCustom {
		return base, "embedded", nil
	}

	overlay, err := syncskills.BuildCustomSkillFS(base, wf, content, contentYAML)
	if err != nil {
		return nil, "", err
	}

	return overlay, "project:" + wf.ID, nil
}

// workflowLibraryDir is the workflow library `spec sync --preset` reads: <data>/workflows on the
// old layout, and the default profile's library once the data directory is migrated (Q12 = B).
// Until the layout resolver of INK-69 H1 is wired in, the migrated layout is recognised by
// instance/layout.json, and only the default profile is read.
func (c *cli) workflowLibraryDir() string {
	data := c.dataDir()
	if data == "" {
		return ""
	}

	if v, err := migrate.LayoutVersion(data); err == nil && v >= migrate.CurrentLayoutVersion {
		if dir, err := tenancy.DefaultScope().Dir(data); err == nil {
			return filepath.Join(dir, "workflows")
		}
	}

	return filepath.Join(data, "workflows")
}

func (c *cli) dataDir() string {
	if dataDir := strings.TrimSpace(c.Getenv("AGENTINK_DATA_DIR")); dataDir != "" {
		return dataDir
	}

	home := strings.TrimSpace(c.Getenv("HOME"))
	if home == "" {
		home, _ = os.UserHomeDir()
	}

	if home == "" {
		return ""
	}

	return filepath.Join(home, ".local", "share", "agentink")
}

func formatSpecSyncResult(res syncskills.Result) string {
	var b strings.Builder

	if len(res.Targets) == 0 {
		clikit.WriteLinef(&b, "no existing agent directories detected under %s (checked: %s)\n",
			res.Root, strings.Join(syncskills.ValidAgents(), ", "))
		clikit.WriteLinef(&b, "use --all or --agent <%s> to install\n", strings.Join(syncskills.ValidAgents(), "|"))

		return b.String()
	}

	verb := "synced"
	if res.DryRun {
		verb = "dry-run:"
	}

	clikit.WriteLinef(&b, "%s %d target(s) from %s (scope: %s)\n", verb, len(res.Targets), res.Source, res.Scope)

	for _, t := range res.Targets {
		dispPaths := make([]string, 0, len(t.Paths))
		for _, p := range t.Paths {
			dispPaths = append(dispPaths, shortenSyncPath(res.Scope, res.Root, p))
		}

		clikit.WriteLinef(&b, "  %-7s %-10s (+%d ~%d -%d =%d)  %s\n",
			t.Agent, strings.ReplaceAll(t.Status, "_", "-"),
			t.Added, t.Updated, t.Removed, t.Unchanged,
			strings.Join(dispPaths, ", "))

		if res.DryRun && len(t.Changes) > 0 {
			writeChangePreview(&b, res.Scope, res.Root, t.Changes)
		}
	}

	return b.String()
}

func writeChangePreview(b *strings.Builder, scope, root string, changes []syncskills.Change) {
	limit := min(len(changes), maxDryRunChangesPerTarget)

	for _, ch := range changes[:limit] {
		sym := "~"

		switch ch.Action {
		case syncskills.ActionAdd:
			sym = "+"
		case syncskills.ActionRemove:
			sym = "-"
		}

		clikit.WriteLinef(b, "    %s %s\n", sym, shortenSyncPath(scope, root, ch.Path))
	}

	if len(changes) > limit {
		clikit.WriteLinef(b, "    ... (+%d more)\n", len(changes)-limit)
	}
}

func shortenSyncPath(scope, root, p string) string {
	if scope != syncskills.ScopeGlobal || root == "" {
		return p
	}

	prefix := root + string(filepath.Separator)
	if rest, ok := strings.CutPrefix(p, prefix); ok {
		return "~/" + filepath.ToSlash(rest)
	}

	return p
}
