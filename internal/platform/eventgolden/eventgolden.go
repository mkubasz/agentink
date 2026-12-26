// Package eventgolden freezes the wire shape of an integration event (ADR
// 0053): a test marshals the payload, validates it against its
// contracts/events/<context>/v1 schema and compares it byte for byte with a
// testdata/<name>.golden.json file. Set UPDATE_EVENT_GOLDEN=1 to rewrite the
// files after a deliberate, versioned change.
package eventgolden

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/contracts"
)

// Check marshals payload, validates it against the named events contract and
// compares it with testdata/<golden>.golden.json of the calling package.
func Check(t *testing.T, contract, golden string, payload any) {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal %s: %v", golden, err)
	}

	if err := contracts.Validate(contract, raw); err != nil {
		t.Fatalf("%s does not match %s: %v", golden, contract, err)
	}

	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		t.Fatalf("indent %s: %v", golden, err)
	}

	pretty.WriteByte('\n')

	path := filepath.Join("testdata", golden+".golden.json")

	if os.Getenv("UPDATE_EVENT_GOLDEN") == "1" {
		if err := os.MkdirAll("testdata", 0o750); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, pretty.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(path) //nolint:gosec // fixture path built from a test-chosen name
	if err != nil {
		t.Fatalf("read golden %s (UPDATE_EVENT_GOLDEN=1 creates it): %v", path, err)
	}

	if !bytes.Equal(want, pretty.Bytes()) {
		t.Fatalf("wire shape of %s changed (published events are frozen, ADR 0053; add a schema_version and an upcaster instead)\nwant:\n%s\ngot:\n%s", golden, want, pretty.Bytes())
	}
}
