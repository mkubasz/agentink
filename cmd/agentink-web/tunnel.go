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
	"runtime"
	"strings"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/gateway"
	"github.com/mkubasz/agentink/desktop/shell/tunnel"
	pagesfonts "github.com/mkubasz/agentink/internal/pages/domain/fonts"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/layout"
)

const (
	defaultTunnelListen = "127.0.0.1:8091"
	defaultTunnelHub    = "127.0.0.1:11976"
)

// tunnelOptions are the settings of the tablet gateway (INK-75, ADR 0079).
type tunnelOptions struct {
	id, listen, hub string

	dir string                                                  // tests only; "" is the data folder's
	run func(context.Context, tunnel.Endpoint, io.Writer) error // tests only; nil is tunnel.Run
}

func tunnelFlags(fs *flag.FlagSet) *tunnelOptions {
	o := &tunnelOptions{}

	hub := hubBeside(strings.TrimSpace(os.Getenv(config.EnvRemoteListen)))

	fs.StringVar(&o.id, tunnelFlag, "", "publish the panel for a tablet, behind a sign-in page, through the tunnel you defined in <data>/instance/tunnels/<id>.json; <data> is $"+config.EnvData+" or the hub's default folder (the local panel is not served then)")
	fs.StringVar(&o.listen, "tunnel-listen", defaultTunnelListen, "loopback address of the tablet gateway the tunnel points at")
	fs.StringVar(&o.hub, "tunnel-hub", "http://"+hub, "loopback URL of the hub's remote listener (agentinkd --remote-listen)")

	return o
}

const tunnelFlag = "tunnel"

// checkTogether refuses a setting that the chosen mode would silently ignore.
func checkTogether(fs *flag.FlagSet) error {
	why, others := "needs --"+tunnelFlag, []string{"tunnel-listen", "tunnel-hub"}
	if isSet(fs, tunnelFlag) {
		why, others = "belongs to the local panel; leave it out with --"+tunnelFlag, []string{"listen", "hub", "web-socket"}
	}

	for _, name := range others {
		if isSet(fs, name) {
			return fmt.Errorf("--%s %s", name, why)
		}
	}

	return nil
}

func isSet(fs *flag.FlagSet, name string) bool {
	found := false

	fs.Visit(func(f *flag.Flag) { found = found || f.Name == name })

	return found
}

// definitions is the folder of the owner's tunnels. config.Resolve would check every setting of the
// hub, which is another process.
func definitions() (string, error) {
	data := os.Getenv(config.EnvData)

	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("the data folder: %w; set %s", err, config.EnvData)
		}

		data = config.DefaultDataDirForOS(runtime.GOOS, home, os.Getenv)
	}

	return layout.NewInstance(data).Tunnels(), nil
}

// hubBeside is where this machine reaches a hub that listens on listen. A hub that listens on every
// address is reached on loopback, the only address the gateway accepts.
func hubBeside(listen string) string {
	if listen == "" || strings.EqualFold(listen, config.HTTPOff) {
		return defaultTunnelHub
	}

	host, port, err := net.SplitHostPort(listen)
	if err == nil && (host == "" || net.ParseIP(host).IsUnspecified()) {
		return net.JoinHostPort("127.0.0.1", port)
	}

	return listen
}

// serve runs the gateway and its tunnel until ctx ends or one of them fails.
func (o *tunnelOptions) serve(ctx context.Context, uiDir string, stdout io.Writer) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("agentink-web: %w", err)
		}
	}()

	logger, err := tunnelLogger(os.Stderr)
	if err != nil {
		return err
	}

	hub, err := validateLoopbackURL(strings.TrimSpace(o.hub))
	if err != nil {
		return fmt.Errorf("--tunnel-hub: %w", err)
	}

	if err := gateway.CheckHub(ctx, hub); err != nil {
		return err //nolint:wrapcheck // names the gateway itself
	}

	ln, err := httpapi.ListenLoopback(ctx, strings.TrimSpace(o.listen), false)
	if err != nil {
		return fmt.Errorf("--tunnel-listen: %w", err)
	}

	defer func() { _ = ln.Close() }()

	target := "http://" + ln.Addr().String()

	end, err := o.load(ctx, target)
	if err != nil {
		return err
	}

	opts := gateway.Options{
		HubURL: hub, PublicHost: end.Host, RequireHeader: end.RequireHeader, Fonts: pagesfonts.FS, Logger: logger,
	}
	if uiDir != "" {
		opts.UI = os.DirFS(uiDir)
	}

	handler, err := gateway.Handler(opts)
	if err != nil {
		return err //nolint:wrapcheck // names the gateway itself
	}

	announce(stdout, end, target, hub)

	run := func(ctx context.Context) error {
		if o.run != nil {
			return o.run(ctx, end, stdout)
		}

		return tunnel.Run(ctx, end, stdout) //nolint:wrapcheck // names the tunnel itself
	}

	return publish(ctx, ln, handler, logger, run)
}

