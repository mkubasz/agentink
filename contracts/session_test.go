package contracts_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/contracts"
)

// TestSessionContracts_Examples validates the messages of the WebSocket session
// channel (INK-68, ADR 0067): every schema has valid and invalid examples.
func TestSessionContracts_Examples(t *testing.T) {
	t.Parallel()

	if len(contracts.SessionNames) == 0 {
		t.Fatal("no session contracts registered")
	}

	for _, name := range contracts.SessionNames {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			valid, _ := filepath.Glob(filepath.Join("examples", filepath.FromSlash(name), "*.json"))
			invalid, _ := filepath.Glob(filepath.Join("examples", filepath.FromSlash(name), "invalid", "*.json"))

			if len(valid) < 7 || len(invalid) < 5 {
				t.Fatalf("%s: want one valid example per message type (7) and at least 5 invalid, got %d/%d", name, len(valid), len(invalid))
			}

			for _, path := range valid {
				if err := contracts.Validate(name, readExample(t, path)); err != nil {
					t.Errorf("%s should be valid: %v", path, err)
				}
			}

			for _, path := range invalid {
				if err := contracts.Validate(name, readExample(t, path)); !errors.Is(err, contracts.ErrInvalid) {
					t.Errorf("%s should be invalid, got %v", path, err)
				}
			}
		})
	}
}

// TestSessionContracts_NoSecretOnTheWire keeps a credential out of every message:
// the token travels in the upgrade request, never in a body (ADR 0067).
func TestSessionContracts_NoSecretOnTheWire(t *testing.T) {
	t.Parallel()

	hello := []byte(`{"type":"hello","version":1,"client":{"kind":"client","name":"Tablet","device_id":"dev-1"},"profile":"default","token":"s3cret"}`)

	if err := contracts.Validate("session/v1/message", hello); !errors.Is(err, contracts.ErrInvalid) {
		t.Fatalf("a token field in hello was accepted: %v", err)
	}
}
