// Command agentinkd is the AgentInk hub daemon: the only writer of the event logs,
// the owner of every projection, the local API `agentink-cli` talks to (ADR 0005).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/hubstart"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/filelock"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/webdav"
)

// Version is stamped by the justfile's ldflags.
var Version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)

	stop()
	os.Exit(code)
}

type daemonFlags struct {
	dataDir           string
	socket            string
	verbose           bool
	logLevel          string
	logFormat         string
	httpListen        string
	httpAllowAny      bool
	hostListen        string
	httpAllowedHosts  string
	httpTrustProxy    bool
	webSocket         string
	remoteListen      string
	remoteTLSCert     string
	remoteTLSKey      string
	remoteTLSProxy    bool
	render            string
	obsidianBackup    string
	migrateOnStart    string
	autoMigrate       string
	migrateBackupDir  string
	profileIdle       time.Duration
	profileIdleSet    bool
	obsidianVault     string
	obsidianBin       string
	rexBin            string
	rexServer         string
	enableAgentLaunch bool
	stewardOffline    bool
	maxActiveMissions int
	profilesFile      string
	skillsFile        string
	skillDirs         stringListFlag
	davListen         string
	davAny            bool
	davURL            string
	watch             watchFlag
	set               map[string]bool
}

func parseFlags(args []string, stderr io.Writer) (daemonFlags, error) {
	f := daemonFlags{set: map[string]bool{}}

	fs := flag.NewFlagSet("agentinkd", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&f.dataDir, "data", "", "data directory (default $"+config.EnvData+", $XDG_DATA_HOME/agentink, ~/.agentink on macOS, or ~/.local/share/agentink)")
	fs.StringVar(&f.socket, "socket", "", "Unix socket to listen on (default $"+config.EnvSocket+", $XDG_RUNTIME_DIR/agentink.sock, or <data>/agentink.sock)")
	fs.BoolVar(&f.verbose, "v", false, "debug logging (shorthand for --log-level debug)")
	fs.StringVar(&f.logLevel, "log-level", "", "structured log level: debug, info, warn, error (default $"+config.EnvLogLevel+" or info)")
	fs.StringVar(&f.logFormat, "log-format", "", "structured log format: text or json (default $"+config.EnvLogFormat+" or text)")
	fs.StringVar(&f.httpListen, "http-listen", "", "loopback host:port for the browser panel & API (default $"+config.EnvHTTP+" or "+config.DefaultHTTPListen+"; off to disable)")
	fs.BoolVar(&f.httpAllowAny, "http-allow-any", false, "let the HTTP listener bind outside loopback (development only)")
	fs.StringVar(&f.hostListen, "host-listen", "", "loopback host:port for registered machines, reached through an SSH tunnel (default $"+config.EnvHostListen+" or off)")
	fs.StringVar(&f.httpAllowedHosts, "http-allowed-hosts", "", "comma-separated extra Host names the panel accepts behind a reverse proxy (default $"+config.EnvHTTPAllowedHosts+")")
	fs.BoolVar(&f.httpTrustProxy, "http-trust-proxy", false, "an authenticating reverse proxy fronts the panel: lift the mission/file endpoint refusal of --http-allow-any (default $"+config.EnvHTTPTrustProxy+" or false; needs --http-allowed-hosts and --http-allow-any)")
	fs.StringVar(&f.webSocket, "web-socket", "", "absolute path of the private Unix socket that serves the restricted API to the desktop shell (default $"+config.EnvWebSocket+"; empty = none)")
	fs.StringVar(&f.remoteListen, "remote-listen", "", "host:port of the authenticated remote listener for tablets and shells; every request needs a client device token; off loopback it also needs TLS and a client token (default $"+config.EnvRemoteListen+" or off)")
	fs.StringVar(&f.remoteTLSCert, "remote-tls-cert", "", "absolute path of the PEM certificate with which the hub serves TLS on the remote listener (default $"+config.EnvRemoteTLSCert+")")
	fs.StringVar(&f.remoteTLSKey, "remote-tls-key", "", "absolute path of the PEM key of --remote-tls-cert (default $"+config.EnvRemoteTLSKey+")")
	fs.BoolVar(&f.remoteTLSProxy, "remote-tls-proxy", false, "an ingress or `tailscale serve` terminates TLS in front of the remote listener (default $"+config.EnvRemoteTLSProxy+" or false)")
	fs.StringVar(&f.render, "render", "", "Typst PDF rendering: on or off (default $"+config.EnvRender+" or on)")
	fs.StringVar(&f.migrateOnStart, "migrate-on-start", "", "check the data directory layout at start: on or off (default $"+config.EnvMigrateOnStart+" or on, INK-69 H4)")
	fs.StringVar(&f.autoMigrate, "auto-migrate", "", "with --migrate-on-start on: migrate the old layout (on) or refuse to start and name agentink-cli instance migrate (off) (default $"+config.EnvAutoMigrate+" or on)")
	fs.StringVar(&f.migrateBackupDir, "migrate-backup-dir", "", "directory for the pre-migration backups (default $"+config.EnvMigrateBackupDir+" or <data>.backup beside the data directory; never inside it)")
	fs.Func("profile-idle", "close a profile runtime nothing has used for this long, e.g. 15m; 0 or off never (default $"+config.EnvProfileIdle+" or 15m)", func(raw string) error {
		d, err := parseIdle(raw)
		f.profileIdle, f.profileIdleSet = d, err == nil

		return err
	})
	fs.StringVar(&f.obsidianBackup, "obsidian-backup", "", "best-effort Obsidian CLI backup: on or off (default $"+config.EnvObsidianBackup+" or on)")
	fs.StringVar(&f.obsidianVault, "obsidian-vault", "", "Obsidian vault name for backups (default $"+config.EnvObsidianVault+" or Manager)")
	fs.StringVar(&f.obsidianBin, "obsidian-bin", "", "override obsidian CLI binary path (default $"+config.EnvObsidianBin+")")
	fs.StringVar(&f.rexBin, "rex-bin", "", "Rex CLI for answer wake-up & mission dispatch: auto, off, or binary path (default $"+config.EnvRex+" or auto)")
	fs.StringVar(&f.rexServer, "rex-server", "", "optional Rex server label/address (default $"+config.EnvRexServer+")")
	fs.BoolVar(&f.enableAgentLaunch, "enable-agent-launch", false, "opt in to live agent mission dispatch from Garrison & CLI (default $"+config.EnvEnableAgentLaunch+" or false)")
	fs.BoolVar(&f.stewardOffline, "steward-offline", false, "skip host CLI probing in Steward vault and run Orders/Knowledge in offline heuristic mode (default $"+config.EnvStewardOffline+" or false)")
	fs.IntVar(&f.maxActiveMissions, "max-active-missions", config.DefaultMaxActiveMissions, "max concurrent active missions (default $"+config.EnvMaxActiveMissions+" or 4)")
	fs.StringVar(&f.profilesFile, "profiles-file", "", "allowlisted CLI profiles JSON file (default $"+config.EnvProfilesFile+" or <data>/profiles.json)")
	fs.StringVar(&f.skillsFile, "skills-file", "", "skill/doc rules JSON file (default $"+config.EnvSkillsFile+" or <data>/skills.json)")
	fs.Var(&f.skillDirs, "skill-dir", "operator-approved external skill root directory (repeatable; also $"+config.EnvSkillDirs+")")
	fs.StringVar(&f.davListen, "webdav-listen", "", "host:port of the readers' share (default $"+config.EnvWebDAV+" or the Tailscale interface, port 8080; off to disable)")
	fs.BoolVar(&f.davAny, "webdav-allow-any", false, "let the share bind outside Tailscale and loopback (development only)")
	fs.StringVar(&f.davURL, "webdav-url", "", "the address readers type in, when a proxy such as `tailscale serve` fronts the share")
	fs.Var(&f.watch, "watch", "device=path of a synced folder to poll for agentink-cli (repeatable; also $"+config.EnvWatch+")")

	if err := fs.Parse(args); err != nil {
		return f, err
	}

	fs.Visit(func(fl *flag.Flag) {
		f.set[fl.Name] = true
	})

	if f.set["max-active-missions"] && f.maxActiveMissions <= 0 {
		err := errors.New("agentinkd: --max-active-missions must be a positive integer")
		_, _ = fmt.Fprintln(stderr, err)

		return f, err
	}

	if f.logLevel != "" {
		if _, err := config.ParseLogLevel(f.logLevel); err != nil {
			_, _ = fmt.Fprintln(stderr, err)

			return f, err
		}
	}

	return f, nil
}

