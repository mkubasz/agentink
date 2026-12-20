package hostpb_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `just proto` writes host.sha256 beside the code: one line for host.proto and
// one for each generated file. So a forgotten `just proto` and an edit by hand
// both show here, and the gate needs no protoc.
func TestHostProto_GeneratedCodeIsCurrent(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("host.sha256")
	if err != nil {
		t.Fatalf("%v: run `just proto`", err)
	}

	listed := map[string]string{}

	for line := range strings.Lines(string(raw)) {
		sum, name, ok := strings.Cut(strings.TrimSpace(line), "  ")
		if !ok {
			t.Fatalf("host.sha256: bad line %q", line)
		}

		listed[name] = sum
	}

	want := []string{"contracts/host.proto", "internal/platform/hostpb/host.pb.go", "internal/platform/hostpb/host_grpc.pb.go"}
	if len(listed) != len(want) {
		t.Fatalf("host.sha256 lists %d files, want %d", len(listed), len(want))
	}

	for _, name := range want {
		body, err := os.ReadFile(filepath.Join("..", "..", "..", name)) //nolint:gosec // one of the three names above
		if err != nil {
			t.Fatal(err)
		}

		sum := sha256.Sum256(body)
		if got := hex.EncodeToString(sum[:]); got != listed[name] {
			t.Errorf("%s does not match host.sha256: run `just proto`", name)
		}
	}
}
