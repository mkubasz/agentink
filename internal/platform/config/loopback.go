package config

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// ErrNotLoopback means an address of the host link that is not on this machine.
// The link has no encryption of its own: an SSH tunnel carries it (ADR 0022).
var ErrNotLoopback = errors.New("config: the host link runs on 127.0.0.1 only, an SSH tunnel carries it")

// LoopbackAddr checks a host:port of the host link and returns it with the
// address as a number, so no name is resolved later. There is no way round it,
// unlike --http-allow-any for the panel.
func LoopbackAddr(addr string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "", fmt.Errorf("config: address %q: want 127.0.0.1:<port>: %w", addr, err)
	}

	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return "", fmt.Errorf("config: address %q: the port is not a number up to 65535", addr)
	}

	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}

	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("%w: got %q", ErrNotLoopback, addr)
	}

	return net.JoinHostPort(host, port), nil
}
