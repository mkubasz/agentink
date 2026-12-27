// Package mcpdev holds the development-only Wails MCP support of the desktop shell: the decision
// whether MCP runs, and the CSP-widening panel proxy (ADR 0047, INK-64). It has no Wails import.
package mcpdev

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
)

//nolint:gosec // names of environment variables, not credentials
const (
	mcpEnv         = "WAILS_MCP"
	mcpHostEnv     = "WAILS_MCP_HOST"
	mcpPortEnv     = "WAILS_MCP_PORT"
	mcpTokenEnv    = "WAILS_MCP_TOKEN"
	mcpDefaultPort = "9099"
)

// Info says whether the MCP server will run and how a client reaches it.
type Info struct {
	Enabled  bool
	Endpoint string
	// Origin is the scheme and authority of the server, for the panel's connect-src.
	Origin string
	Token  string
}

// Wanted reports whether the owner asked for MCP: the --mcp flag, or WAILS_MCP=1.
func Wanted(flagOn bool, getenv func(string) string) bool {
	return flagOn || getenv(mcpEnv) == "1"
}

// Prepare settles MCP before the application runs. A binary built with the mcp tag
// starts the Wails server unconditionally in App.Run, so it must not start unless MCP
// was asked for; a binary without the tag cannot honour the request. When it is on, the
// server is bound to loopback only and always has a bearer token (the owner's, or a
// random one), which Wails itself requires only for other addresses (ADR 0047).
func Prepare(wanted, built bool, getenv func(string) string, setenv func(k, v string), random io.Reader) (Info, error) {
	switch {
	case !wanted && !built:
		return Info{}, nil
	case wanted && !built:
		return Info{}, errors.New("this build has no MCP server: build it with `just wails-mcp-build`")
	case !wanted && built:
		return Info{}, errors.New("this build contains the MCP server (a remote-control port): start it with --mcp")
	}

	host, err := loopbackHost(getenv(mcpHostEnv))
	if err != nil {
		return Info{}, err
	}

	setenv(mcpHostEnv, host)

	port, err := fixedPort(getenv(mcpPortEnv))
	if err != nil {
		return Info{}, err
	}

	token := strings.TrimSpace(getenv(mcpTokenEnv))
	if token == "" {
		if token, err = randomToken(random); err != nil {
			return Info{}, err
		}
	}

	setenv(mcpTokenEnv, token)

	origin := "http://" + net.JoinHostPort(host, port)

	return Info{Enabled: true, Endpoint: origin + "/mcp", Origin: origin, Token: token}, nil
}

func loopbackHost(host string) (string, error) {
	if host == "" {
		host = "127.0.0.1"
	}

	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return "", fmt.Errorf("%s=%q: the MCP server of this shell binds to loopback only", mcpHostEnv, host)
	}

	return host, nil
}

func fixedPort(port string) (string, error) {
	if port == "" {
		port = mcpDefaultPort
	}

	if n, err := strconv.Atoi(port); err != nil || n <= 0 || n > 65535 {
		return "", fmt.Errorf("%s=%q: use a fixed port from 1 to 65535 (the panel's CSP must name it)", mcpPortEnv, port)
	}

	return port, nil
}

func randomToken(random io.Reader) (string, error) {
	raw := make([]byte, 24)
	if _, err := io.ReadFull(random, raw); err != nil {
		return "", fmt.Errorf("generate the MCP token: %w", err)
	}

	return hex.EncodeToString(raw), nil
}

// SystemRandom is the entropy source for the generated MCP token.
var SystemRandom = rand.Reader
