package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/layout"
)

func TestApplyStagedRestore_NothingStagedIsANoOp(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	if err := applyStagedRestore(config.Config{DataDir: data}, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}

	entries, _ := os.ReadDir(data)
	if len(entries) != 0 {
		t.Fatalf("a hub with nothing staged wrote into the data directory: %v", entries)
	}
}

func TestApplyStagedRestore_ADamagedStageStopsTheHubAndKeepsTheData(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	root := layout.RestorePendingDir(data)

	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "pending.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := applyStagedRestore(config.Config{DataDir: data}, slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("a damaged staged restore did not stop the start")
	}

	if _, err := os.Stat(filepath.Join(root, "failed.json")); err != nil {
		t.Fatalf("the failure was not recorded: %v", err)
	}

	// the next start is not stuck on the same file
	if err := applyStagedRestore(config.Config{DataDir: data}, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
}