// parseIdle reads --profile-idle: a duration, or 0 and off for never.
func parseIdle(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if strings.EqualFold(raw, "off") {
		return 0, nil
	}

	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid duration %q: want 15m, 0 or off", raw)
	}

	return d, nil
}

// applyLayoutFlags applies the flags about the data layout and the profile runtimes.
func applyLayoutFlags(cfg *config.Config, f daemonFlags) {
	if f.migrateOnStart != "" {
		cfg.MigrateOnStart = strings.ToLower(strings.TrimSpace(f.migrateOnStart))
	}

	if f.profileIdleSet {
		cfg.ProfileIdle = f.profileIdle
	}

	if f.migrateBackupDir != "" {
		cfg.MigrateBackupDir = strings.TrimSpace(f.migrateBackupDir)
	}

	if f.autoMigrate != "" {
		cfg.AutoMigrate = strings.ToLower(strings.TrimSpace(f.autoMigrate))
	}
}

func applyFlags(cfg *config.Config, f daemonFlags) {
	applyListenFlags(cfg, f)

	if f.webSocket != "" {
		cfg.WebSocketPath = strings.TrimSpace(f.webSocket)
	}

	if f.render != "" {
		cfg.RenderOff = strings.EqualFold(strings.TrimSpace(f.render), config.RenderOff)
	}

	applyLayoutFlags(cfg, f)

	if f.obsidianBackup != "" {
		cfg.ObsidianBackup = strings.ToLower(strings.TrimSpace(f.obsidianBackup))
	}

	if f.obsidianVault != "" {
		cfg.ObsidianVault = f.obsidianVault
	}

	if f.obsidianBin != "" {
		cfg.ObsidianBin = f.obsidianBin
	}

	if f.logLevel != "" {
		if lvl, err := config.ParseLogLevel(f.logLevel); err == nil {
			cfg.LogLevel = lvl
		}
	} else if f.verbose {
		cfg.LogLevel = slog.LevelDebug
	}

	if f.logFormat != "" {
		cfg.LogFormat = strings.ToLower(strings.TrimSpace(f.logFormat))
	}

	applyMissionAndShareFlags(cfg, f)
}

