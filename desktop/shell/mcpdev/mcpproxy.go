package mcpdev

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// withMCPConnect adds origin to the connect-src directive of a Content-Security-Policy
// whose connect-src is exactly 'self'. The Wails MCP server evaluates JavaScript with
// ExecJS (which a CSP does not stop) but the page then reports the result with fetch
// to the MCP port, a different origin; without this the DOM tools time out. Any other
// policy is returned unchanged.
func withMCPConnect(csp, origin string) string {
	const directive = "connect-src 'self'"

	i := strings.Index(csp, directive)
	if i < 0 {
		return csp
	}

	end := i + len(directive)
	if end < len(csp) && csp[end] != ';' {
		return csp
	}

	if i > 0 && csp[i-1] != ' ' {
		return csp
	}

	return csp[:end] + " " + origin + csp[end:]
}

// PanelProxy is a loopback reverse proxy in front of the hub's panel for the MCP
// development build only (ADR 0047). It forwards everything unchanged except that
// it widens connect-src to the MCP origin; the hub's own policy, and every other
// build, keep the strict one.
type PanelProxy struct {
	url    string
	server *http.Server
}

// NewPanelProxy starts the proxy in front of hubURL, widening connect-src to mcpOrigin.
func NewPanelProxy(hubURL, mcpOrigin string) (*PanelProxy, error) {
	target, err := url.Parse(hubURL)
	if err != nil || target.Host == "" {
		return nil, errors.New("panel proxy: invalid hub URL " + hubURL)
	}

	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host

			// Keep same-origin browser mutations passing uiserver's HostGuard without
			// widening cross-origin requests from third-party hosts.
			if origin := strings.TrimSpace(pr.In.Header.Get("Origin")); origin != "" {
				if u, err := url.Parse(origin); err == nil && (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Host, pr.In.Host) {
					pr.Out.Header.Set("Origin", target.Scheme+"://"+target.Host)
				}
			}
		},
		FlushInterval: -1, // server-sent events must not be buffered
		ModifyResponse: func(resp *http.Response) error {
			for i, v := range resp.Header.Values("Content-Security-Policy") {
				if i == 0 {
					resp.Header.Set("Content-Security-Policy", withMCPConnect(v, mcpOrigin))
				} else {
					resp.Header.Add("Content-Security-Policy", withMCPConnect(v, mcpOrigin))
				}
			}

			return nil
		},
	}

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	p := &PanelProxy{
		url:    "http://" + ln.Addr().String() + "/",
		server: &http.Server{Handler: rp, ReadHeaderTimeout: 10 * time.Second},
	}
	go func() { _ = p.server.Serve(ln) }()

	return p, nil
}

// URL is the address the window loads instead of the hub's.
func (p *PanelProxy) URL() string { return p.url }

// Close stops the proxy.
func (p *PanelProxy) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := p.server.Shutdown(ctx); err != nil {
		return p.server.Close()
	}

	return nil
}
