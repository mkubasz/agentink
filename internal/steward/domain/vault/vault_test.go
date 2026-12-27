package vault_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/steward/domain/provider"
	"github.com/mkubasz/agentink/internal/steward/domain/vault"
)

const (
	testClaudeCLIID      = "claude-cli"
	testRoleUser         = "user"
	testChunkTextDelta   = "text_delta"
	testToolListProjects = "list_projects"
	testOSWindows        = "windows"
)

func fakeClaudeLookPath(bin string) (string, error) {
	if bin == "claude" {
		return "/usr/local/bin/claude", nil
	}

	return "", errors.New("not found")
}

func TestVault_PersistenceMaskingAndCustomProviders(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "steward.json")

	v, err := vault.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	if pub := v.Public(); pub.ActiveProvider != testClaudeCLIID {
		t.Fatalf("initial active_provider = %q, want claude-cli", pub.ActiveProvider)
	}

	testKey := "test-token-value-9876"
	model := "openai/gpt-4.1-nano"

	updated, err := v.UpsertProvider("openrouter", api.UpsertStewardProviderRequest{
		APIKey: &testKey,
		Model:  &model,
	}, time.Now())
	if err != nil || !updated.HasAPIKey || updated.APIKeyHint != "••••9876" || !updated.Available {
		t.Fatalf("UpsertProvider openrouter: item=%+v err=%v", updated, err)
	}

	info, err := os.Stat(vaultPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("vault stat perm=%v err=%v, want 0600", info, err)
	}

	assertVaultCustomLifecycle(t, vaultPath, testKey, model)
}

func assertVaultCustomLifecycle(t *testing.T, vaultPath, wantKey, wantModel string) {
	t.Helper()

	v, err := vault.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("reopen OpenVault: %v", err)
	}

	customURL := "http://127.0.0.1:1234/v1"
	customModel := "local-tiny"

	if _, err := v.UpsertProvider("my-lmstudio", api.UpsertStewardProviderRequest{
		Label:   "LM Studio Local",
		Kind:    api.ProviderKindOpenAI,
		BaseURL: &customURL,
		Model:   &customModel,
	}, time.Now()); err != nil {
		t.Fatalf("UpsertProvider custom: %v", err)
	}

	if err := v.DeleteProvider(testClaudeCLIID); !errors.Is(err, provider.ErrBuiltinProtected) {
		t.Fatalf("DeleteProvider(builtin) = %v, want ErrBuiltinProtected", err)
	}

	rawOR, _, err := v.ResolveProvider("openrouter")
	if err != nil || rawOR.APIKey != wantKey || rawOR.Model != wantModel {
		t.Fatalf("reloaded openrouter mismatch: cfg=%+v err=%v", rawOR, err)
	}

	if err := v.DeleteProvider("my-lmstudio"); err != nil {
		t.Fatalf("DeleteProvider(custom): %v", err)
	}
}

func TestVault_DefaultsAndLanguagePersistence(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "steward.json")

	v, err := vault.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	if pub := v.Public(); pub.Name != "Estate Steward" || pub.Language != provider.LanguageEnglish {
		t.Fatalf("defaults = (%q, %q), want (Estate Steward, en)", pub.Name, pub.Language)
	}

	badLang := "de"
	if _, err := v.UpdateConfig(api.UpdateStewardConfigRequest{Language: &badLang}, time.Now()); !errors.Is(err, provider.ErrInvalidLanguage) {
		t.Fatalf("UpdateConfig invalid language = %v, want ErrInvalidLanguage", err)
	}

	plLang := provider.LanguagePolish
	customName := "Forest Steward"

	updated, err := v.UpdateConfig(api.UpdateStewardConfigRequest{
		Language: &plLang,
		Name:     &customName,
	}, time.Now())
	if err != nil || updated.Language != provider.LanguagePolish || updated.Name != customName {
		t.Fatalf("UpdateConfig pl: got=(%q,%q) err=%v", updated.Name, updated.Language, err)
	}

	reopened, err := vault.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("reopen OpenVault: %v", err)
	}

	if reopened.Language() != provider.LanguagePolish || reopened.Public().Name != customName {
		t.Fatalf("reopened mismatch: lang=%q name=%q", reopened.Language(), reopened.Public().Name)
	}
}

