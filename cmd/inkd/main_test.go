package main

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestRun_NonLoopbackHTTPListenFailsSynchronouslyWithoutHanging(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	sock := filepath.Join(tmp, "inkd.sock")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var stdout, stderr bytes.Buffer

	const toggleOff = "off"

	start := time.Now()
	code := run(ctx, []string{
		"--data", tmp,
		"--socket", sock,
		"--http-listen", "0.0.0.0:8090",
		"--webdav-listen", toggleOff,
		"--render", toggleOff,
		"--obsidian-backup", toggleOff,
		"--rex-bin", toggleOff,
	}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (stderr=%s)", code, stderr.String())
	}

	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("run took %v, want immediate failure", elapsed)
	}
}
