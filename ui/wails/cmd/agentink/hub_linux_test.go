package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHubLifecycle(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agentink-service")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := startHub(bin, dir); err == nil {
		t.Fatal("accepted failed startup")
	}
	const script = `#!/bin/sh
printf 'browser panel at http://127.0.0.1:12345\n'
head -c 200000 /dev/zero
exec sleep 60
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	h, err := startHub(bin, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer h.close()
	if h.url != "http://127.0.0.1:12345/" {
		t.Fatal(h.url)
	}
	h.stop()
	select {
	case <-h.done:
	case <-time.After(5 * time.Second):
		t.Fatal("hub did not exit")
	}
}

func TestPanelURL(t *testing.T) {
	const prefix = "browser panel at http://127.0.0.1:"
	if got := panelURL(prefix + "32101"); got != "http://127.0.0.1:32101/" {
		t.Fatalf("unexpected URL %q", got)
	}
	for _, line := range []string{
		"browser panel at http://localhost:80", prefix + "0",
		prefix + "65536", prefix + "80@other.test", prefix + "80/path", "log " + prefix + "80",
	} {
		if panelURL(line) != "" {
			t.Errorf("accepted %q", line)
		}
	}
}