func TestVault_LegacyPolishNameMigratesToEnglishDefault(t *testing.T) {
	t.Parallel()

	legacyPath := filepath.Join(t.TempDir(), "legacy-steward.json")
	legacyDoc := `{"version":1,"enabled":true,"name":"Zarządca Włości","active_provider":"claude-cli","permission_mode":"ask","max_iterations":15,"temperature":0.2}`

	if err := os.WriteFile(legacyPath, []byte(legacyDoc), 0o600); err != nil {
		t.Fatalf("write legacy vault: %v", err)
	}

	migrated, err := vault.OpenVault(legacyPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault legacy: %v", err)
	}

	if got := migrated.Public(); got.Name != "Estate Steward" || got.Language != provider.LanguageEnglish {
		t.Fatalf("legacy migration = (%q, %q), want (Estate Steward, en)", got.Name, got.Language)
	}
}

func TestVault_MaxActiveMissionsValidationAndPersistence(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "steward.json")

	v, err := vault.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	if got := v.MaxActiveMissions(); got != 0 {
		t.Fatalf("initial MaxActiveMissions = %d, want 0", got)
	}

	for _, bad := range []int{0, -5, provider.MaxMaxActiveMissions + 1} {
		n := bad
		if _, err := v.UpdateConfig(api.UpdateStewardConfigRequest{MaxActiveMissions: &n}, time.Now()); !errors.Is(err, provider.ErrInvalidMaxActiveMissions) {
			t.Fatalf("UpdateConfig(%d) = %v, want ErrInvalidMaxActiveMissions", bad, err)
		}
	}

	want := 100

	updated, err := v.UpdateConfig(api.UpdateStewardConfigRequest{MaxActiveMissions: &want}, time.Now())
	if err != nil || updated.MaxActiveMissions != want || v.MaxActiveMissions() != want {
		t.Fatalf("UpdateConfig(100) = (%+v, %d, %v)", updated, v.MaxActiveMissions(), err)
	}

	reopened, err := vault.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("reopen OpenVault: %v", err)
	}

	if reopened.MaxActiveMissions() != want || reopened.Public().MaxActiveMissions != want {
		t.Fatalf("reopened MaxActiveMissions = (%d, %d), want %d", reopened.MaxActiveMissions(), reopened.Public().MaxActiveMissions, want)
	}
}

func TestVault_RetiredBuiltinsAreDroppedOnLoad(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "steward.json")
	doc := `{"version":1,"enabled":true,"active_provider":"ollama","providers":[
		{"id":"gemini-cli","kind":"cli","binary":"gemini","builtin":true},
		{"id":"ollama","kind":"openai","builtin":true},
		{"id":"mine","kind":"openai","builtin":false}]}`

	if err := os.WriteFile(vaultPath, []byte(doc), 0o600); err != nil {
		t.Fatalf("write vault: %v", err)
	}

	v, err := vault.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	pub := v.Public()
	got := make(map[string]string, len(pub.Providers))

	for _, p := range pub.Providers {
		got[p.ID] = p.BaseURL
	}

	for _, id := range []string{"gemini-cli", "ollama"} {
		if _, ok := got[id]; ok {
			t.Errorf("retired provider %q still listed", id)
		}
	}

	if _, ok := got["mine"]; !ok {
		t.Error("custom provider was dropped")
	}

	if got["lmstudio"] != "http://127.0.0.1:1234/v1" {
		t.Errorf("lmstudio base_url = %q", got["lmstudio"])
	}

	if pub.ActiveProvider != testClaudeCLIID {
		t.Errorf("active provider = %q, want claude-cli", pub.ActiveProvider)
	}
}