func applyListenFlags(cfg *config.Config, f daemonFlags) {
	if f.httpListen != "" {
		cfg.HTTPListen = f.httpListen
	}

	if f.set["http-allow-any"] {
		cfg.HTTPAllowAny = f.httpAllowAny
	}

	if f.hostListen != "" {
		cfg.HostListen = strings.TrimSpace(f.hostListen)
	}

	if f.remoteListen != "" {
		cfg.RemoteListen = strings.TrimSpace(f.remoteListen)
	}

	if f.remoteTLSCert != "" {
		cfg.RemoteTLSCert = strings.TrimSpace(f.remoteTLSCert)
	}

	if f.remoteTLSKey != "" {
		cfg.RemoteTLSKey = strings.TrimSpace(f.remoteTLSKey)
	}

	if f.set["remote-tls-proxy"] {
		cfg.RemoteTLSProxy = f.remoteTLSProxy
	}

	if f.httpAllowedHosts != "" {
		cfg.HTTPAllowedHosts = config.ParseHosts(f.httpAllowedHosts)
	}

	if f.set["http-trust-proxy"] {
		cfg.HTTPTrustProxy = f.httpTrustProxy
	}
}

func applyMissionAndShareFlags(cfg *config.Config, f daemonFlags) {
	if f.rexBin != "" {
		cfg.RexBin = strings.TrimSpace(f.rexBin)
	}

	if f.rexServer != "" {
		cfg.RexServer = strings.TrimSpace(f.rexServer)
	}

	if f.set["enable-agent-launch"] {
		cfg.EnableAgentLaunch = f.enableAgentLaunch
	}

	if f.set["steward-offline"] {
		cfg.StewardOffline = f.stewardOffline
	}

	if f.set["max-active-missions"] && f.maxActiveMissions > 0 {
		cfg.MaxActiveMissions = f.maxActiveMissions
	}

	if f.profilesFile != "" {
		cfg.ProfilesFile = f.profilesFile
	}

	if f.skillsFile != "" {
		cfg.SkillsFile = f.skillsFile
	}

	cfg.SkillDirs = append(cfg.SkillDirs, f.skillDirs...)

	if f.davListen != "" {
		cfg.WebDAVListen = f.davListen
	}

	if f.set["webdav-allow-any"] {
		cfg.WebDAVAllowAny = f.davAny
	}

	if f.davURL != "" {
		cfg.WebDAVURL = f.davURL
	}

	cfg.Watch = append(cfg.Watch, f.watch...)
}

