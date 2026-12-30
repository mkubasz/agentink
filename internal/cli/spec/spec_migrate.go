package spec

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/cli/clikit"
	"github.com/mkubasz/agentink/internal/specflow/domain/workflowkit"
)

func (c *cli) specMigrate(args []string) error {
	fs := flag.NewFlagSet("agentink-cli spec migrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	dir := fs.String("dir", ".", "repository directory containing local .agents/skills/spec-flow/")
	dryRun := fs.Bool("dry-run", false, "preview extracted workflow without writing files")

	pos, err := clikit.ParseInterspersed(fs, args)
	if err != nil || len(pos) != 0 {
		return clikit.Usage("spec migrate takes no positional arguments (flags: --dir, --dry-run)")
	}

	target := strings.TrimSpace(*dir)
	if target == "" {
		target = "."
	}

	if !filepath.IsAbs(target) {
		target = filepath.Join(c.Cwd, target)
	}

	target = filepath.Clean(target)

	info, err := os.Stat(target)
	if err != nil {
		return fmt.Errorf("spec migrate: --dir %s: %w", *dir, err)
	}

	if !info.IsDir() {
		return fmt.Errorf("spec migrate: --dir %s is not a directory", *dir)
	}

	res, err := workflowkit.MigrateProjectSpecFlow(workflowkit.MigrateOptions{
		Root:   target,
		DryRun: *dryRun,
	})
	if err != nil {
		return err
	}

	return c.Print(res, func() string {
		return formatSpecMigrateResult(res)
	})
}

func formatSpecMigrateResult(res workflowkit.MigrateResult) string {
	var b strings.Builder

	verb := "migrated"
	if res.DryRun {
		verb = "dry-run:"
	}

	clikit.WriteLinef(&b, "%s workflow %q (%d stages) in %s\n", verb, res.Workflow.ID, len(res.Stages), res.Root)
	clikit.WriteLinef(&b, "  workflow: %s\n", res.WorkflowPath)
	clikit.WriteLinef(&b, "  content:  %s\n", res.ContentPath)

	if len(res.Preserved) > 0 {
		clikit.WriteLinef(&b, "  preserved: %s\n", strings.Join(res.Preserved, ", "))
	}

	if len(res.Untouched) > 0 {
		clikit.WriteLinef(&b, "  untouched: %s\n", strings.Join(res.Untouched, ", "))
	}

	return b.String()
}
