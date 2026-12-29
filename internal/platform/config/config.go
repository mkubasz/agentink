// Package config resolves where the hub keeps its data and listens, from
// flags, environment and XDG defaults (ADR 0002, ADR 0005).
package config

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Env names the environment variables the hub and the CLI read.
const (
	EnvData              = "AGENTINK_DATA"
	EnvSocket            = "AGENTINK_SOCKET"
	EnvTypst             = "AGENTINK_TYPST"
	EnvDevice            = "AGENTINK_DEVICE"
	EnvWebDAV            = "AGENTINK_WEBDAV"
	EnvWatch             = "AGENTINK_WATCH"
	EnvHTTP              = "AGENTINK_HTTP"
	EnvHTTPAllowAny      = "AGENTINK_HTTP_ALLOW_ANY"
	EnvHTTPAllowedHosts  = "AGENTINK_HTTP_ALLOWED_HOSTS"
	EnvHTTPTrustProxy    = "AGENTINK_HTTP_TRUST_PROXY"
	EnvHostListen        = "AGENTINK_HOST_LISTEN"
	EnvRender            = "AGENTINK_RENDER"
	EnvObsidianBackup    = "AGENTINK_OBSIDIAN_BACKUP"
	EnvSessionBridge     = "AGENTINK_SESSION_BRIDGE"
	EnvMigrateOnStart    = "AGENTINK_MIGRATE_ON_START"
	EnvAutoMigrate       = "AGENTINK_AUTO_MIGRATE"
	EnvMigrateBackupDir  = "AGENTINK_MIGRATE_BACKUP_DIR"
	EnvProfileIdle       = "AGENTINK_PROFILE_IDLE"
	EnvDuckMemoryLimit   = "AGENTINK_DUCKDB_MEMORY_LIMIT"
	EnvDuckThreads       = "AGENTINK_DUCKDB_THREADS"
	EnvObsidianVault     = "AGENTINK_OBSIDIAN_VAULT"
	EnvObsidianBin       = "AGENTINK_OBSIDIAN_BIN"
	EnvRex               = "AGENTINK_REX"
	EnvRexServer         = "AGENTINK_REX_SERVER"
	EnvEnableAgentLaunch = "AGENTINK_ENABLE_AGENT_LAUNCH"
	EnvMaxActiveMissions = "AGENTINK_MAX_ACTIVE_MISSIONS"
	EnvProfilesFile      = "AGENTINK_PROFILES_FILE"
	EnvSkillsFile        = "AGENTINK_SKILLS_FILE"
	EnvSkillDirs         = "AGENTINK_SKILL_DIRS"
	EnvLogLevel          = "AGENTINK_LOG_LEVEL"
	EnvLogFormat         = "AGENTINK_LOG_FORMAT"
	EnvInkBin            = "AGENTINK_BIN"
	EnvWebSocket         = "AGENTINK_WEB_SOCKET"
	EnvStewardOffline    = "AGENTINK_STEWARD_OFFLINE"
	EnvRemoteListen      = "AGENTINK_REMOTE_LISTEN"
	EnvRemoteTLSCert     = "AGENTINK_REMOTE_TLS_CERT"
	EnvRemoteTLSKey      = "AGENTINK_REMOTE_TLS_KEY"
	EnvRemoteTLSProxy    = "AGENTINK_REMOTE_TLS_PROXY"
)

// Feature toggles and defaults.
const (
	WebDAVOff                = "off"
	HTTPOff                  = "off"
	RenderOff                = "off"
	LogFormatText            = "text"
	LogFormatJSON            = "json"
	DefaultProfileIdle       = 15 * time.Minute
	DefaultDuckMemoryLimit   = "512MB"
	DefaultDuckThreads       = 2
	DefaultHTTPListen        = "127.0.0.1:11975"
	DefaultMaxActiveMissions = 4
)

