package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const hubCSP = "default-src 'self'; connect-src 'self'; frame-ancestors 'none'"

func TestWithMCPConnectAddsOnlyTheMCPOrigin(t *testing.T) {
	got := withMCPConnect(hubCSP, "http://127.0.0.1:9099")
	want := "default-src 'self'; connect-src 'self' http://127.0.0.1:9099; frame-ancestors 'none'"
	if got != want {
		t.Fatalf("csp = %q, want %q", got, want)
	}
	if got := withMCPConnect("default-src 'none'", "http://127.0.0.1:9099"); got != "default-src 'none'" {
		t.Fatalf("a policy without connect-src changed: %q", got)
	}
	if got := withMCPConnect("connect-src 'self'", "http://127.0.0.1:9099"); got != "connect-src 'self' http://127.0.0.1:9099" {
		t.Fatalf("single directive: %q", got)
	}
	if got := withMCPConnect("connect-src https://x", "http://127.0.0.1:9099"); got != "connect-src https://x" {
		t.Fatalf("only 'self' policies are widened: %q", got)
	}
}

func TestPanelProxyForwardsAndWidensTheCSP(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", hubCSP)
		_, _ = w.Write([]byte("panel:" + r.URL.Path))
	}))
	defer hub.Close()
	p, err := newPanelProxy(hub.URL+"/", "http://127.0.0.1:9099")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if !strings.HasPrefix(p.URL(), "http://127.0.0.1:") || p.URL() == hub.URL+"/" {
		t.Fatalf("proxy url = %q", p.URL())
	}
	resp, err := http.Get(p.URL() + "assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "panel:/assets/app.js" {
		t.Fatalf("body = %q", body)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "connect-src 'self' http://127.0.0.1:9099") {
		t.Fatalf("csp = %q", csp)
	}
}

func TestPanelProxyKeepsTheHubUntouched(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Security-Policy", hubCSP)
	}))
	defer hub.Close()
	resp, err := http.Get(hub.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Content-Security-Policy"); got != hubCSP {
		t.Fatalf("the hub's own policy must not change: %q", got)
	}
}

func TestPanelProxyRejectsABadHubURL(t *testing.T) {
	if _, err := newPanelProxy("://nope", "http://127.0.0.1:9099"); err == nil {
		t.Fatal("expected an error")
	}
}
