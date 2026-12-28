package config_test

import (
	"errors"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/config"
)

const wildcard9443 = ":9443"

func TestConfig_RemoteListenerRules(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		cfg  config.Config
		want error // nil means valid
	}{
		{"off by default", config.Config{}, nil},
		{"explicitly off", config.Config{RemoteListen: "off"}, nil},
		{"loopback needs no TLS (tailscale serve)", config.Config{RemoteListen: "127.0.0.1:9443"}, nil},
		{"localhost needs no TLS", config.Config{RemoteListen: "localhost:9443"}, nil},
		{"ipv6 loopback needs no TLS", config.Config{RemoteListen: "[::1]:9443"}, nil},
		{"lan address without TLS is refused", config.Config{RemoteListen: "192.168.1.5:9443"}, config.ErrRemoteNeedsTLS},
		{"wildcard without TLS is refused", config.Config{RemoteListen: wildcard9443}, config.ErrRemoteNeedsTLS},
		{"0.0.0.0 without TLS is refused", config.Config{RemoteListen: "0.0.0.0:9443"}, config.ErrRemoteNeedsTLS},
		{"a name is not loopback", config.Config{RemoteListen: "hub.example:9443"}, config.ErrRemoteNeedsTLS},
		{"declared proxy TLS is enough", config.Config{RemoteListen: wildcard9443, RemoteTLSProxy: true}, nil},
		{"own certificate is enough", config.Config{RemoteListen: wildcard9443, RemoteTLSCert: "/c.pem", RemoteTLSKey: "/k.pem"}, nil},
		{"certificate without key", config.Config{RemoteListen: wildcard9443, RemoteTLSCert: "/c.pem"}, config.ErrRemoteTLSPair},
		{"key without certificate", config.Config{RemoteListen: wildcard9443, RemoteTLSKey: "/k.pem", RemoteTLSProxy: true}, config.ErrRemoteTLSPair},
		{"certificate and declared proxy", config.Config{RemoteListen: wildcard9443, RemoteTLSCert: "/c.pem", RemoteTLSKey: "/k.pem", RemoteTLSProxy: true}, config.ErrRemoteTLSBoth},
		{"relative certificate path", config.Config{RemoteListen: wildcard9443, RemoteTLSCert: "c.pem", RemoteTLSKey: "k.pem"}, config.ErrRemoteTLSPair},
		{"no port", config.Config{RemoteListen: "127.0.0.1"}, config.ErrRemoteAddr},
		{"TLS settings without a listener", config.Config{RemoteTLSProxy: true}, config.ErrRemoteTLSUnused},
	}

	for _, c := range cases {
		err := c.cfg.Validate()
		if c.want == nil && err != nil {
			t.Errorf("%s: err = %v", c.name, err)
		}

		if c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
}

func TestConfig_RemoteHelpers(t *testing.T) {
	t.Parallel()

	for addr, want := range map[string]bool{
		"":               false,
		"off":            false,
		"OFF":            false,
		"127.0.0.1:1":    true,
		"0.0.0.0:1":      true,
		"[::1]:1":        true,
		"nonsense-token": true, // validation, not RemoteOn, reports a bad address
	} {
		if got := (config.Config{RemoteListen: addr}).RemoteOn(); got != want {
			t.Errorf("RemoteOn(%q) = %v, want %v", addr, got, want)
		}
	}

	if !(config.Config{RemoteListen: "127.0.0.1:1"}).RemoteLoopback() || (config.Config{RemoteListen: ":1"}).RemoteLoopback() {
		t.Error("RemoteLoopback is wrong")
	}
}

func TestResolve_RemoteFromEnvironment(t *testing.T) {
	t.Parallel()

	env := map[string]string{
		config.EnvRemoteListen:   " 127.0.0.1:9443 ",
		config.EnvRemoteTLSCert:  "/etc/hub/c.pem",
		config.EnvRemoteTLSKey:   "/etc/hub/k.pem",
		config.EnvRemoteTLSProxy: "off",
	}

	cfg, err := config.Resolve(t.TempDir(), "", func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}

	if cfg.RemoteListen != "127.0.0.1:9443" || cfg.RemoteTLSCert != "/etc/hub/c.pem" || cfg.RemoteTLSKey != "/etc/hub/k.pem" || cfg.RemoteTLSProxy {
		t.Fatalf("cfg = %+v", cfg)
	}

	// Remote is off unless asked for.
	cfg, err = config.Resolve(t.TempDir(), "", func(string) string { return "" })
	if err != nil || cfg.RemoteOn() {
		t.Fatalf("default: %+v %v", cfg, err)
	}
}
