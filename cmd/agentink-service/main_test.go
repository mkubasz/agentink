package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/config"
)

func TestRun_NonLoopbackHTTPListenFailsSynchronouslyWithoutHanging(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	sock := filepath.Join(tmp, "agentink-service.sock")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var stdout, stderr bytes.Buffer

	const toggleOff = "off"

	start := time.Now()
	code := run(ctx, []string{
		"--data", tmp,
		"--socket", sock,
		"--http-listen", "0.0.0.0:8090",
		"--webdav-listen", toggleOff,
		"--render", toggleOff,
		"--obsidian-backup", toggleOff,
		"--rex-bin", toggleOff,
	}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (stderr=%s)", code, stderr.String())
	}

	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("run took %v, want immediate failure", elapsed)
	}
}

func TestMain_LaunchFlagsPreserveEnvWhenOmittedViaFsVisit(t *testing.T) {
	t.Parallel()

	f, err := parseFlags([]string{"--data", "/tmp/d"}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseFlags: %v", err)
	}

	cfg := config.Config{
		EnableAgentLaunch: true,
		StewardOffline:    true,
		MaxActiveMissions: 7,
	}

	applyFlags(&cfg, f)

	if !cfg.EnableAgentLaunch || !cfg.StewardOffline || cfg.MaxActiveMissions != 7 {
		t.Fatalf("omitted flags clobbered env config: EnableAgentLaunch=%v StewardOffline=%v MaxActiveMissions=%d", cfg.EnableAgentLaunch, cfg.StewardOffline, cfg.MaxActiveMissions)
	}

	fOff, err := parseFlags([]string{"--enable-agent-launch=false", "--steward-offline=false", "--max-active-missions=2", "--skill-dir", "/s1", "--skill-dir", "/s2"}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseFlags explicit: %v", err)
	}

	applyFlags(&cfg, fOff)

	if cfg.EnableAgentLaunch || cfg.StewardOffline || cfg.MaxActiveMissions != 2 || len(cfg.SkillDirs) != 2 {
		t.Fatalf("explicit flags not applied: %+v", cfg)
	}

	var stderr bytes.Buffer

	code := run(context.Background(), []string{"--max-active-missions=0"}, &bytes.Buffer{}, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "--max-active-missions") {
		t.Fatalf("non-positive --max-active-missions: code=%d stderr=%q", code, stderr.String())
	}
}
