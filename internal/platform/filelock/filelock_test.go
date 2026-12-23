package filelock_test

import (
	"errors"
	"path/filepath"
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
