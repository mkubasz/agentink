package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func (c *cli) village(args []string) error {
	if len(args) == 0 {
		return usageError{"village needs a subcommand: show, set, generate, add-building, move-building, remove-building, road or reset"}
	}

	switch args[0] {
	case subcmdShow:
		return c.villageShow(args[1:])
	case "set":
		return c.villageSet(args[1:])
	case "generate":
		return c.villageGenerate(args[1:])
	case "add-building":
		return c.villageAddBuilding(args[1:])
	case "move-building":
		return c.villageMoveBuilding(args[1:])
	case "remove-building":
		return c.villageRemoveBuilding(args[1:])
	case "road":
		return c.villageRoad(args[1:])
	case "reset":
		return c.villageReset(args[1:])
	default:
		return usageError{fmt.Sprintf("unknown village subcommand %q", args[0])}
	}
}

func (c *cli) resolveVillageProject(ctx context.Context, explicit string) (string, error) {
	if s := strings.TrimSpace(explicit); s != "" {
		return s, nil
	}

	if slug := c.projectFromCwd(ctx); slug != "" {
		return slug, nil
	}

	return "", usageError{"village needs --project <slug> (or run inside a registered project directory)"}
}

func (c *cli) villageShow(args []string) error {
	fs := flag.NewFlagSet("ink village show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug (default: infer from cwd)")

	if pos, err := parseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return usageError{"village show takes no positional arguments"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveVillageProject(ctx, *project)
	if err != nil {
		return err
	}

	pv, err := c.client.Village(ctx, slug)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	return c.print(pv, func() string { return formatVillage(pv) })
}

func (c *cli) villageSet(args []string) error {
	fs := flag.NewFlagSet("ink village set", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug (default: infer from cwd)")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return usageError{"village set takes one argument: <file|->"}
	}

	var raw []byte
	if pos[0] == "-" {
		raw, err = io.ReadAll(io.LimitReader(c.stdin, 1<<20))
	} else {
		raw, err = os.ReadFile(filepath.Clean(pos[0])) //nolint:gosec // user-supplied village JSON file
	}

	if err != nil {
		return fmt.Errorf("village set: read %s: %w", pos[0], err)
	}

	var layout api.VillageLayout
	if err := json.Unmarshal(raw, &layout); err != nil {
		return fmt.Errorf("village set: invalid JSON: %w", err)
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveVillageProject(ctx, *project)
	if err != nil {
		return err
	}

	pv, err := c.client.SaveVillage(ctx, slug, layout)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	return c.print(pv, func() string { return formatVillage(pv) })
}

func (c *cli) villageGenerate(args []string) error {
	fs := flag.NewFlagSet("ink village generate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug (default: infer from cwd)")
	style := fs.String("style", "", "layout archetype (crossroads|crescent|citadel|clearing|twin-lanes)")
	theme := fs.String("theme", "", "visual theme (forest|edo)")
	seed := fs.String("seed", "", "optional deterministic seed")
	syncWF := fs.Bool("sync-workflow", false, "adapt buildings to the project's active workflow stages")

	if pos, err := parseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return usageError{"village generate takes no positional arguments (flags: --project, --style, --theme, --seed, --sync-workflow)"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveVillageProject(ctx, *project)
	if err != nil {
		return err
	}

	pv, err := c.client.GenerateVillage(ctx, slug, api.GenerateVillageRequest{
		Style:        *style,
		Theme:        *theme,
		Seed:         *seed,
		SyncWorkflow: *syncWF,
	})
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	return c.print(pv, func() string { return formatVillage(pv) })
}

func (c *cli) villageAddBuilding(args []string) error {
	fs := flag.NewFlagSet("ink village add-building", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug (default: infer from cwd)")
	bType := fs.String("type", "", "building type (posthouse|guildboard|watchtower|windmill|forge|gate|oak|garrison|library)")
	x := fs.Int("x", -1, "grid x coordinate (0..gridSize-1)")
	y := fs.Int("y", -1, "grid y coordinate (0..gridSize-1)")
	id := fs.String("id", "", "optional building id")
	label := fs.String("label", "", "optional display label")
	area := fs.String("area", "", "optional area or #tag filter")
	role := fs.String("role", "", "optional workflow stage role")

	var stages stringSliceFlag
	fs.Var(&stages, "stage", "workflow stage bound to this building (repeatable)")

	if pos, err := parseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return usageError{"village add-building takes flags: --type, --x, --y"}
	}

	if strings.TrimSpace(*bType) == "" || *x < 0 || *y < 0 {
		return usageError{"village add-building requires --type, --x and --y"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveVillageProject(ctx, *project)
	if err != nil {
		return err
	}

	cur, err := c.client.Village(ctx, slug)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	cur.Layout.Buildings = append(cur.Layout.Buildings, api.VillageBuilding{
		ID:          strings.TrimSpace(*id),
		Type:        strings.TrimSpace(*bType),
		Label:       strings.TrimSpace(*label),
		GX:          *x,
		GY:          *y,
		FilterArea:  strings.TrimSpace(*area),
		StageRole:   strings.TrimSpace(*role),
		BoundStages: []string(stages),
	})

	pv, err := c.client.SaveVillage(ctx, slug, cur.Layout)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	return c.print(pv, func() string { return formatVillage(pv) })
}

func (c *cli) villageMoveBuilding(args []string) error {
	fs := flag.NewFlagSet("ink village move-building", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug (default: infer from cwd)")
	x := fs.Int("x", -1, "new grid x coordinate (0..gridSize-1)")
	y := fs.Int("y", -1, "new grid y coordinate (0..gridSize-1)")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 || *x < 0 || *y < 0 {
		return usageError{"village move-building requires <id> --x <gx> --y <gy>"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveVillageProject(ctx, *project)
	if err != nil {
		return err
	}

	cur, err := c.client.Village(ctx, slug)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	found := false

	for i := range cur.Layout.Buildings {
		if cur.Layout.Buildings[i].ID == pos[0] {
			cur.Layout.Buildings[i].GX = *x
			cur.Layout.Buildings[i].GY = *y
			found = true

			break
		}
	}

	if !found {
		return fmt.Errorf("village move-building: building %q not found in %s", pos[0], slug)
	}

	pv, err := c.client.SaveVillage(ctx, slug, cur.Layout)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	return c.print(pv, func() string { return formatVillage(pv) })
}

func (c *cli) villageRemoveBuilding(args []string) error {
	fs := flag.NewFlagSet("ink village remove-building", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug (default: infer from cwd)")

	pos, err := parseInterspersed(fs, args)
	if err != nil || len(pos) != 1 {
		return usageError{"village remove-building requires <id>"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveVillageProject(ctx, *project)
	if err != nil {
		return err
	}

	cur, err := c.client.Village(ctx, slug)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	next := make([]api.VillageBuilding, 0, len(cur.Layout.Buildings))
	removed := false

	for _, b := range cur.Layout.Buildings {
		if b.ID == pos[0] {
			removed = true

			continue
		}

		next = append(next, b)
	}

	if !removed {
		return fmt.Errorf("village remove-building: building %q not found in %s", pos[0], slug)
	}

	cur.Layout.Buildings = next

	pv, err := c.client.SaveVillage(ctx, slug, cur.Layout)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	return c.print(pv, func() string { return formatVillage(pv) })
}

func (c *cli) villageRoad(args []string) error {
	if len(args) < 2 || (args[0] != "add" && args[0] != "remove") {
		return usageError{"village road needs: add|remove <x,y> [<x,y>...] [--project P]"}
	}

	action := args[0]
	fs := flag.NewFlagSet("ink village road "+action, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug (default: infer from cwd)")

	pos, err := parseInterspersed(fs, args[1:])
	if err != nil || len(pos) == 0 {
		return usageError{"village road " + action + " needs at least one <x,y> tile"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveVillageProject(ctx, *project)
	if err != nil {
		return err
	}

	cur, err := c.client.Village(ctx, slug)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	if action == "add" {
		cur.Layout.Roads = append(cur.Layout.Roads, pos...)
	} else {
		cur.Layout.Roads = slices.DeleteFunc(cur.Layout.Roads, func(r string) bool {
			return slices.Contains(pos, r)
		})
	}

	pv, err := c.client.SaveVillage(ctx, slug, cur.Layout)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	return c.print(pv, func() string { return formatVillage(pv) })
}

func (c *cli) villageReset(args []string) error {
	fs := flag.NewFlagSet("ink village reset", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	project := fs.String("project", "", "project slug (default: infer from cwd)")

	if pos, err := parseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return usageError{"village reset takes no positional arguments"}
	}

	ctx, cancel := c.ctx()
	defer cancel()

	slug, err := c.resolveVillageProject(ctx, *project)
	if err != nil {
		return err
	}

	pv, err := c.client.ResetVillage(ctx, slug)
	if err != nil {
		return err //nolint:wrapcheck // client errors are already named
	}

	return c.print(pv, func() string { return formatVillage(pv) })
}

func formatVillage(pv api.ProjectVillage) string {
	var b strings.Builder

	grid := pv.Layout.GridSize
	if grid == 0 {
		grid = 8
	}

	theme := pv.Layout.Theme
	if theme == "" {
		theme = "forest"
	}

	fmt.Fprintf(&b, "village %s (%s) · %dx%d · %s · %d buildings · %d roads\n", pv.Project, pv.Source, grid, grid, theme, len(pv.Layout.Buildings), len(pv.Layout.Roads))

	if pv.Error != "" {
		fmt.Fprintf(&b, "warning: %s\n", pv.Error)
	}

	for _, bld := range pv.Layout.Buildings {
		extra := ""
		if bld.FilterArea != "" {
			extra += " area=" + bld.FilterArea
		}

		if len(bld.BoundStages) > 0 {
			extra += " stages=" + strings.Join(bld.BoundStages, ",")
		}

		fmt.Fprintf(&b, "  %-16s %-10s (%d,%d)  %s%s\n", bld.ID, bld.Type, bld.GX, bld.GY, bld.Label, extra)
	}

	if len(pv.Layout.Roads) > 0 {
		fmt.Fprintf(&b, "  roads: %s\n", strings.Join(pv.Layout.Roads, " "))
	}

	return b.String()
}
