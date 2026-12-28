package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func TestProfileOpener_ServesOnlyTheDefaultScope(t *testing.T) {
	t.Parallel()

	open := profileOpener(config.Config{DataDir: t.TempDir()}, slog.New(slog.DiscardHandler))

	_, err := open(context.Background(), tenancy.Scope{User: "owner", Profile: "work"})
	if !errors.Is(err, errScopeNotServed) {
		t.Fatalf("other scope: err = %v, want errScopeNotServed", err)
	}

	p, err := open(context.Background(), tenancy.DefaultScope())
	if err != nil {
		t.Fatalf("default scope: %v", err)
	}

	if p.store == nil || p.duck == nil || p.bus == nil || p.sse == nil {
		t.Fatalf("default profile is missing its stores: %+v", p)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("second close must be a no-op: %v", err)
	}
}
