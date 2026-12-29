package config

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Errors of the remote listener's settings (ADR 0068).
var (
	ErrRemoteAddr      = errors.New("config: remote-listen wants host:port")
	ErrRemoteNeedsTLS  = errors.New("config: remote-listen off loopback needs TLS: set remote-tls-cert and remote-tls-key, or remote-tls-proxy when an ingress or `tailscale serve` terminates it")
	ErrRemoteTLSPair   = errors.New("config: remote-tls-cert and remote-tls-key must both be given, as absolute paths")
	ErrRemoteTLSBoth   = errors.New("config: remote-tls-proxy and a certificate exclude each other")
	ErrRemoteTLSUnused = errors.New("config: remote TLS settings given without remote-listen")
)

// RemoteOn says whether the authenticated remote listener is switched on.
func (c Config) RemoteOn() bool {
	r := strings.TrimSpace(c.RemoteListen)

	return r != "" && !strings.EqualFold(r, HTTPOff)
}

// RemoteLoopback says whether the remote listener binds loopback only. An empty host or a
// wildcard is not loopback. A listener that is off, or has an address that does not parse,
// answers false.
func (c Config) RemoteLoopback() bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(c.RemoteListen))
	if err != nil {
		return false
	}

	if strings.EqualFold(host, "localhost") {
		return true
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}

// RemoteOwnTLS says whether the hub serves TLS on the remote listener itself.
func (c Config) RemoteOwnTLS() bool { return c.RemoteTLSCert != "" || c.RemoteTLSKey != "" }

// validateRemoteFiles checks the certificate and the key the hub would serve TLS with.
func (c Config) validateRemoteFiles() []error {
	if !c.RemoteOwnTLS() {
		return nil
	}

	var errs []error

	if c.RemoteTLSCert == "" || c.RemoteTLSKey == "" || !filepath.IsAbs(c.RemoteTLSCert) || !filepath.IsAbs(c.RemoteTLSKey) {
		errs = append(errs, ErrRemoteTLSPair)
	}

	if c.RemoteTLSProxy {
		errs = append(errs, ErrRemoteTLSBoth)
	}

	return errs
}

// validateRemote refuses a remote listener off loopback that has no TLS (cert and key, or the
// declaration that a proxy terminates it). Tokens are not optional on any address; the
// start-time check that at least one client token exists is the daemon's (it needs the log).
func (c Config) validateRemote() []error {
	if !c.RemoteOn() {
		if c.RemoteOwnTLS() || c.RemoteTLSProxy {
			return []error{ErrRemoteTLSUnused}
		}

		return nil
	}

	var errs []error

	if _, port, err := net.SplitHostPort(strings.TrimSpace(c.RemoteListen)); err != nil || port == "" {
		errs = append(errs, fmt.Errorf("%w: got %q", ErrRemoteAddr, c.RemoteListen))
	}

	errs = append(errs, c.validateRemoteFiles()...)

	if !c.RemoteLoopback() && !c.RemoteOwnTLS() && !c.RemoteTLSProxy && len(errs) == 0 {
		errs = append(errs, ErrRemoteNeedsTLS)
	}

	return errs
}

// ParseLogLevel parses a slog level name ("debug", "info", "warn", "error").
func ParseLogLevel(raw string) (slog.Level, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(strings.ToUpper(strings.TrimSpace(raw)))); err != nil {
		return slog.LevelInfo, fmt.Errorf("config: invalid log level %q: want debug, info, warn, or error", raw)
	}

	return level, nil
}

// NewLogger constructs a structured slog.Logger using format ("text" or "json").
func NewLogger(w io.Writer, level slog.Level, format string) *slog.Logger {
	if w == nil {
		return slog.New(slog.DiscardHandler)
	}

	opts := &slog.HandlerOptions{Level: level}
	if strings.EqualFold(strings.TrimSpace(format), LogFormatJSON) {
		return slog.New(slog.NewJSONHandler(w, opts))
	}

	return slog.New(slog.NewTextHandler(w, opts))
}

