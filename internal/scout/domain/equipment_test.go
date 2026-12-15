package domain_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

func TestEquipmentVault_PersistsMode0600AndNeverLeaksTokensInPublicList(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "scout-equipment.json")

	v, err := domain.OpenEquipmentVault(vaultPath)
	if err != nil {
		t.Fatalf("OpenEquipmentVault: %v", err)
	}

	if len(v.List()) < 5 {
		t.Fatalf("expected built-in equipment slots, got %d", len(v.List()))
	}

	sampleVal := "tvly-fixture-9988"
	enabled := true

	updated, err := v.Upsert("tavily", api.UpsertScoutEquipmentRequest{
		Enabled: &enabled,
		Token:   &sampleVal,
	}, time.Date(2026, 12, 15, 22, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Upsert tavily: %v", err)
	}

	if !updated.HasToken || updated.TokenHint != "••••9988" {
		t.Fatalf("unexpected public token state: has=%v hint=%q", updated.HasToken, updated.TokenHint)
	}

	assertFileMode0600(t, vaultPath)
	assertVaultReopenAndBriefRedaction(t, vaultPath, sampleVal)
}

func assertFileMode0600(t *testing.T, p string) {
	t.Helper()

	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat vault: %v", err)
	}

	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("vault mode = %#o, want 0600", perm)
	}
}

func assertVaultReopenAndBriefRedaction(t *testing.T, vaultPath, apiKey string) {
	t.Helper()

	v2, err := domain.OpenEquipmentVault(vaultPath)
	if err != nil {
		t.Fatalf("reopen vault: %v", err)
	}

	items, env, envNames := v2.ResolveLoadout([]string{"agent-browser", "tavily"})
	if len(items) != 2 || env["TAVILY_API_KEY"] != apiKey || env["AGENT_BROWSER_ENGINE"] != "google" || len(envNames) < 2 {
		t.Fatalf("unexpected loadout: items=%d env=%v envNames=%v", len(items), env, envNames)
	}

	note, wps := domain.BuildScholarPlan("tokenizer from scratch", "", items)
	exp := api.ScoutExpedition{
		ID:          "01TEST",
		Topic:       "tokenizer from scratch",
		ScholarNote: note,
		Waypoints:   wps,
	}

	brief := domain.BuildScoutBrief(exp, items)
	if strings.Contains(brief, apiKey) {
		t.Fatalf("brief leaked raw API key!")
	}

	if !strings.Contains(brief, "$TAVILY_API_KEY") {
		t.Fatalf("brief should reference env var name $TAVILY_API_KEY, got:\n%s", brief)
	}
}

func TestEquipmentVault_CustomToolLifecycleAndBuiltinProtection(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "scout-equipment.json")

	v, err := domain.OpenEquipmentVault(vaultPath)
	if err != nil {
		t.Fatalf("OpenEquipmentVault: %v", err)
	}

	if err := v.Delete("duckduckgo"); !errors.Is(err, domain.ErrBuiltinProtected) {
		t.Fatalf("Delete builtin = %v, want ErrBuiltinProtected", err)
	}

	reqTok := true
	tok := "pplx-123456"

	created, err := v.Upsert("perplexity", api.UpsertScoutEquipmentRequest{
		Name:          "Perplexity Sonar",
		Category:      "search",
		Description:   "Citation-backed deep search API",
		EnvVar:        "PERPLEXITY_API_KEY",
		RequiresToken: &reqTok,
		Token:         &tok,
	}, time.Now())
	if err != nil {
		t.Fatalf("Upsert custom: %v", err)
	}

	if created.Builtin || !created.HasToken || created.TokenHint != "••••3456" {
		t.Fatalf("unexpected custom tool: %+v", created)
	}

	if err := v.Delete("perplexity"); err != nil {
		t.Fatalf("Delete custom: %v", err)
	}

	for _, it := range v.List() {
		if it.ID == "perplexity" {
			t.Fatalf("custom item still present after delete")
		}
	}
}