// Config is what agentinkd needs to start and what ink needs to find it.
type Config struct {
	// DataDir holds projects/<slug>/events.jsonl and pages (ADR 0002).
	DataDir string
	// SocketPath is the Unix socket agentinkd listens on and agentink-cli talks to.
	SocketPath string
	// TypstBin is the typst binary (default: `typst` on PATH); empty means "look it up".
	TypstBin string
	// Device is the default device profile pages are rendered for (ADR 0006).
	Device string
	// RenderOff disables Typst page rendering (for browser-first dogfooding).
	RenderOff bool
	// HTTPListen is host:port for the local browser panel & HTTP API ("off" disables).
	HTTPListen string
	// HTTPAllowAny lets the HTTP listener bind outside loopback (development only).
	HTTPAllowAny bool
	// HTTPAllowedHosts are extra Host/Origin names the panel accepts besides loopback
	// (for a reverse proxy such as Traefik); lower-case, may carry a port.
	HTTPAllowedHosts []string
	// HTTPTrustProxy asserts an authenticating reverse proxy fronts the listener, so
	// the loopback-peer and allow-any refusals of LocalLaunchGuard no longer apply
	// (ADR 0027). Requires HTTPAllowedHosts and HTTPAllowAny.
	HTTPTrustProxy bool
	// HostListen is the port for registered machines (ADR 0022), on loopback only;
	// empty or "off" means no port.
	HostListen string
	// RemoteListen is host:port of the authenticated remote listener for tablets and other
	// shells (INK-55, ADR 0068); empty or "off" means none. It serves only the restricted route
	// set and needs a bearer token of a client device on every request, loopback included.
	RemoteListen string
	// RemoteTLSCert and RemoteTLSKey are absolute paths of the PEM files with which the hub
	// itself serves TLS on the remote listener.
	RemoteTLSCert string
	RemoteTLSKey  string
	// RemoteTLSProxy declares that an ingress or `tailscale serve` terminates TLS in front of
	// the remote listener. Off loopback, the hub starts only with this or a certificate.
	RemoteTLSProxy bool
	// WebSocketPath is the private Unix socket (mode 0600) on which agentinkd serves the
	// restricted API to its desktop shell (INK-54, ADR 0057); empty means no such socket.
	WebSocketPath string
	// SessionBridge controls whether a question confirmed by any source is announced on the
	// session channel as answer_recorded ("on" or "off"; empty inside app.New means off so
	// zero-value test configs never start the worker; the environment default is "on").
	SessionBridge string
	// MigrateOnStart makes the hub check the layout of its data directory at start ("on" or "off";
	// the default is "on" since INK-69 H4; an empty value, as in a zero-value test config, is off).
	// With it off the hub never looks at the layout and never migrates.
	MigrateOnStart string
	// AutoMigrate says what the hub does on the old layout when MigrateOnStart is on: "on" migrates
	// it (backup first), "off" refuses to start and names `agentink-cli instance migrate`
	// (INK-69, section D, point 3; the default is "on").
	AutoMigrate string
	// ProfileIdle is how long a profile runtime with no request, stream, socket or active mission
	// stays open before the hub closes it (INK-69 H3, Q6 = A: 15 minutes). Zero means never.
	ProfileIdle time.Duration
	// DuckMemoryLimit and DuckThreads bound every open DuckDB index (one per profile); empty and
	// zero keep DuckDB's defaults, which is what a zero-value Config in a test gets.
	DuckMemoryLimit string
	DuckThreads     int
	// MigrateBackupDir is the directory that holds the pre-migration backups (one subdirectory
	// per run); empty means "<data>.backup" beside the data directory. It may not be inside DataDir.
	MigrateBackupDir string
	// ObsidianBackup controls best-effort Obsidian CLI backup ("on" or "off";
	// empty inside app.New means off so zero-value test configs stay isolated).
	ObsidianBackup string
	// ObsidianVault is the Obsidian vault name for backups (default "Manager").
	ObsidianVault string
	// ObsidianBin overrides the obsidian CLI binary path.
	ObsidianBin string
	// RexBin controls Rex wake-up delivery ("auto", "off", or binary path;
	// empty inside app.New means off so zero-value test configs stay isolated).
	RexBin string
	// RexServer optionally targets a named Rex Server (--server).
	RexServer string
	// EnableAgentLaunch opts in to live agent mission dispatch (default false).
	EnableAgentLaunch bool
	// StewardOffline disables host CLI probing in Steward's vault and keeps
	// Orders/Knowledge evaluation in deterministic offline heuristic mode.
	StewardOffline bool
	// InkBin is the `agentink-cli` binary agent hooks run (ADR 0016); empty means the
	// `agentink-cli` beside agentinkd, then `agentink-cli` on PATH.
	InkBin string
	// MaxActiveMissions caps concurrent active missions (default 4).
	MaxActiveMissions int
	// ProfilesFile points to <data>/profiles.json (operator-allowlisted CLIs).
	ProfilesFile string
	// SkillsFile points to <data>/skills.json (operator skill/doc rules).
	SkillsFile string
	// SkillDirs lists operator-approved roots outside repo directories for skills.
	SkillDirs []string
	// WebDAVListen is host:port for the readers' share; an empty host means
	// the Tailscale interface; "off" disables it (brief §6.3).
	WebDAVListen string
	// WebDAVAllowAny lets the share bind outside Tailscale and loopback
	// (development only; brief §7 forbids it in use).
	WebDAVAllowAny bool
	// WebDAVURL is what the owner types into a reader (for `agentink-cli device add`);
	// empty means "derive from the listen address".
	WebDAVURL string
	// Watch lists synced folders the hub polls for ink that did not come over
	// WebDAV (a Boox returning the annotated PDF through Syncthing, brief §6.3).
	Watch []WatchFolder
	// LogLevel controls agentinkd structured logging verbosity (default slog.LevelInfo).
	LogLevel slog.Level
	// LogFormat selects "text" (default) or "json" for structured slog output.
	LogFormat string
}