// duckSize is the shape of a DuckDB memory size; it is repeated here so config does not import the index.
var duckSize = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?\s?(B|KB|MB|GB|TB|KiB|MiB|GiB|TiB)$`)

// validateProfileRuntime checks the idle time and the DuckDB budget of the profile runtimes.
func (c Config) validateProfileRuntime() []error {
	var errs []error

	if c.ProfileIdle < 0 {
		errs = append(errs, fmt.Errorf("config: profile-idle must be non-negative (got %s)", c.ProfileIdle))
	}

	if c.DuckMemoryLimit != "" && !duckSize.MatchString(c.DuckMemoryLimit) {
		errs = append(errs, fmt.Errorf("config: duckdb-memory-limit %q: want a number and a unit such as 512MB or 1GiB", c.DuckMemoryLimit))
	}

	if c.DuckThreads < 0 {
		errs = append(errs, fmt.Errorf("config: duckdb-threads must be non-negative (got %d)", c.DuckThreads))
	}

	return errs
}

// Validate enforces boot-time configuration invariants before the daemon binds
// listeners or accepts traffic. Zero-value Config{} stays valid for tests.
func (c Config) Validate() error {
	var errs []error

	if f := strings.ToLower(strings.TrimSpace(c.LogFormat)); f != "" && f != LogFormatText && f != LogFormatJSON {
		errs = append(errs, fmt.Errorf("config: invalid log format %q: want %q or %q", c.LogFormat, LogFormatText, LogFormatJSON))
	}

	errs = append(errs, onOffErrors(map[string]string{"obsidian-backup": c.ObsidianBackup, "session-bridge": c.SessionBridge, "migrate-on-start": c.MigrateOnStart, "auto-migrate": c.AutoMigrate})...)

	if c.MigrateBackupDir != "" && c.DataDir != "" && pathInside(c.DataDir, c.MigrateBackupDir) {
		errs = append(errs, fmt.Errorf("config: migrate-backup-dir %q is the data directory or inside it", c.MigrateBackupDir))
	}

	errs = append(errs, c.validateProfileRuntime()...)

	if c.MaxActiveMissions < 0 {
		errs = append(errs, fmt.Errorf("config: max-active-missions must be non-negative (got %d)", c.MaxActiveMissions))
	}

	if c.HostLinkOn() {
		if _, err := LoopbackAddr(c.HostListen); err != nil {
			errs = append(errs, fmt.Errorf("config: host-listen: %w", err))
		}
	}

	errs = append(errs, c.validateTrustProxy()...)
	errs = append(errs, c.validateWatches()...)

	if err := c.validateWebSocket(); err != nil {
		errs = append(errs, err)
	}

	errs = append(errs, c.validateRemote()...)

	return errors.Join(errs...)
}

// HostLinkOn says whether inkd opens a port for registered machines.
func (c Config) HostLinkOn() bool {
	return c.HostListen != "" && !strings.EqualFold(c.HostListen, HTTPOff)
}

// validateTrustProxy reports what trusted-proxy mode still needs.
func (c Config) validateTrustProxy() []error {
	if !c.HTTPTrustProxy {
		return nil
	}

	var errs []error

	if len(c.HTTPAllowedHosts) == 0 {
		errs = append(errs, errors.New("config: http-trust-proxy needs http-allowed-hosts"))
	}

	if !c.HTTPAllowAny {
		errs = append(errs, errors.New("config: http-trust-proxy needs http-allow-any (the proxy reaches the listener from outside loopback)"))
	}

	return errs
}

// validateWatches reports every watch entry missing its device or path.
func (c Config) validateWatches() []error {
	var errs []error

	for i, w := range c.Watch {
		if strings.TrimSpace(w.Device) == "" || strings.TrimSpace(w.Path) == "" {
			errs = append(errs, fmt.Errorf("config: watch[%d] requires non-empty device and path", i))
		}
	}

	return errs
}

// validateWebSocket checks that a configured web-socket is an absolute path that is not the CLI socket.
func (c Config) validateWebSocket() error {
	p := strings.TrimSpace(c.WebSocketPath)
	if p == "" {
		return nil
	}

	if !filepath.IsAbs(p) {
		return fmt.Errorf("config: web-socket %q must be an absolute path", p)
	}

	if p == c.SocketPath {
		return fmt.Errorf("config: web-socket must differ from socket (%q): the CLI socket serves routes the shell must not reach", p)
	}

	return nil
}

// onOffErrors reports each named setting that is neither empty, "on" nor "off", in name order.
func onOffErrors(settings map[string]string) []error {
	var errs []error

	for _, name := range slices.Sorted(maps.Keys(settings)) {
		if v := strings.ToLower(strings.TrimSpace(settings[name])); v != "" && v != "on" && v != "off" {
			errs = append(errs, fmt.Errorf("config: invalid %s %q: want on or off", name, settings[name]))
		}
	}

	return errs
}

// pathInside reports whether path is dir or lies inside it.
func pathInside(dir, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