func TestVaultAtomicity_ValidationAndPersistFailureRollback(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vaultPath := filepath.Join(dir, "steward.json")

	v, err := vault.OpenVault(vaultPath, fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}

	// Seed initial valid on-disk file and custom provider.
	enLang := provider.LanguageEnglish
	askMode := provider.PermissionAsk

	if _, err := v.UpdateConfig(api.UpdateStewardConfigRequest{
		PermissionMode: &askMode,
		Language:       &enLang,
	}, time.Now()); err != nil {
		t.Fatalf("seed UpdateConfig: %v", err)
	}

	customURL := "http://127.0.0.1:4321/v1"
	customModel := "tiny-v1"

	if _, err := v.UpsertProvider("custom-atomic", api.UpsertStewardProviderRequest{
		Label:   "Custom Atomic",
		Kind:    api.ProviderKindOpenAI,
		BaseURL: &customURL,
		Model:   &customModel,
	}, time.Now()); err != nil {
		t.Fatalf("seed UpsertProvider: %v", err)
	}

	// 1. Validation failure midway through UpdateConfig must NOT mutate permission_mode in memory.
	autoMode := provider.PermissionAutonomous
	badLang := "zz"

	if _, err := v.UpdateConfig(api.UpdateStewardConfigRequest{
		PermissionMode: &autoMode,
		Language:       &badLang,
	}, time.Now()); !errors.Is(err, provider.ErrInvalidLanguage) {
		t.Fatalf("UpdateConfig invalid language = %v, want ErrInvalidLanguage", err)
	}

	if got := v.Public(); got.PermissionMode != provider.PermissionAsk || got.Language != provider.LanguageEnglish {
		t.Fatalf("partial in-memory mutation after validation failure: perm=%q lang=%q", got.PermissionMode, got.Language)
	}

	// 2. Persist failure (read-only directory) must NOT mutate in-memory state on UpdateConfig, UpsertProvider, or DeleteProvider.
	assertVaultReadOnlyRollback(t, customURL, customModel, autoMode)
}

func assertVaultReadOnlyRollback(t *testing.T, customURL, customModel, autoMode string) {
	t.Helper()

	roDir := filepath.Join(t.TempDir(), "ro")
	if err := os.MkdirAll(roDir, 0o700); err != nil {
		t.Fatalf("mkdir ro: %v", err)
	}

	vRO, err := vault.OpenVault(filepath.Join(roDir, "steward.json"), fakeClaudeLookPath)
	if err != nil {
		t.Fatalf("OpenVault ro: %v", err)
	}

	if _, err := vRO.UpsertProvider("custom-ro", api.UpsertStewardProviderRequest{
		Label: "Custom RO", Kind: api.ProviderKindOpenAI, BaseURL: &customURL, Model: &customModel,
	}, time.Now()); err != nil {
		t.Fatalf("seed ro custom provider: %v", err)
	}

	if err := os.Chmod(roDir, 0o500); err != nil { //nolint:gosec // test read-only dir for persist rollback proof
		t.Fatalf("chmod roDir 0500: %v", err)
	}

	defer func() { _ = os.Chmod(roDir, 0o700) }() //nolint:gosec // restore dir perms for t.TempDir cleanup

	if _, err := vRO.UpdateConfig(api.UpdateStewardConfigRequest{PermissionMode: &autoMode}, time.Now()); err == nil {
		t.Fatal("UpdateConfig in read-only dir succeeded, want error")
	}

	if got := vRO.Public().PermissionMode; got != provider.PermissionAsk {
		t.Fatalf("UpdateConfig mutated in-memory permission_mode to %q despite persist error", got)
	}

	assertVaultProviderRollback(t, vRO, customURL, customModel)
}

func assertVaultProviderRollback(t *testing.T, vRO *vault.Vault, customURL, customModel string) {
	t.Helper()

	newModel := "tiny-v2"
	if _, err := vRO.UpsertProvider("custom-ro", api.UpsertStewardProviderRequest{Model: &newModel}, time.Now()); err == nil {
		t.Fatal("UpsertProvider in read-only dir succeeded, want error")
	}

	if cfg, _, err := vRO.ResolveProvider("custom-ro"); err != nil || cfg.Model != customModel {
		t.Fatalf("UpsertProvider mutated in-memory model to %q (err=%v) despite persist error", cfg.Model, err)
	}

	if _, err := vRO.UpsertProvider("custom-new-fail", api.UpsertStewardProviderRequest{
		Label: "Should Not Exist", Kind: api.ProviderKindOpenAI, BaseURL: &customURL, Model: &newModel,
	}, time.Now()); err == nil {
		t.Fatal("UpsertProvider new in read-only dir succeeded, want error")
	}

	if _, _, err := vRO.ResolveProvider("custom-new-fail"); !errors.Is(err, provider.ErrProviderUnknown) {
		t.Fatalf("UpsertProvider left new provider in memory after persist error: err=%v", err)
	}

	if err := vRO.DeleteProvider("custom-ro"); err == nil {
		t.Fatal("DeleteProvider in read-only dir succeeded, want error")
	}

	if _, _, err := vRO.ResolveProvider("custom-ro"); err != nil {
		t.Fatalf("DeleteProvider removed provider from memory despite persist error: err=%v", err)
	}
}