func (o *tunnelOptions) load(ctx context.Context, target string) (tunnel.Endpoint, error) {
	dir := o.dir
	if dir == "" {
		var err error
		if dir, err = definitions(); err != nil {
			return tunnel.Endpoint{}, err
		}
	}

	return tunnel.Load(ctx, dir, strings.TrimSpace(o.id), target) //nolint:wrapcheck // names the file itself
}

// announce says what is about to run. It leaves out the program's arguments, which may hold a
// secret, and it makes no promise of its own about who can reach the address.
func announce(w io.Writer, end tunnel.Endpoint, target, hub string) {
	text := fmt.Sprintf("agentink-web %s tablet panel at https://%s/ once the program below is connected (gateway %s, hub %s)\n"+
		"definition: %s\nprogram: %s\nrequests without %s are refused\n",
		Version, end.Address, target, hub, end.File, end.Program, end.RequireHeader)
	if end.Notice != "" {
		text += "note in the file: " + end.Notice + "\n"
	}

	_, _ = io.WriteString(w, text)
}

// gatewayServer limits headers and idle connections. A limit on whole requests would cut the event
// streams, so the gateway itself limits the requests of strangers.
func gatewayServer(handler http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Handler: handler, ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: 2 * time.Minute, // longer than the 90 seconds a Go proxy keeps an idle connection
		ErrorLog:    slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
}

// publish serves handler on ln while run, the vendor's program, publishes it, until ctx ends or one
// of them fails.
func publish(ctx context.Context, ln net.Listener, handler http.Handler, logger *slog.Logger, run func(context.Context) error) error {
	srv := gatewayServer(handler, logger)

	// A stop closes the gateway and its open streams first. The program is told to end after that,
	// so it has no connection left to wait for.
	defer context.AfterFunc(ctx, func() {
		if err := srv.Close(); err != nil {
			logger.Warn("agentink-web: closing the gateway", "err", err)
		}
	})()

	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()

	served := make(chan error, 1)

	go func() {
		defer cancel() // without the gateway the tunnel has nothing to publish

		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}

		// Serve returns as soon as Close starts; a second Close waits until the connections are closed.
		served <- errors.Join(err, srv.Close())
	}()

	runErr := run(runCtx)
	if ctx.Err() != nil && errors.Is(runErr, tunnel.ErrEnded) {
		runErr = nil // Ctrl-C in a terminal reaches the program as well
	}

	closeErr := srv.Close()

	return errors.Join(runErr, <-served, closeErr)
}

// tunnelLogger logs with the hub's settings, AGENTINK_LOG_LEVEL and AGENTINK_LOG_FORMAT.
func tunnelLogger(w io.Writer) (*slog.Logger, error) {
	cfg := config.Config{LogFormat: os.Getenv(config.EnvLogFormat)}

	if raw := os.Getenv(config.EnvLogLevel); strings.TrimSpace(raw) != "" {
		level, err := config.ParseLogLevel(raw)
		if err != nil {
			return nil, err //nolint:wrapcheck // names the setting itself
		}

		cfg.LogLevel = level
	}

	if err := cfg.Validate(); err != nil {
		return nil, err //nolint:wrapcheck // names the setting itself
	}

	return config.NewLogger(w, cfg.LogLevel, cfg.LogFormat), nil
}
