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
		SessionBridge:     "sometimes",
		MigrateOnStart:    "maybe",
		AutoMigrate:       "perhaps",
		MaxActiveMissions: -1,
		WebSocketPath:     "relative/web.sock",
		Watch:             []config.WatchFolder{{Device: "", Path: "/tmp/x"}},
	}

	verr := bad.Validate()
	if verr == nil {
		t.Fatal("expected Validate() error on invalid Config")
	}

	msg := verr.Error()
	for _, want := range []string{"log format", "obsidian-backup", "session-bridge", "migrate-on-start", "auto-migrate", "max-active-missions", "web-socket", "watch[0]"} {
		if !strings.Contains(msg, want) {
			t.Errorf("Validate() error %q missing %q", msg, want)
		}
	}

	if err := (config.Config{WebSocketPath: t.TempDir() + "/web.sock"}).Validate(); err != nil {
		t.Fatalf("an absolute web-socket should be valid, got %v", err)
	}
}

func TestConfig_TrustedProxyNeedsHostsAndAllowAny(t *testing.T) {
	t.Parallel()

	const hostA = "a.example"

	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	cases := []struct {
		name    string
		env     map[string]string
		wantErr bool
		hosts   []string
	}{
		{"trust without hosts", map[string]string{config.EnvHTTPTrustProxy: "on"}, true, nil},
		{"trust with hosts but loopback-only listener", map[string]string{config.EnvHTTPTrustProxy: "on", config.EnvHTTPAllowedHosts: hostA}, true, nil},
		{"trust with hosts and allow-any", map[string]string{config.EnvHTTPTrustProxy: "on", config.EnvHTTPAllowedHosts: hostA + ", B.example:8443", config.EnvHTTPAllowAny: "on"}, false, []string{hostA, "b.example:8443"}},
		{"hosts alone are fine", map[string]string{config.EnvHTTPAllowedHosts: hostA}, false, []string{hostA}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg, err := config.Resolve(t.TempDir(), "", env(tc.env))
			if (err != nil) != tc.wantErr {
				t.Fatalf("Resolve error = %v, wantErr %v", err, tc.wantErr)
			}

			if err == nil && strings.Join(cfg.HTTPAllowedHosts, ",") != strings.Join(tc.hosts, ",") {
				t.Fatalf("HTTPAllowedHosts = %v, want %v", cfg.HTTPAllowedHosts, tc.hosts)
			}
		})
	}
}

func TestValidateRefusesABackupDirInsideTheDataDirectory(t *testing.T) {
	t.Parallel()

	for dir, bad := range map[string]bool{"/d": true, "/d/backups": true, "/d.backup": false, "/other": false, "": false} {
		err := config.Config{DataDir: "/d", MigrateBackupDir: dir}.Validate()
		if (err != nil) != bad {
			t.Errorf("backup dir %q: err = %v, want error %v", dir, err, bad)
		}
	}
}