type boundListener struct {
	name    string
	ln      net.Listener
	handler http.Handler
	host    *grpcapi.Server // set instead of handler on the machines' port
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	f, err := parseFlags(args, stderr)
	if err != nil {
		return 2
	}

	cfg, err := config.Resolve(f.dataDir, f.socket, os.Getenv)
	if err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}

	applyFlags(&cfg, f)

	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}

	lock, err := lockData(cfg.DataDir)
	if err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}
	defer lock.Close() //nolint:errcheck // only a lock

	logger := config.NewLogger(stderr, cfg.LogLevel, cfg.LogFormat)

	if err := applyStagedRestore(cfg, logger); err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}

	if err := migrateLayout(ctx, cfg, logger); err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}

	a, err := app.New(cfg, Version, logger)
	if err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}

	listeners, err := bindListeners(ctx, cfg, a, stdout, logger)
	if err != nil {
		if closeErr := a.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}

		fmt.Fprintln(stderr, err)

		return 1
	}

	a.RestoreMissions()

	return serveAll(ctx, listeners, a, logger, stderr)
}

// lockData makes sure that one hub works on a data directory: two would each start the
// missions that wait there and write the same log.
func lockData(dir string) (*filelock.Lock, error) {
	f, err := filelock.Try(filepath.Join(dir, "inkd.lock"))
	if errors.Is(err, filelock.ErrHeld) {
		return nil, fmt.Errorf("agentinkd: another agentinkd works on the data in %s, stop it first: %w", dir, err)
	}

	return f, err //nolint:wrapcheck // the error names the lock
}

// grpcLogger guards gRPC's one logger of the process.
var grpcLogger sync.Once

func bindListeners(ctx context.Context, cfg config.Config, a *app.App, stdout io.Writer, logger *slog.Logger) ([]boundListener, error) {
	var out []boundListener

	closeAll := func() {
		for _, b := range out {
			_ = b.ln.Close()
		}
	}

	unixLn, err := httpapi.ListenUnix(ctx, cfg.SocketPath)
	if err != nil {
		return nil, err
	}

	out = append(out, boundListener{name: "unix", ln: unixLn, handler: a.Handler()})

	fmt.Fprintf(stdout, "agentinkd %s listening on %s, data in %s\n", Version, cfg.SocketPath, cfg.DataDir)

	if strings.EqualFold(strings.TrimSpace(cfg.HTTPListen), config.HTTPOff) {
		a.SetHTTPURL(config.HTTPOff)
		logger.Info("http listener off")
	} else {
		httpLn, err := httpapi.ListenLoopback(ctx, cfg.HTTPListen, cfg.HTTPAllowAny)
		if err != nil {
			closeAll()

			return nil, err
		}

		url := "http://" + httpLn.Addr().String()
		a.SetHTTPURL(url)
		out = append(out, boundListener{name: "http-api", ln: httpLn, handler: a.WebHandler()})

		fmt.Fprintf(stdout, "web api at %s\n", url)
	}

	if cfg.WebSocketPath != "" {
		webLn, err := httpapi.ListenUnix(ctx, cfg.WebSocketPath)
		if err != nil {
			closeAll()

			return nil, err
		}

		out = append(out, boundListener{name: "web-socket", ln: webLn, handler: a.ShellHandler()})

		// One JSON readiness line, then the legacy text line for one release (INK-64).
		fmt.Fprintln(stdout, hubstart.ReadyLine(cfg.WebSocketPath))
		fmt.Fprintln(stdout, hubstart.LegacyLine(cfg.WebSocketPath))
	}

	remote, err := bindRemoteLine(ctx, cfg, a, stdout, logger)
	if err != nil {
		closeAll()

		return nil, err
	}

	out = append(out, remote...)

	if cfg.WebDAVListen == config.WebDAVOff {
		logger.Info("webdav share off")
	} else {
		davLn, err := webdav.Listen(ctx, cfg.WebDAVListen, cfg.WebDAVAllowAny)
		if err != nil {
			closeAll()

			return nil, err
		}

		if cfg.WebDAVURL == "" {
			a.SetShareURL("http://" + davLn.Addr().String() + "/Ink/")
		}

		out = append(out, boundListener{name: "webdav-share", ln: davLn, handler: a.ShareHandler()})
		fmt.Fprintf(stdout, "readers' share at %s\n", a.ShareURL())
	}

	if cfg.HostLinkOn() {
		hostLn, err := grpcapi.Listen(ctx, cfg.HostListen)
		if err != nil {
			closeAll()

			return nil, err
		}

		grpcLogger.Do(func() { grpcapi.UseLogger(logger) })
		a.SetHostAddr(hostLn.Addr().String())
		out = append(out, boundListener{name: "host-link", ln: hostLn, host: a.HostServer()})
		fmt.Fprintf(stdout, "machines' port at %s\n", hostLn.Addr())
	}

	return out, nil
}

