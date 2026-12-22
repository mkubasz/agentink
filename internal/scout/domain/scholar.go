package domain

import (
	"fmt"
	"math"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Default waypoint coordinates tracing a scenic curved forest-expedition trail
// across the cartographic PixiJS Scout Map (normalized 0..1 coordinates).
var defaultTrailCoords = [][2]float64{
	{0.15, 0.72},
	{0.31, 0.42},
	{0.50, 0.62},
	{0.69, 0.34},
	{0.85, 0.56},
	{0.78, 0.78},
	{0.36, 0.78},
}

// BuildScholarPlan synthesizes an initial structured research plan (Scholar /
// Supervisor briefing + ordered map waypoints) tailored to topic and equipment.
func BuildScholarPlan(topic, objective string, equipment []api.ScoutEquipmentItem) (string, []api.ScoutWaypoint) {
	t := strings.TrimSpace(topic)
	obj := strings.TrimSpace(objective)

	toolNames := make([]string, 0, len(equipment))
	for _, eq := range equipment {
		toolNames = append(toolNames, eq.Name)
	}

	toolLine := "standard web/local research tools"
	if len(toolNames) > 0 {
		toolLine = strings.Join(toolNames, ", ")
	}

	scholarNote := fmt.Sprintf(
		"Plan Uczonego dla tematu „%s”: 5 etapów od rozpoznania pojęć i źródeł pierwotnych, przez porównanie implementacji i architektur, aż po syntetyczny raport z rekomendacją. Przydzielony ekwipunek: %s.",
		t, toolLine,
	)
	if obj != "" {
		scholarNote += " Cel dodatkowy: " + obj
	}

	waypoints := []api.ScoutWaypoint{
		{
			ID:     "wp-1",
			Title:  "Zakres i definicje",
			Goal:   fmt.Sprintf("Ustal kluczowe pojęcia, granice problemu i słownik dla: %s.", t),
			Kind:   "recon",
			Status: WaypointPending,
			X:      defaultTrailCoords[0][0],
			Y:      defaultTrailCoords[0][1],
		},
		{
			ID:     "wp-2",
			Title:  "Źródła i literatura",
			Goal:   fmt.Sprintf("Zbierz najważniejsze artykuły, dokumentację, paper-y i benchmarki nt. %s.", t),
			Kind:   "sources",
			Status: WaypointPending,
			X:      defaultTrailCoords[1][0],
			Y:      defaultTrailCoords[1][1],
		},
		{
			ID:     "wp-3",
			Title:  "Implementacje i narzędzia",
			Goal:   fmt.Sprintf("Przeanalizuj istniejące rozwiązania open-source i podejścia „from scratch” dla %s.", t),
			Kind:   "compare",
			Status: WaypointPending,
			X:      defaultTrailCoords[2][0],
			Y:      defaultTrailCoords[2][1],
		},
		{
			ID:     "wp-4",
			Title:  "Pułapki i kompromisy",
			Goal:   fmt.Sprintf("Zidentyfikuj główne edge-case’y, kompromisy wydajnościowe i ryzyka w %s.", t),
			Kind:   "deep-dive",
			Status: WaypointPending,
			X:      defaultTrailCoords[3][0],
			Y:      defaultTrailCoords[3][1],
		},
		{
			ID:     "wp-5",
			Title:  "Synteza i raport końcowy",
			Goal:   fmt.Sprintf("Złóż kompletny raport Markdown z cytowaniami, architekturą i planem wdrożenia dla %s.", t),
			Kind:   "synthesis",
			Status: WaypointPending,
			X:      defaultTrailCoords[4][0],
			Y:      defaultTrailCoords[4][1],
		},
	}

	return scholarNote, waypoints
}

// NormalizeWaypoints validates, assigns stable IDs, clamps coordinates, and
// ensures every waypoint starts with a valid status.
func NormalizeWaypoints(raw []api.ScoutWaypoint) []api.ScoutWaypoint {
	out := make([]api.ScoutWaypoint, 0, len(raw))
	seen := map[string]bool{}

	for i, wp := range raw {
		title := strings.TrimSpace(wp.Title)
		if title == "" {
			continue
		}

		id := strings.TrimSpace(wp.ID)
		if id == "" || seen[id] {
			id = fmt.Sprintf("wp-%d", i+1)
		}

		seen[id] = true

		status := strings.TrimSpace(wp.Status)
		if !IsValidWaypointStatus(status) {
			status = WaypointPending
		}

		kind := strings.TrimSpace(wp.Kind)
		if kind == "" {
			kind = "recon"
		}

		x, y := wp.X, wp.Y
		if x <= 0.04 || x >= 0.96 || y <= 0.06 || y >= 0.94 || math.IsNaN(x) || math.IsNaN(y) {
			coord := defaultTrailCoords[i%len(defaultTrailCoords)]
			x, y = coord[0], coord[1]
		}

		out = append(out, api.ScoutWaypoint{
			ID:           id,
			Title:        title,
			Goal:         strings.TrimSpace(wp.Goal),
			Kind:         kind,
			Status:       status,
			X:            x,
			Y:            y,
			Note:         strings.TrimSpace(wp.Note),
			SourcesCount: wp.SourcesCount,
			UpdatedAt:    wp.UpdatedAt,
		})
	}

	return out
}

// BuildScoutBrief builds the structured prompt handed to the Scout agent CLI.
// It names equipped tools and env var identifiers ONLY — never secret values.
// inkCmd is the command or absolute path to invoke the agentink-cli CLI (defaults to "agentink-cli").
func BuildScoutBrief(exp api.ScoutExpedition, equipment []api.ScoutEquipmentItem, inkCmd ...string) string {
	cli := "agentink-cli"
	if len(inkCmd) > 0 && strings.TrimSpace(inkCmd[0]) != "" {
		cli = strings.TrimSpace(inkCmd[0])
	}

	var b strings.Builder

	fmt.Fprintf(&b, "# AgentInk Scout Expedition: %s\n\n", exp.Topic)
	fmt.Fprintf(&b, "- Expedition ID: `%s`\n", exp.ID)

	if exp.Project != "" {
		fmt.Fprintf(&b, "- Project: `%s`\n", exp.Project)
	}

	if exp.Objective != "" {
		fmt.Fprintf(&b, "- Objective: %s\n", exp.Objective)
	}

	if exp.Budget != nil && (exp.Budget.MaxTurns > 0 || exp.Budget.TimeoutMinutes > 0) {
		fmt.Fprintf(&b, "- Budget: max_turns=%d, timeout=%dm\n", exp.Budget.MaxTurns, exp.Budget.TimeoutMinutes)
	}

	if exp.ScholarNote != "" {
		fmt.Fprintf(&b, "\n## Scholar / Supervisor Guidance\n%s\n", exp.ScholarNote)
	}

	b.WriteString("\n## Equipped Tools (Loadout)\n")
	writeEquipmentSection(&b, equipment)

	b.WriteString("\n## Expedition Plan (Waypoints)\n")

	for i, wp := range exp.Waypoints {
		fmt.Fprintf(&b, "%d. `%s` — **%s** (%s): %s\n", i+1, wp.ID, wp.Title, wp.Status, wp.Goal)
	}

	b.WriteString("\n## Reporting Protocol (live map updates & owner decisions)\n")
	fmt.Fprintf(&b, "Keep the owner's Scout Map updated in real time using `%s`:\n", cli)
	fmt.Fprintf(&b, "- Start a waypoint: `%s scout step %s <wp-id> --status active --note \"starting ...\"`\n", cli, exp.ID)
	fmt.Fprintf(&b, "- Complete a waypoint with formatted Markdown findings (lists, inline code, links — use `--note-file` for multi-line Markdown): `%s scout step %s <wp-id> --status done --sources <N> --note-file <step-notes.md>`\n", cli, exp.ID)
	fmt.Fprintf(&b, "- Log a field note: `%s scout note %s \"insight or citation\"`\n", cli, exp.ID)
	fmt.Fprintf(&b, "- Save final structured Markdown report (headings, comparison tables, citations) & finish: `%s scout report %s --complete --file <report.md>`\n", cli, exp.ID)
	fmt.Fprintf(&b, "- **Submit owner decisions / follow-up questions to the panel** (never leave them only in terminal text!): `%s scout ask %s --title \"<question>\" --body \"<context>\" --option \"A:<opt1>\" --option \"B:<opt2>\" --recommend A`\n", cli, exp.ID)

	if exp.Sandbox != nil && exp.Sandbox.Enabled {
		writeSandboxBriefSection(&b, cli, exp)
	}

	return b.String()
}

func writeSandboxBriefSection(b *strings.Builder, cli string, exp api.ScoutExpedition) {
	cmds := BuildOpenShellCommands(*exp.Sandbox)

	b.WriteString("\n## Research Implementation Sandbox (OpenShell + Python 3.14 + uv + Marimo)\n")
	fmt.Fprintf(b, "- Sandbox name: `%s` (provider: `%s`, template: `%s`)\n", exp.Sandbox.SandboxName, exp.Sandbox.Provider, exp.Sandbox.Template)

	if exp.Sandbox.WorkspaceDir != "" {
		fmt.Fprintf(b, "- Workspace dir: `%s`\n", exp.Sandbox.WorkspaceDir)
	}

	fmt.Fprintf(b, "- Provision or refresh lab workspace: `%s scout sandbox init %s`\n", cli, exp.ID)
	b.WriteString("- Put prototype Python 3.14 modules in `experiments/` and interactive Marimo demos/benchmarks in `notebooks/research_lab.py`.\n")
	fmt.Fprintf(b, "- Run isolated in NVIDIA OpenShell: `%s`\n", cmds.CreateCmd)
	fmt.Fprintf(b, "- Interactive Marimo URL (when forwarded): %s\n", exp.Sandbox.MarimoURL)
}

func writeEquipmentSection(b *strings.Builder, equipment []api.ScoutEquipmentItem) {
	if len(equipment) == 0 {
		b.WriteString("- Default local knowledge & available CLI tools.\n")

		return
	}

	for _, eq := range equipment {
		b.WriteString("- **" + eq.Name + "** (`" + eq.ID + "`): " + eq.Description)

		switch {
		case eq.EnvVar != "" && eq.HasToken:
			fmt.Fprintf(b, " [env `$%s` injected]", eq.EnvVar)
		case eq.EnvVar != "" && eq.RequiresToken:
			fmt.Fprintf(b, " [token `$%s` not set]", eq.EnvVar)
		}

		if eng := eq.Options["search_engine"]; eng != "" {
			fmt.Fprintf(b, " [engine=%s]", eng)
		}

		b.WriteByte('\n')
	}
}

// SlugifyTopic converts a free-form research topic into a safe lowercase filename slug.
func SlugifyTopic(topic string) string {
	return slugifyASCII(topic, 56, "research-report")
}

func slugifyASCII(raw string, maxLen int, fallback string) string {
	var b strings.Builder

	prevDash := false

	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)

			prevDash = false
		case !prevDash && b.Len() > 0:
			b.WriteByte('-')

			prevDash = true
		}

		if b.Len() >= maxLen {
			break
		}
	}

	out := strings.Trim(b.String(), "-")
	if out == "" {
		return fallback
	}

	return out
}
