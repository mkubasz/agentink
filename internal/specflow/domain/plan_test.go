package domain_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/specflow/domain"
)

func TestPlanParse_NoFrontmatter(t *testing.T) {
	t.Parallel()

	raw := []byte("# AgentInk Dogfooding Hub Plan\n\nIntro.\n\n<!-- spec-queue -->\n1. INK-3 — Browser hub\n\n## Progress\n- Done.\n")

	pl, ok := domain.ParsePlanFile("agentink", "docs/plans/dogfooding-hub.md", raw)
	if !ok {
		t.Fatal("ParsePlanFile returned ok=false")
	}

	if pl.Title != "AgentInk Dogfooding Hub Plan" || pl.Health != "" || pl.PlanHash != domain.SpecHash(raw) {
		t.Fatalf("parsed plan = %+v", pl)
	}

	if pl.TotalCount != 1 || len(pl.Items) != 1 || pl.Items[0].SpecID != "INK-3" {
		t.Fatalf("Items = %+v", pl.Items)
	}
}

func TestPlanParse_FrontmatterHealthAndHeadingPrecedence(t *testing.T) {
	t.Parallel()

	raw := []byte("---\ntitle: \"Frontmatter Title #1\"\nhealth: at_risk\n---\n\n# Body Heading #2\n\n<!-- spec-queue -->\n1. INK-12 — Orders\n")

	pl, ok := domain.ParsePlanFile("agentink", "docs/plans/q2.md", raw)
	if !ok {
		t.Fatal("ParsePlanFile returned ok=false")
	}

	if pl.Title != "Body Heading #2" || pl.Health != domain.PlanHealthAtRisk || pl.PlanHash != domain.SpecHash(raw) {
		t.Fatalf("parsed plan = %+v", pl)
	}
}

func TestPlanParse_FrontmatterTitleFallbackAndUnknownHealth(t *testing.T) {
	t.Parallel()

	raw := []byte("---\ntitle: \"Q2: Release #1\"\nhealth: on_track\n---\n\n<!-- spec-queue -->\n")

	pl, ok := domain.ParsePlanFile("agentink", "docs/plans/q2.md", raw)
	if !ok {
		t.Fatal("ParsePlanFile returned ok=false")
	}

	if pl.Title != "Q2: Release #1" || pl.Health != domain.PlanHealthOnTrack {
		t.Fatalf("parsed plan = %+v", pl)
	}

	badRaw := []byte("---\nhealth: banana\n---\n\n# Plan\n\n<!-- spec-queue -->\n")

	badPl, ok := domain.ParsePlanFile("agentink", "docs/plans/bad-health.md", badRaw)
	if !ok || badPl.Health != "" {
		t.Fatalf("bad health plan = (%+v, %v), want empty health", badPl, ok)
	}
}

func TestPlanSafeNewFilePath_ContainmentAndSymlinks(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	outside := t.TempDir()

	got, err := domain.SafeNewFilePath(repo, "docs/plans/q2-roadmap.md")
	if err != nil {
		t.Fatalf("SafeNewFilePath(missing dirs): %v", err)
	}

	repoReal, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}

	want := filepath.Join(repoReal, "docs", "plans", "q2-roadmap.md")
	if got != want {
		t.Fatalf("SafeNewFilePath = %q, want %q", got, want)
	}

	for _, bad := range []string{
		"",
		"/etc/passwd",
		"../escape.md",
		"docs/../../escape.md",
		"docs\\plans\\win.md",
		"C:plan.md",
		"docs/plans/bad\x00.md",
		".",
		"..",
	} {
		if _, err := domain.SafeNewFilePath(repo, bad); !errors.Is(err, domain.ErrPathEscape) {
			t.Errorf("SafeNewFilePath(%q) err = %v, want ErrPathEscape", bad, err)
		}
	}

	assertSymlinkEscapeRefused(t, outside)
	assertSymlinkEscapeRefused(t, filepath.Join(outside, "nonexistent"))
}

func assertSymlinkEscapeRefused(t *testing.T, target string) {
	t.Helper()

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(target, filepath.Join(repo, "docs", "plans")); err != nil {
		t.Fatal(err)
	}

	if _, err := domain.SafeNewFilePath(repo, "docs/plans/escape.md"); !errors.Is(err, domain.ErrPathEscape) {
		t.Fatalf("SafeNewFilePath through symlink -> %q err = %v, want ErrPathEscape", target, err)
	}
}

func TestPlanRenderNewMarkdown_RoundTripsParse(t *testing.T) {
	t.Parallel()

	md, err := domain.RenderNewPlanMarkdown("Q2: Release #1", domain.PlanHealthOnTrack, "Ship orders & plans.")
	if err != nil {
		t.Fatalf("RenderNewPlanMarkdown: %v", err)
	}

	text := string(md)
	if !strings.Contains(text, "health: on_track\n") || !strings.Contains(text, "# Q2: Release #1\n") ||
		!strings.Contains(text, "<!-- spec-queue -->\n") || !strings.Contains(text, "## Progress\n") {
		t.Fatalf("unexpected rendered markdown:\n%s", text)
	}

	pl, ok := domain.ParsePlanFile("agentink", "docs/plans/q2.md", md)
	if !ok {
		t.Fatal("ParsePlanFile failed on rendered markdown")
	}

	if pl.Title != "Q2: Release #1" || pl.Health != domain.PlanHealthOnTrack || pl.PlanHash != domain.SpecHash(md) {
		t.Fatalf("parsed plan = %+v", pl)
	}

	mdAuto, err := domain.RenderNewPlanMarkdown("Auto Plan", "", "")
	if err != nil {
		t.Fatalf("RenderNewPlanMarkdown(auto): %v", err)
	}

	if strings.Contains(string(mdAuto), "health:") {
		t.Fatalf("expected no health key for empty health:\n%s", mdAuto)
	}
}