// errNoClientToken is why the remote listener does not start off loopback: nobody could sign in.
var errNoClientToken = errors.New("agentinkd: remote-listen off loopback needs at least one client token: run `agentink-cli device add <name> --kind client`, then start again")

// bindRemote opens the authenticated remote listener (INK-55, ADR 0068) when it is asked for.
// config.Validate already refused an address off loopback without TLS; here the hub also refuses
// to bind off loopback while no client token exists. Authentication is never optional: even on
// loopback every request needs a token, so a proxy on the same host is not a way round it.
func bindRemote(ctx context.Context, cfg config.Config, a *app.App, logger *slog.Logger) (boundListener, bool, error) {
	if !cfg.RemoteOn() {
		return boundListener{}, false, nil
	}

	if a.ActiveClientTokens() == 0 {
		if !cfg.RemoteLoopback() {
			return boundListener{}, false, errNoClientToken
		}

		if logger != nil {
			logger.Warn("remote listener has no client token yet: every request gets 401")
		}
	}

	ln, err := httpapi.ListenRemote(ctx, cfg.RemoteListen, cfg.RemoteTLSCert, cfg.RemoteTLSKey)
	if err != nil {
		return boundListener{}, false, err //nolint:wrapcheck // the error names the listener
	}

	return boundListener{name: "remote-api", ln: ln, handler: a.RemoteHandler()}, true, nil
}

// bindRemoteLine is bindRemote plus the readiness line, as the slice bindListeners appends.
func bindRemoteLine(ctx context.Context, cfg config.Config, a *app.App, stdout io.Writer, logger *slog.Logger) ([]boundListener, error) {
	bl, ok, err := bindRemote(ctx, cfg, a, logger)
	if err != nil || !ok {
		return nil, err
	}

	fmt.Fprintf(stdout, "remote api at %s (bearer token of a client device on every request)\n", bl.ln.Addr())

	return []boundListener{bl}, nil
}

func serveAll(ctx context.Context, listeners []boundListener, a *app.App, logger *slog.Logger, stderr io.Writer) int {
	units := make([]lifecycleUnit, 0, len(listeners)+3)
	for _, bl := range listeners {
		if bl.host != nil {
			units = append(units, hostLinkUnit(bl.name, bl.ln, bl.host))

			continue
		}

		units = append(units, httpServerUnit(ctx, bl.name, bl.ln, bl.handler, logger))
	}

	units = append(units, sessionHubUnit("session-hub", a.SessionHub()))

	if a.HasWatchers() {
		units = append(units, watchWorkerUnit(ctx, "sync-watch", a.Watch))
	}

	units = append(units, watchWorkerUnit(ctx, "specs-watch", a.WatchSpecs))
	units = append(units, watchWorkerUnit(ctx, "profile-idle", a.SweepIdle))

	closers := []func(context.Context) error{
		func(context.Context) error { return a.Close() },
	}

	if err := runLifecycle(ctx, units, closers, defaultShutdownTimeout); err != nil {
		fmt.Fprintln(stderr, err)

		return 1
	}

	return 0
}

// watchFlag collects --watch device=path entries.
type watchFlag []config.WatchFolder

func (f *watchFlag) String() string {
	parts := make([]string, 0, len(*f))
	for _, w := range *f {
		parts = append(parts, w.Device+"="+w.Path)
	}

	return strings.Join(parts, ",")
}

func (f *watchFlag) Set(v string) error {
	folders, err := config.ParseWatch(v)
	if err != nil {
		return err
	}

	*f = append(*f, folders...)

	return nil
}

// stringListFlag collects repeatable string flags (e.g. --skill-dir).
type stringListFlag []string

func (f *stringListFlag) String() string { return strings.Join(*f, ",") }

func (f *stringListFlag) Set(v string) error {
	for _, p := range config.ParseSkillDirs(v) {
		*f = append(*f, p)
	}

	return nil
}
