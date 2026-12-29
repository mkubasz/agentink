package config_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/config"
)

const envXDGData = "XDG_DATA_HOME"

func TestResolve_PrecedenceAndDefaults(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		data, sock string
		env        map[string]string
		wantData   string
		wantSock   string
	}{
		"explicit wins": {
			data: "/d", sock: "/s.sock",
			env:      map[string]string{config.EnvData: "/e", config.EnvSocket: "/e.sock"},
			wantData: "/d", wantSock: "/s.sock",
		},
		"env over xdg": {
			env:      map[string]string{config.EnvData: "/e", envXDGData: "/x", "XDG_RUNTIME_DIR": "/run"},
			wantData: "/e", wantSock: "/run/agentink.sock",
		},
		"xdg defaults": {
			env:      map[string]string{envXDGData: "/x", "XDG_RUNTIME_DIR": "/run"},
			wantData: "/x/agentink", wantSock: "/run/agentink.sock",
		},
		"no runtime dir falls back to data dir": {
			env:      map[string]string{envXDGData: "/x"},
			wantData: "/x/agentink", wantSock: filepath.Join("/x/agentink", "agentink.sock"),
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cfg, err := config.Resolve(tc.data, tc.sock, func(k string) string { return tc.env[k] })
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}

			if cfg.DataDir != tc.wantData || cfg.SocketPath != tc.wantSock {
				t.Fatalf("got %+v, want data=%s sock=%s", cfg, tc.wantData, tc.wantSock)
			}

			if cfg.HTTPListen != "127.0.0.1:11975" {
				t.Fatalf("unexpected default address: %s", cfg.HTTPListen)
			}
		})
	}
}

func TestDefaultDataDirForOS(t *testing.T) {
	t.Parallel()

	emptyEnv := func(string) string { return "" }
	xdgEnv := func(k string) string {
		if k == envXDGData {
			return "/custom-xdg"
		}

		return ""
	}

	if got := config.DefaultDataDirForOS("darwin", "/Users/alice", emptyEnv); got != "/Users/alice/.agentink" {
		t.Fatalf("darwin default = %q, want /Users/alice/.agentink", got)
	}

	if got := config.DefaultDataDirForOS("linux", "/home/alice", emptyEnv); got != "/home/alice/.local/share/agentink" {
		t.Fatalf("linux default = %q, want /home/alice/.local/share/agentink", got)
	}

	if got := config.DefaultDataDirForOS("darwin", "/Users/alice", xdgEnv); got != "/custom-xdg/agentink" {
		t.Fatalf("darwin with XDG_DATA_HOME = %q, want /custom-xdg/agentink", got)
	}
}