// WatchFolder is one synced folder and the device credited with what
// appears in it.
type WatchFolder struct {
	Device string
	// Path holds Ink/<project>/… .
	Path string
}

// ParseWatch reads `device=path` entries separated by commas, as $AGENTINK_WATCH
// and each --watch flag give them.
func ParseWatch(spec string) ([]WatchFolder, error) {
	var out []WatchFolder

	for entry := range strings.SplitSeq(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}

		device, path, ok := strings.Cut(entry, "=")
		if !ok || strings.TrimSpace(device) == "" || strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("config: watch entry %q: want device=path", entry)
		}

		out = append(out, WatchFolder{Device: strings.TrimSpace(device), Path: filepath.Clean(strings.TrimSpace(path))})
	}

	return out, nil
}

// Resolve fills Config from explicit values, then the environment, then
// XDG defaults. Empty explicit values mean "not given".
func Resolve(dataDir, socketPath string, getenv func(string) string) (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, fmt.Errorf("config: home directory: %w", err)
	}

	cfg := Config{
		DataDir:           first(dataDir, getenv(EnvData)),
		SocketPath:        first(socketPath, getenv(EnvSocket)),
		TypstBin:          getenv(EnvTypst),
		Device:            getenv(EnvDevice),
		RenderOff:         strings.EqualFold(strings.TrimSpace(getenv(EnvRender)), RenderOff),
		HTTPListen:        first(getenv(EnvHTTP), DefaultHTTPListen),
		HTTPAllowAny:      parseBoolToggle(getenv(EnvHTTPAllowAny)),
		HTTPAllowedHosts:  ParseHosts(getenv(EnvHTTPAllowedHosts)),
		HTTPTrustProxy:    parseBoolToggle(getenv(EnvHTTPTrustProxy)),
		HostListen:        strings.TrimSpace(getenv(EnvHostListen)),
		WebSocketPath:     strings.TrimSpace(getenv(EnvWebSocket)),
		RemoteListen:      strings.TrimSpace(getenv(EnvRemoteListen)),
		RemoteTLSCert:     strings.TrimSpace(getenv(EnvRemoteTLSCert)),
		RemoteTLSKey:      strings.TrimSpace(getenv(EnvRemoteTLSKey)),
		RemoteTLSProxy:    parseBoolToggle(getenv(EnvRemoteTLSProxy)),
		SessionBridge:     first(getenv(EnvSessionBridge), "on"),
		MigrateOnStart:    strings.ToLower(first(strings.TrimSpace(getenv(EnvMigrateOnStart)), "on")),
		MigrateBackupDir:  strings.TrimSpace(getenv(EnvMigrateBackupDir)),
		ProfileIdle:       DefaultProfileIdle,
		DuckMemoryLimit:   first(strings.TrimSpace(getenv(EnvDuckMemoryLimit)), DefaultDuckMemoryLimit),
		DuckThreads:       DefaultDuckThreads,
		AutoMigrate:       strings.ToLower(first(strings.TrimSpace(getenv(EnvAutoMigrate)), "on")),
		ObsidianBackup:    first(getenv(EnvObsidianBackup), "on"),
		ObsidianVault:     first(getenv(EnvObsidianVault), "Manager"),
		ObsidianBin:       getenv(EnvObsidianBin),
		RexBin:            first(getenv(EnvRex), "auto"),
		RexServer:         strings.TrimSpace(getenv(EnvRexServer)),
		EnableAgentLaunch: parseBoolToggle(getenv(EnvEnableAgentLaunch)),
		StewardOffline:    parseBoolToggle(getenv(EnvStewardOffline)),
		InkBin:            strings.TrimSpace(getenv(EnvInkBin)),
		MaxActiveMissions: DefaultMaxActiveMissions,
		ProfilesFile:      strings.TrimSpace(getenv(EnvProfilesFile)),
		SkillsFile:        strings.TrimSpace(getenv(EnvSkillsFile)),
		SkillDirs:         ParseSkillDirs(getenv(EnvSkillDirs)),
		WebDAVListen:      first(getenv(EnvWebDAV), ":8080"),
		LogLevel:          slog.LevelInfo,
		LogFormat:         strings.ToLower(strings.TrimSpace(first(getenv(EnvLogFormat), LogFormatText))),
	}

	if rawLevel := strings.TrimSpace(getenv(EnvLogLevel)); rawLevel != "" {
		lvl, err := ParseLogLevel(rawLevel)
		if err != nil {
			return Config{}, err
		}

		cfg.LogLevel = lvl
	}

	if rawMax := strings.TrimSpace(getenv(EnvMaxActiveMissions)); rawMax != "" {
		n, err := strconv.Atoi(rawMax)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("config: invalid %s %q: want positive integer", EnvMaxActiveMissions, rawMax)
		}

		cfg.MaxActiveMissions = n
	}

	if err := applyDurations(&cfg, getenv); err != nil {
		return Config{}, err
	}

	watch, err := ParseWatch(getenv(EnvWatch))
	if err != nil {
		return Config{}, err
	}

	cfg.Watch = watch
	applyPathDefaults(&cfg, home, getenv)

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// applyDurations reads the profile idle time and the DuckDB thread count.
func applyDurations(cfg *Config, getenv func(string) string) error {
	if raw := strings.TrimSpace(getenv(EnvProfileIdle)); raw != "" {
		if strings.EqualFold(raw, "off") {
			cfg.ProfileIdle = 0
		} else {
			d, err := time.ParseDuration(raw)
			if err != nil || d < 0 {
				return fmt.Errorf("config: invalid %s %q: want a duration such as 15m, 0 or off", EnvProfileIdle, raw)
			}

			cfg.ProfileIdle = d
		}
	}

	if raw := strings.TrimSpace(getenv(EnvDuckThreads)); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return fmt.Errorf("config: invalid %s %q: want a positive integer", EnvDuckThreads, raw)
		}

		cfg.DuckThreads = n
	}

	return nil
}

