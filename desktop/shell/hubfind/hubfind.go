// Package hubfind finds the agentinkd that already runs for the user, so that the desktop
// application shows the same state as the web panel and the CLI (INK-74, ADR 0078).
package hubfind

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
)

var (
	// ErrNotRunning means nothing listens on the hub socket: the shell may start its private hub.
	ErrNotRunning = errors.New("no agentinkd is running")
	// ErrNoWebAPI means the hub runs without the loopback web API a shell proxies to.
	ErrNoWebAPI = errors.New("the running agentinkd has no web API")
)

// statusTimeout bounds the one question to a hub that accepted the connection.
var statusTimeout = 10 * time.Second

// Hub is a running hub a shell can proxy to.
type Hub struct {
	URL     string // loopback base URL of its web API
	Version string
	DataDir string
}

// Find asks the hub on the socket agentink-cli would use where its web API is. The socket is
// private to the user, so its answer says more than a listener on a well-known port. Only
// ErrNotRunning means that there is no hub; any other error is about a hub that runs.
func Find(ctx context.Context, getenv func(string) string) (Hub, error) {
	cfg, err := config.Resolve("", "", getenv)
	if err != nil {
		return Hub{}, fmt.Errorf("hubfind: %w", err)
	}

	if _, err := os.Stat(cfg.SocketPath); errors.Is(err, fs.ErrNotExist) {
		return Hub{}, ErrNotRunning
	}

	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()

	st, err := client.New(cfg.SocketPath).Status(ctx)
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, fs.ErrNotExist) {
		return Hub{}, ErrNotRunning // the socket file of a hub that was killed
	}

	if err != nil {
		return Hub{}, fmt.Errorf("hubfind: agentinkd on %s: %w", cfg.SocketPath, err)
	}

	if st.HTTP == "" || strings.EqualFold(st.HTTP, config.HTTPOff) {
		return Hub{}, fmt.Errorf("%w: start it without --http-listen off", ErrNoWebAPI)
	}

	base, err := loopbackURL(st.HTTP)
	if err != nil {
		return Hub{}, err
	}

	return Hub{URL: base, Version: st.Version, DataDir: st.DataDir}, nil
}

// loopbackURL is the address to dial for the reported one: a hub that listens on every
// interface is reached on 127.0.0.1, and one on another address is refused.
func loopbackURL(reported string) (string, error) {
	u, err := url.Parse(reported)
	if err != nil || u.Scheme != "http" {
		return "", fmt.Errorf("hubfind: agentinkd reports the web API address %q: want http://127.0.0.1:<port>", reported)
	}

	addr := u.Host
	if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsUnspecified() {
		addr = net.JoinHostPort("127.0.0.1", u.Port())
	}

	if addr, err = config.LoopbackAddr(addr); err != nil {
		return "", fmt.Errorf("hubfind: web API of agentinkd: %w", err)
	}

	return "http://" + addr, nil
}
