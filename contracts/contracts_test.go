package contracts_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/contracts"
)

func TestContracts_Examples(t *testing.T) {
	t.Parallel()

	for _, name := range contracts.Names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			valid, _ := filepath.Glob(filepath.Join("examples", name, "*.json"))
			invalid, _ := filepath.Glob(filepath.Join("examples", name, "invalid", "*.json"))

			if len(valid) == 0 || len(invalid) == 0 {
				t.Fatalf("%s: want at least one valid and one invalid example, got %d/%d", name, len(valid), len(invalid))
			}

			for _, path := range valid {
				doc, err := os.ReadFile(path) //nolint:gosec // test fixture path from Glob
				if err != nil {
					t.Fatal(err)
				}

				if err := contracts.Validate(name, doc); err != nil {
					t.Errorf("%s should be valid: %v", path, err)
				}
			}

			for _, path := range invalid {
				doc, err := os.ReadFile(path) //nolint:gosec // test fixture path from Glob
				if err != nil {
					t.Fatal(err)
				}

				if err := contracts.Validate(name, doc); !errors.Is(err, contracts.ErrInvalid) {
					t.Errorf("%s should be invalid, got %v", path, err)
				}
			}
		})
	}
}

func TestContracts_UnknownNameAndBadJSON(t *testing.T) {
	t.Parallel()

	if err := contracts.Validate("nope", []byte(`{}`)); err == nil {
		t.Fatal("unknown contract accepted")
	}

	if err := contracts.Validate(contracts.Event, []byte(`{not json`)); !errors.Is(err, contracts.ErrInvalid) {
		t.Fatalf("bad JSON: err = %v", err)
	}
}

func TestContracts_EventPayloadsAreStrict(t *testing.T) {
	t.Parallel()

	for _, name := range contracts.EventNames {
		raw, err := contracts.Schemas.ReadFile(name + ".schema.json")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		if !bytes.Contains(raw, []byte(`"x-event-type"`)) {
			t.Errorf("%s: missing x-event-type", name)
		}
	}

	// An unknown field is a wire change and must be refused until versioned.
	if err := contracts.Validate("events/hosts/v1/host-revoked", []byte(`{"name":"vps-1","extra":1}`)); !errors.Is(err, contracts.ErrInvalid) {
		t.Fatalf("extra field accepted: %v", err)
	}

	if err := contracts.Validate("events/hosts/v1/host-revoked", []byte(`{"name":"vps-1"}`)); err != nil {
		t.Fatalf("valid payload refused: %v", err)
	}
}
