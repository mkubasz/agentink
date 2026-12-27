package provider

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// DefaultLookPath resolves a CLI binary on PATH, then in the usual per-user
// install locations (shared with the vault so both agree on availability).
func DefaultLookPath(bin string) (string, error) {
	if resolved, err := exec.LookPath(bin); err == nil {
		return resolved, nil
	}

	if strings.ContainsRune(bin, os.PathSeparator) {
		return "", exec.ErrNotFound
	}

	var candidates []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".pi", "agent", "bin", bin),
			filepath.Join(home, ".local", "bin", bin),
			filepath.Join(home, ".claude", "local", bin),
		)
	}

	candidates = append(candidates,
		filepath.Join("/opt/homebrew/bin", bin),
		filepath.Join("/usr/local/bin", bin),
	)

	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return c, nil
		}
	}

	return "", exec.ErrNotFound
}

// ValidateBaseURL rejects non-http(s) provider base URLs (vault patch + factory).
func ValidateBaseURL(raw string) error {
	// Allow {account_id} placeholder for Cloudflare Workers AI template URLs.
	candidate := strings.ReplaceAll(raw, "{account_id}", "account-placeholder")

	u, err := url.Parse(candidate)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: %q", ErrBadBaseURL, raw)
	}

	return nil
}

// IsLocalEndpoint reports whether raw points at a loopback host.
func IsLocalEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}

	h := strings.ToLower(u.Hostname())

	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}
