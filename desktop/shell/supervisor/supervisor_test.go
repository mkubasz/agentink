package supervisor_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/platform"
	"github.com/mkubasz/agentink/desktop/shell/supervisor"
)

func writeScript(t *testing.T, dir, body string) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the fake hub is a POSIX shell script")
	}

	bin := filepath.Join(dir, "agentinkd")
	if err := os.WriteFile(bin, []byte(body), 0o700); err != nil { //nolint:gosec // test script must be executable
		t.Fatal(err)
	}

	return bin
}

// startFake starts the fake hub. A script that was just written can still be held
// open for writing by a child another parallel test forked, and exec then fails
// with "text file busy"; the helper retries that, and only that.
func startFake(t *testing.T, dir, bin string) (*supervisor.Hub, error) {
	t.Helper()

	var (
		h   *supervisor.Hub
		err error
	)

	for range 50 {
		h, err = supervisor.Start(platform.Stub{Root: dir}, bin, dir)
		if err == nil || !strings.Contains(err.Error(), "text file busy") {
			return h, err
		}

		time.Sleep(20 * time.Millisecond)
	}

	return h, err
}

func TestStart_FailsWhenTheHubExitsBeforeReady(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	bin := writeScript(t, dir, "#!/bin/sh\nexit 1\n")

	if _, err := startFake(t, dir, bin); err == nil {
		t.Fatal("accepted a failed startup")
	}
}

func TestStart_ReadsTheReadyLineInBothFormsAndStopsTheHub(t *testing.T) {
	t.Parallel()

	for name, line := range map[string]string{
		"json":   `printf '{"event":"ready","shell_socket":"%s/web.sock"}\n' "$PWD"`,
		"legacy": `printf 'shell api at unix://%s/web.sock\n' "$PWD"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			bin := writeScript(t, dir, "#!/bin/sh\n"+line+"\nhead -c 200000 /dev/zero\nexec sleep 60\n")

			h, err := startFake(t, dir, bin)
			if err != nil {
				t.Fatal(err)
			}

			defer h.Close()

			if want := filepath.Join(dir, "web.sock"); h.Socket() != want {
				t.Fatalf("socket %q, want %q", h.Socket(), want)
			}

			h.Stop()

			select {
			case <-h.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("hub did not exit")
			}
		})
	}
}