func TestParseWatch_EntriesAndErrors(t *testing.T) {
	t.Parallel()

	got, err := config.ParseWatch(" boox=/sync/boox , manta=/sync/manta/ ")
	if err != nil {
		t.Fatalf("ParseWatch: %v", err)
	}

	want := []config.WatchFolder{{Device: "boox", Path: "/sync/boox"}, {Device: "manta", Path: "/sync/manta"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	if got, err := config.ParseWatch(""); err != nil || len(got) != 0 {
		t.Fatalf("empty spec: %+v, %v", got, err)
	}

	for _, bad := range []string{"boox", "=/sync", "boox="} {
		if _, err := config.ParseWatch(bad); err == nil {
			t.Errorf("ParseWatch(%q) accepted", bad)
		}
	}
}

func TestResolve_ReadsWatchFromEnv(t *testing.T) {
	t.Parallel()

	env := map[string]string{envXDGData: "/x", config.EnvWatch: "boox=/sync/boox"}

	cfg, err := config.Resolve("", "", func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if len(cfg.Watch) != 1 || cfg.Watch[0] != (config.WatchFolder{Device: "boox", Path: "/sync/boox"}) {
		t.Fatalf("Watch = %+v", cfg.Watch)
	}

	env[config.EnvWatch] = "nonsense"

	if _, err := config.Resolve("", "", func(k string) string { return env[k] }); err == nil {
		t.Fatal("bad $AGENTINK_WATCH accepted")
	}
}

func TestConfig_AgentLaunchDefaultsAndEnv(t *testing.T) {
	t.Parallel()

	// Zero-value Config{} must keep live agent launch strictly OFF.
	var zero config.Config
	if zero.EnableAgentLaunch {
		t.Fatal("zero Config must keep EnableAgentLaunch=false")
	}

	// Resolve defaults: EnableAgentLaunch=false, MaxActiveMissions=4.
	cfg, err := config.Resolve("/data", "/s.sock", func(string) string { return "" })
	if err != nil {
		t.Fatalf("Resolve default: %v", err)
	}

	if cfg.EnableAgentLaunch || cfg.MaxActiveMissions != 4 {
		t.Fatalf("defaults = (%v, %d), want (false, 4)", cfg.EnableAgentLaunch, cfg.MaxActiveMissions)
	}

	if cfg.ProfilesFile != "/data/instance/profiles.json" || cfg.SkillsFile != "/data/instance/skills.json" {
		t.Fatalf("default files = (%q, %q)", cfg.ProfilesFile, cfg.SkillsFile)
	}

	env := map[string]string{
		config.EnvEnableAgentLaunch: "true",
		config.EnvStewardOffline:    "1",
		config.EnvMaxActiveMissions: "6",
		config.EnvSkillDirs:         "/skills/a,/skills/b",
		config.EnvRexServer:         "studio",
	}

	cfg2, err := config.Resolve("/data", "/s.sock", func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("Resolve env: %v", err)
	}

	if !cfg2.EnableAgentLaunch || !cfg2.StewardOffline || cfg2.MaxActiveMissions != 6 || len(cfg2.SkillDirs) != 2 || cfg2.RexServer != "studio" {
		t.Fatalf("env resolved = %+v", cfg2)
	}
}

func TestResolve_MigrationSwitchesDefaultToOffAndOn(t *testing.T) {
	t.Parallel()

	get := func(env map[string]string) config.Config {
		cfg, err := config.Resolve(t.TempDir(), "", func(k string) string { return env[k] })
		if err != nil {
			t.Fatal(err)
		}

		return cfg
	}

	if cfg := get(nil); cfg.MigrateOnStart != "on" || cfg.AutoMigrate != "on" {
		t.Fatalf("defaults: migrate-on-start=%q auto-migrate=%q", cfg.MigrateOnStart, cfg.AutoMigrate)
	}

	cfg := get(map[string]string{config.EnvMigrateOnStart: " OFF ", config.EnvAutoMigrate: "Off"})
	if cfg.MigrateOnStart != defaultOff || cfg.AutoMigrate != defaultOff {
		t.Fatalf("from the environment: %q %q", cfg.MigrateOnStart, cfg.AutoMigrate)
	}
}

const defaultOff = "off"

func TestResolve_ProfileIdleAndDuckBudget(t *testing.T) {
	t.Parallel()

	get := func(env map[string]string) (config.Config, error) {
		return config.Resolve(t.TempDir(), "", func(k string) string { return env[k] })
	}

	cfg, err := get(nil)
	if err != nil || cfg.ProfileIdle != 15*time.Minute || cfg.DuckMemoryLimit != "512MB" || cfg.DuckThreads != 2 {
		t.Fatalf("defaults: %+v, %v", cfg, err)
	}

	cfg, err = get(map[string]string{config.EnvProfileIdle: "5m", config.EnvDuckMemoryLimit: "1GiB", config.EnvDuckThreads: "4"})
	if err != nil || cfg.ProfileIdle != 5*time.Minute || cfg.DuckMemoryLimit != "1GiB" || cfg.DuckThreads != 4 {
		t.Fatalf("from the environment: %+v, %v", cfg, err)
	}

	if cfg, err = get(map[string]string{config.EnvProfileIdle: defaultOff}); err != nil || cfg.ProfileIdle != 0 {
		t.Fatalf("off: %v, %v", cfg.ProfileIdle, err)
	}

	for _, env := range []map[string]string{
		{config.EnvProfileIdle: "soon"},
		{config.EnvProfileIdle: "-1m"},
		{config.EnvDuckThreads: "0"},
		{config.EnvDuckMemoryLimit: "1GB'; --"},
	} {
		if _, err := get(env); err == nil {
			t.Errorf("%v was accepted", env)
		}
	}
}