func TestPlanRewriteHealthFrontmatter_NoFrontmatterRoundTrip(t *testing.T) {
	t.Parallel()

	orig := []byte("# AgentInk Dogfooding Hub Plan\n\nOverview.\n\n<!-- spec-queue -->\n1. INK-3 — Hub\n\n## Progress\n- Shipped.\n")

	noop, err := domain.RewritePlanHealthFrontmatter(orig, "")
	if err != nil || !bytes.Equal(noop, orig) {
		t.Fatalf("Rewrite(empty) err=%v equal=%v", err, bytes.Equal(noop, orig))
	}

	withHealth, err := domain.RewritePlanHealthFrontmatter(orig, domain.PlanHealthAtRisk)
	if err != nil {
		t.Fatalf("Rewrite(at_risk): %v", err)
	}

	if !bytes.Equal(withHealth, append([]byte("---\nhealth: at_risk\n---\n"), orig...)) {
		t.Fatalf("withHealth = %q", withHealth)
	}

	offTrack, err := domain.RewritePlanHealthFrontmatter(withHealth, domain.PlanHealthOffTrack)
	if err != nil {
		t.Fatalf("Rewrite(off_track): %v", err)
	}

	if !bytes.Equal(offTrack, append([]byte("---\nhealth: off_track\n---\n"), orig...)) {
		t.Fatalf("offTrack = %q", offTrack)
	}

	cleared, err := domain.RewritePlanHealthFrontmatter(offTrack, "")
	if err != nil || !bytes.Equal(cleared, orig) {
		t.Fatalf("Rewrite(clear) err=%v equal=%v", err, bytes.Equal(cleared, orig))
	}
}

func TestPlanRewriteHealthFrontmatter_ExistingAndCRLFAndInvalid(t *testing.T) {
	t.Parallel()

	body := "\n# Q2 Plan\n\n<!-- spec-queue -->\n1. INK-12 — Orders\n\n## Progress\n- Started"
	orig := []byte("---\ntitle: \"Q2 Plan\"\nowner: mk\n---\n" + body)

	added, err := domain.RewritePlanHealthFrontmatter(orig, domain.PlanHealthOnTrack)
	if err != nil || string(added) != "---\ntitle: \"Q2 Plan\"\nowner: mk\nhealth: on_track\n---\n"+body {
		t.Fatalf("add health err=%v got=%q", err, added)
	}

	updated, err := domain.RewritePlanHealthFrontmatter(added, domain.PlanHealthAtRisk)
	if err != nil || string(updated) != "---\ntitle: \"Q2 Plan\"\nowner: mk\nhealth: at_risk\n---\n"+body {
		t.Fatalf("update health err=%v got=%q", err, updated)
	}

	removed, err := domain.RewritePlanHealthFrontmatter(updated, "")
	if err != nil || !bytes.Equal(removed, orig) {
		t.Fatalf("remove health err=%v got=%q", err, removed)
	}

	crlfOrig := []byte("---\r\ntitle: \"Win\"\r\n---\r\n\r\n# Win\r\n<!-- spec-queue -->\r\n")

	crlfOut, err := domain.RewritePlanHealthFrontmatter(crlfOrig, domain.PlanHealthAtRisk)
	if err != nil || string(crlfOut) != "---\r\ntitle: \"Win\"\r\nhealth: at_risk\r\n---\r\n\r\n# Win\r\n<!-- spec-queue -->\r\n" {
		t.Fatalf("CRLF err=%v got=%q", err, crlfOut)
	}

	if _, err := domain.RewritePlanHealthFrontmatter([]byte("# Plan\n<!-- spec-queue -->\n"), "on-track"); !errors.Is(err, domain.ErrBadPlanHealth) {
		t.Fatalf("err = %v, want ErrBadPlanHealth", err)
	}
}

func TestPlanStore_UpsertGetAndDuckMapping(t *testing.T) {
	t.Parallel()

	st := domain.NewStore()
	raw := []byte("---\ntitle: \"Roadmap\"\nhealth: on_track\n---\n\n# Roadmap\n\n<!-- spec-queue -->\n")

	pl, ok := domain.ParsePlanFile("agentink", "docs/plans/roadmap.md", raw)
	if !ok {
		t.Fatal("ParsePlanFile failed")
	}

	stored := st.UpsertPlan("agentink", pl)
	if stored.Health != domain.PlanHealthOnTrack || stored.PlanHash != domain.SpecHash(raw) {
		t.Fatalf("UpsertPlan = %+v", stored)
	}

	got, found := st.GetPlan("agentink", "roadmap")
	if !found || got.Health != domain.PlanHealthOnTrack || got.PlanHash != stored.PlanHash {
		t.Fatalf("GetPlan = (%+v, %v)", got, found)
	}

	duckRec := domain.ToDuckPlan(got)
	if duckRec.Health != domain.PlanHealthOnTrack || duckRec.PlanHash != stored.PlanHash {
		t.Fatalf("ToDuckPlan = %+v", duckRec)
	}

	roundTrip := domain.FromDuckPlan(duckRec)
	if roundTrip.Health != domain.PlanHealthOnTrack || roundTrip.PlanHash != stored.PlanHash {
		t.Fatalf("FromDuckPlan = %+v", roundTrip)
	}
}
