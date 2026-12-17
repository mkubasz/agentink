package config_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/config"
)

func TestConfig_ValidateAndLoggingOptions(t *testing.T) {
	t.Parallel()

	// Zero-value Config{} must remain valid for isolated tests.
	if err := (config.Config{}).Validate(); err != nil {
		t.Fatalf("zero Config.Validate() = %v, want nil", err)
	}

	envMap := map[string]string{
		config.EnvLogLevel:  "debug",
		config.EnvLogFormat: "json",
	}

	cfg, err := config.Resolve(t.TempDir(), "", func(k string) string { return envMap[k] })
	if err != nil {
		t.Fatalf("Resolve with valid log env: %v", err)
	}

	if cfg.LogLevel != slog.LevelDebug || cfg.LogFormat != config.LogFormatJSON {
		t.Fatalf("resolved log config = (%v, %q), want (DEBUG, json)", cfg.LogLevel, cfg.LogFormat)
	}

	var buf bytes.Buffer

	logger := config.NewLogger(&buf, cfg.LogLevel, cfg.LogFormat)
	logger.Debug("boot check", "ok", true)

	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("expected valid JSON log line, got %q (%v)", buf.String(), err)
	}

	if decoded["msg"] != "boot check" {
		t.Fatalf("unexpected log JSON: %+v", decoded)
	}

	// Invalid log level and invalid log format fail loudly at boot.
	if _, err := config.Resolve(t.TempDir(), "", func(k string) string {
		if k == config.EnvLogLevel {
			return "verbose"
		}

		return ""
	}); err == nil {
		t.Fatal("expected error for invalid AGENTINK_LOG_LEVEL")
	}

	bad := config.Config{
		LogFormat:         "xml",
		ObsidianBackup:    "maybe",
		MaxActiveMissions: -1,
		WebDir:            t.TempDir() + "/does-not-exist",
		Watch:             []config.WatchFolder{{Device: "", Path: "/tmp/x"}},
	}

	verr := bad.Validate()
	if verr == nil {
		t.Fatal("expected Validate() error on invalid Config")
	}

	msg := verr.Error()
	for _, want := range []string{"log format", "obsidian-backup", "max-active-missions", "web-dir", "watch[0]"} {
		if !strings.Contains(msg, want) {
			t.Errorf("Validate() error %q missing %q", msg, want)
		}
	}

	if err := (config.Config{WebDir: t.TempDir()}).Validate(); err != nil {
		t.Fatalf("existing WebDir should be valid, got %v", err)
	}
}
