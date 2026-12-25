package main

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

const (
	mcpEnv         = "WAILS_MCP"
	mcpHostEnv     = "WAILS_MCP_HOST"
	mcpPortEnv     = "WAILS_MCP_PORT"
	mcpTokenEnv    = "WAILS_MCP_TOKEN"
	mcpDefaultPort = "9099"
)

// mcpInfo says whether the MCP server will run and how a client reaches it.
type mcpInfo struct {
	Enabled  bool
	Endpoint string
	// Origin is the scheme and authority of the server, for the panel's connect-src.
	Origin string
	Token  string
}

// mcpWanted reports whether the owner asked for MCP: the --mcp flag, or WAILS_MCP=1.
func mcpWanted(flagOn bool, getenv func(string) string) bool {
	return flagOn || getenv(mcpEnv) == "1"
}

// prepareMCP settles MCP before the application runs. A binary built with the mcp tag
// starts the Wails server unconditionally in App.Run, so it must not start unless MCP
// was asked for; a binary without the tag cannot honour the request. When it is on, the
// server is bound to loopback only and always has a bearer token (the owner's, or a
// random one), which Wails itself requires only for other addresses (ADR 0047).
func prepareMCP(wanted, built bool, getenv func(string) string, setenv func(k, v string), random io.Reader) (mcpInfo, error) {
	switch {
	case !wanted && !built:
		return mcpInfo{}, nil
	case wanted && !built:
		return mcpInfo{}, errors.New("this build has no MCP server: build it with `just wails-mcp-build`")
	case !wanted && built:
		return mcpInfo{}, errors.New("this build contains the MCP server (a remote-control port): start it with --mcp")
	}
	host := getenv(mcpHostEnv)
	if host == "" {
		host = "127.0.0.1"
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return mcpInfo{}, fmt.Errorf("%s=%q: the MCP server of this shell binds to loopback only", mcpHostEnv, host)
	}
	setenv(mcpHostEnv, host)
	port := getenv(mcpPortEnv)
	if port == "" {
		port = mcpDefaultPort
	}
	if n, err := strconv.Atoi(port); err != nil || n <= 0 || n > 65535 {
		return mcpInfo{}, fmt.Errorf("%s=%q: use a fixed port from 1 to 65535 (the panel's CSP must name it)", mcpPortEnv, port)
	}
	token := strings.TrimSpace(getenv(mcpTokenEnv))
	if token == "" {
		raw := make([]byte, 24)
		if _, err := io.ReadFull(random, raw); err != nil {
			return mcpInfo{}, fmt.Errorf("generate the MCP token: %w", err)
		}
		token = hex.EncodeToString(raw)
	}
	setenv(mcpTokenEnv, token)
	origin := "http://" + net.JoinHostPort(host, port)
	return mcpInfo{Enabled: true, Endpoint: origin + "/mcp", Origin: origin, Token: token}, nil
}

var systemRandom io.Reader = rand.Reader
