package config

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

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

// Validate enforces boot-time configuration invariants before the daemon binds
// listeners or accepts traffic. Zero-value Config{} stays valid for tests.
func (c Config) Validate() error {
	errs := c.validateValues()

	if c.HostLinkOn() {
		if _, err := LoopbackAddr(c.HostListen); err != nil {
			errs = append(errs, fmt.Errorf("config: host-listen: %w", err))
		}
	}

	errs = append(errs, c.validateWatches()...)

	if err := c.validateWebDir(); err != nil {
		errs = append(errs, err)
	}

	errs = append(errs, c.validateTrustProxy()...)

	return errors.Join(errs...)
}

// validateValues checks the enumerated and numeric settings.
func (c Config) validateValues() []error {
	var errs []error

	if f := strings.ToLower(strings.TrimSpace(c.LogFormat)); f != "" && f != LogFormatText && f != LogFormatJSON {
		errs = append(errs, fmt.Errorf("config: invalid log format %q: want %q or %q", c.LogFormat, LogFormatText, LogFormatJSON))
	}

	if ob := strings.ToLower(strings.TrimSpace(c.ObsidianBackup)); ob != "" && ob != "on" && ob != "off" {
		errs = append(errs, fmt.Errorf("config: invalid obsidian-backup %q: want on or off", c.ObsidianBackup))
	}

	if c.MaxActiveMissions < 0 {
		errs = append(errs, fmt.Errorf("config: max-active-missions must be non-negative (got %d)", c.MaxActiveMissions))
	}

	return errs
}

// validateTrustProxy checks what trusting a reverse proxy needs.
func (c Config) validateTrustProxy() []error {
	var errs []error

	if c.HTTPTrustProxy && len(c.HTTPAllowedHosts) == 0 {
		errs = append(errs, errors.New("config: http-trust-proxy needs http-allowed-hosts"))
	}

	if c.HTTPTrustProxy && !c.HTTPAllowAny {
		errs = append(errs, errors.New("config: http-trust-proxy needs http-allow-any (the proxy reaches the listener from outside loopback)"))
	}

	return errs
}

// HostLinkOn says whether agentink-service opens a port for registered machines.
func (c Config) HostLinkOn() bool {
	return c.HostListen != "" && !strings.EqualFold(c.HostListen, HTTPOff)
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

// validateWebDir checks that a configured web-dir exists and is a directory.
func (c Config) validateWebDir() error {
	wd := strings.TrimSpace(c.WebDir)
	if wd == "" {
		return nil
	}

	info, err := os.Stat(wd)
	if err != nil {
		return fmt.Errorf("config: web-dir %q: %w", wd, err)
	}

	if !info.IsDir() {
		return fmt.Errorf("config: web-dir %q is not a directory", wd)
	}

	return nil
}
