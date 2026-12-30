package arch_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A tunnel is a definition the owner writes (ADR 0079), so the code that runs one names no vendor. The
// ready definitions in contracts/examples/tunnel and the documents do.
func TestArch_NoTunnelVendorInCode(t *testing.T) {
	t.Parallel()

	read := 0

	for _, dir := range []string{"desktop/shell", "cmd/agentink-web"} {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}

				return nil
			}

			if strings.HasSuffix(path, "_test.go") {
				return nil
			}

			raw, err := os.ReadFile(path) //nolint:gosec // a source file under the repository
			if err != nil {
				return err
			}

			read++

			for _, vendor := range []string{"tailscale", "cloudflare", "ngrok", "cf-access"} {
				if bytes.Contains(bytes.ToLower(raw), []byte(vendor)) {
					t.Errorf("%s names %q; that belongs in a definition (contracts/examples/tunnel)", path, vendor)
				}
			}

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if read == 0 {
		t.Fatal("read no file")
	}
}