// DefaultDataDirForOS resolves the default data directory for goos and home when
// neither --data nor AGENTINK_DATA is set. Explicit XDG_DATA_HOME always wins;
// otherwise macOS uses ~/.agentink and other Unix hosts use ~/.local/share/agentink.
func DefaultDataDirForOS(goos, home string, getenv func(string) string) string {
	if xdg := getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "agentink")
	}

	if goos == "darwin" {
		return filepath.Join(home, ".agentink")
	}

	return filepath.Join(home, ".local", "share", "agentink")
}

func applyPathDefaults(cfg *Config, home string, getenv func(string) string) {
	if cfg.DataDir == "" {
		cfg.DataDir = DefaultDataDirForOS(runtime.GOOS, home, getenv)
	}

	if cfg.ProfilesFile == "" {
		cfg.ProfilesFile = filepath.Join(tenancy.InstanceDir(cfg.DataDir), "profiles.json")
	}

	if cfg.SkillsFile == "" {
		cfg.SkillsFile = filepath.Join(tenancy.InstanceDir(cfg.DataDir), "skills.json")
	}

	if cfg.SocketPath == "" {
		rt := getenv("XDG_RUNTIME_DIR")
		if rt == "" {
			rt = cfg.DataDir
		}

		cfg.SocketPath = filepath.Join(rt, "agentink.sock")
	}
}

// ParseHosts splits a comma-separated host list into trimmed, lower-case names.
func ParseHosts(spec string) []string {
	var out []string

	for _, h := range strings.Split(spec, ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			out = append(out, h)
		}
	}

	return out
}

// ParseSkillDirs splits comma- or path-list-separated skill root directories.
func ParseSkillDirs(spec string) []string {
	if strings.TrimSpace(spec) == "" {
		return nil
	}

	var out []string

	for part := range strings.SplitSeq(spec, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, filepath.Clean(p))
		}
	}

	return out
}

func parseBoolToggle(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "on", "true", "1", "yes":
		return true
	default:
		return false
	}
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}

	return ""
}
