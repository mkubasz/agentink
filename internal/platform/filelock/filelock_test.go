package filelock_test

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/filelock"
)

func TestTry_OneAtATime(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "new", "data.lock")

	first, err := filelock.Try(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := filelock.Try(path); !errors.Is(err, filelock.ErrHeld) {
		t.Fatalf("the second got %v, want ErrHeld", err)
	}

	waited := make(chan error, 1)

	go func() {
		f, err := filelock.Take(path)
		if err == nil {
			err = f.Close()
		}

		waited <- err
	}()

	select {
	case err := <-waited:
		t.Fatalf("Take did not wait: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	if err := <-waited; err != nil {
		t.Fatal(err)
	}
}

func TestClose_UnlocksEvenWhileDupDescriptorExists(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "inkd.lock")

	first, err := filelock.Try(path)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a forked child holding a duplicate descriptor to the same open file
	// description before execve closes O_CLOEXEC fds.
	dupFD, err := syscall.Dup(int(first.Fd()))
	if err != nil {
		_ = first.Close()

		t.Fatal(err)
	}

	defer func() { _ = syscall.Close(dupFD) }()

	if err := first.Close(); err != nil {
		t.Fatalf("first.Close: %v", err)
	}

	second, err := filelock.Try(path)
	if err != nil {
		t.Fatalf("Try after Close with dup fd still open: %v", err)
	}

	if err := second.Close(); err != nil {
		t.Fatalf("second.Close: %v", err)
	}
}
