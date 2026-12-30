// Command agentink-web is a thin local browser shell for AgentInk: it serves
// the embedded desktop/ui panel on loopback (default http://127.0.0.1:8090) and
// reverse-proxies /v1/* and /healthz/* to a running agentinkd (ADR 0057). With --tunnel it serves
// the tablet gateway instead, behind a sign-in page and a tunnel program (ADR 0079).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/mkubasz/agentink/desktop/shell/uiserver"
	pagesfonts "github.com/mkubasz/agentink/internal/pages/domain/fonts"
	"github.com/mkubasz/agentink/internal/platform/config"
)

// Version is set at build time with -ldflags "-X main.Version=...".
var Version = "dev"

const defaultWebListen = "127.0.0.1:8090"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	err := run(ctx, os.Args[1:], os.Stdout)

	stop()

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// options are the command's settings: those of the local panel, and tun for the tablet gateway.
type options struct {
	listen, hubURL, webSock, uiDir *string

	showVersion *bool
	tun         *tunnelOptions
}

func flags() (*flag.FlagSet, options) {
	fsFlags := flag.NewFlagSet("agentink-web", flag.ContinueOnError)
	fsFlags.SetOutput(io.Discard)

	defaultHub := "http://" + config.DefaultHTTPListen
	if envHTTP := strings.TrimSpace(os.Getenv(config.EnvHTTP)); envHTTP != "" && !strings.EqualFold(envHTTP, config.HTTPOff) {
		defaultHub = "http://" + envHTTP
	}

	return fsFlags, options{
		listen:      fsFlags.String("listen", defaultWebListen, "loopback address to serve the browser panel on"),
		hubURL:      fsFlags.String("hub", defaultHub, "loopback agentinkd web API URL (ignored when --web-socket is set)"),
		webSock:     fsFlags.String("web-socket", strings.TrimSpace(os.Getenv(config.EnvWebSocket)), "agentinkd --web-socket Unix socket path"),
		uiDir:       fsFlags.String("ui-dir", strings.TrimSpace(os.Getenv("AGENTINK_UI_DIR")), "serve UI assets from disk instead of embedded assets"),
		tun:         tunnelFlags(fsFlags),
		showVersion: fsFlags.Bool("version", false, "print version and exit"),
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	fsFlags, o := flags()

	if err := fsFlags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fsFlags.SetOutput(stdout)
			fsFlags.Usage()

			return nil
		}

		return fmt.Errorf("agentink-web: %w", err)
	}

	if *o.showVersion {
		_, _ = fmt.Fprintln(stdout, Version)

		return nil
	}

	if err := checkTogether(fsFlags); err != nil {
		return fmt.Errorf("agentink-web: %w", err)
	}

	if isSet(fsFlags, tunnelFlag) {
		return o.tun.serve(ctx, strings.TrimSpace(*o.uiDir), stdout)
	}

	opts := uiserver.Options{
		ListenAddr: strings.TrimSpace(*o.listen),
		HubSocket:  strings.TrimSpace(*o.webSock),
		Fonts:      pagesfonts.FS,
	}

	if opts.HubSocket == "" {
		cleanHub, err := validateLoopbackURL(strings.TrimSpace(*o.hubURL))
		if err != nil {
			return fmt.Errorf("agentink-web: --hub: %w", err)
		}

		opts.HubURL = cleanHub
	}

	if dir := strings.TrimSpace(*o.uiDir); dir != "" {
		opts.UI = os.DirFS(dir)
	}

	return serve(ctx, opts, stdout)
}

func serve(ctx context.Context, opts uiserver.Options, stdout io.Writer) error {
	srv, err := uiserver.Start(ctx, opts)
	if err != nil {
		return fmt.Errorf("agentink-web: %w", err)
	}

	defer func() { _ = srv.Close() }()

	target := opts.HubURL
	if opts.HubSocket != "" {
		target = "unix://" + opts.HubSocket
	}

	_, _ = fmt.Fprintf(stdout, "agentink-web %s serving browser panel at %s (hub %s)\n", Version, srv.URL(), target)

	<-ctx.Done()

	return nil
}

func validateLoopbackURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid URL %q (want http://127.0.0.1:<port>)", raw)
	}

	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return u.Scheme + "://" + u.Host, nil
	}

	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("refusing non-loopback hub %q", raw)
	}

	return u.Scheme + "://" + u.Host, nil
}
