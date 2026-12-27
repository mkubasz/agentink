package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHubLifecycle(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "agentinkd")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := startHub(bin, dir); err == nil {
		t.Fatal("accepted failed startup")
	}
	const script = `#!/bin/sh
printf 'shell api at unix://%s/web.sock\n' "$PWD"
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
	if want := filepath.Join(dir, "web.sock"); h.socket != want {
		t.Fatalf("socket %q, want %q", h.socket, want)
	}
	h.stop()
	select {
	case <-h.done:
	case <-time.After(5 * time.Second):
		t.Fatal("hub did not exit")
	}
}

func TestShellSocket(t *testing.T) {
	const prefix = "shell api at unix://"
	if got := shellSocket(prefix + "/home/u/hub/web.sock"); got != "/home/u/hub/web.sock" {
		t.Fatalf("unexpected path %q", got)
	}
	for _, line := range []string{
		prefix + "relative/web.sock", prefix, "web api at http://127.0.0.1:80",
		"browser panel at http://127.0.0.1:80", "log " + prefix + "/x", prefix + "/x\r",
	} {
		if shellSocket(line) != "" {
			t.Errorf("accepted %q", line)
		}
	}
}
