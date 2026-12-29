package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
)

// ErrInvalidManifest wraps every problem found in a manifest.
var ErrInvalidManifest = errors.New("backups: invalid manifest")

// ManifestFormat is the only manifest format this binary writes and reads.
const ManifestFormat = 1

// CipherAge is the name of the cipher of every set (Q3 = C).
const CipherAge = "age"

// ManifestName is the object that commits a set: written last, read first.
const ManifestName = "manifest.json"

// ObjectSuffix is appended to a part's logical path to make its stored object key.
const ObjectSuffix = ".age"

// PartKind says what a part is.
type PartKind string

// The kinds of part.
const (
	PartFile     PartKind = "file"
	PartSettings PartKind = "settings"
	PartIndex    PartKind = "index"
	PartSchema   PartKind = "schema"
)

// Part is one object of a set. Size and SHA256 describe the stored (encrypted) bytes, so a part is
// verified before it is decrypted; PlainSize and PlainSHA256 verify the decryption.
type Part struct {
	Path        string   `json:"path"`
	Kind        PartKind `json:"kind"`
	Size        int64    `json:"size"`
	SHA256      string   `json:"sha256"`
	PlainSize   int64    `json:"plain_size"`
	PlainSHA256 string   `json:"plain_sha256"`
	Mode        uint32   `json:"mode,omitempty"`
}

// Cipher records how a set is sealed: the name and the owner's label of the key, never the key.
type Cipher struct {
	Name  string `json:"name"`
	KeyID string `json:"key_id"`
	// WrappedKey is the per-set age identity encrypted with the passphrase (age scrypt); empty when the key is itself an age identity.
	WrappedKey string `json:"wrapped_key,omitempty"`
}

// IndexStatus says whether a profile's index export is in the set.
type IndexStatus string

// The index statuses.
const (
	IndexOK      IndexStatus = "ok"
	IndexMissing IndexStatus = "missing"
	IndexFailed  IndexStatus = "failed"
)

// Column is one column of a table, as the index reports it.
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Table describes one table of a profile's index at the time of the export.
type Table struct {
	Name    string   `json:"name"`
	Rows    int64    `json:"rows"`
	Columns []Column `json:"columns"`
}

// IndexInfo records the export of one profile's index.
type IndexInfo struct {
	Status      IndexStatus `json:"status"`
	Note        string      `json:"note,omitempty"`
	Fingerprint string      `json:"fingerprint,omitempty"`
	Tables      []Table     `json:"tables,omitempty"`
}

// ProfileEntry lists one profile in a set.
type ProfileEntry struct {
	User    string    `json:"user"`
	Profile string    `json:"profile"`
	Index   IndexInfo `json:"index"`
}

// Manifest is manifest.json of a set.
type Manifest struct {
	Format        int            `json:"format"`
	ID            SetID          `json:"id"`
	CreatedAt     time.Time      `json:"created_at"`
	HubVersion    string         `json:"hub_version"`
	DuckDBVersion string         `json:"duckdb_version"`
	Cipher        Cipher         `json:"cipher"`
	Parts         []Part         `json:"parts"`
	Profiles      []ProfileEntry `json:"profiles"`
}

var (
	sha256Hex   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	partPathPat = regexp.MustCompile(`^(instance|users/[a-z0-9][a-z0-9-]{0,63}/profiles/[a-z0-9][a-z0-9-]{0,63})/.+$`)
)

// ObjectKey is where a part of set id is stored on a target.
func ObjectKey(id SetID, p Part) string { return string(id) + "/" + p.Path + ObjectSuffix }

// ManifestKey is where the manifest of set id is stored on a target.
func ManifestKey(id SetID) string { return string(id) + "/" + ManifestName }

// SafePartPath reports whether p is a clean relative logical path under instance/ or one profile's
// prefix, with no "." or ".." element and no backslash, so it can never leave a restore's root.
func SafePartPath(p string) bool {
	if !partPathPat.MatchString(p) || strings.ContainsAny(p, "\\\x00") || path.Clean(p) != p {
		return false
	}

	for _, el := range strings.Split(p, "/") {
		if el == "" || el == "." || el == ".." {
			return false
		}
	}

	return true
}

// Validate reports every problem at once, wrapped in ErrInvalidManifest.
func (m Manifest) Validate() error {
	var p []string

	if m.Format != ManifestFormat {
		p = append(p, fmt.Sprintf("format %d is not supported", m.Format))
	}

	if _, err := ParseSetID(string(m.ID)); err != nil {
		p = append(p, "id is not a set id")
	}

	if m.Cipher.Name != CipherAge || !keyIDPattern.MatchString(m.Cipher.KeyID) {
		p = append(p, "cipher must be age with a key id: sets are always encrypted")
	}

	if len(m.Parts) == 0 {
		p = append(p, "a set has at least one part")
	}

	seen := map[string]bool{}

	for _, part := range m.Parts {
		if msg := checkPart(part, seen); msg != "" {
			p = append(p, msg)
		}

		seen[part.Path] = true
	}

	if len(p) > 0 {
		return fmt.Errorf("%w: %s", ErrInvalidManifest, strings.Join(p, "; "))
	}

	return nil
}

// checkPart returns what is wrong with one part, or "".
func checkPart(part Part, seen map[string]bool) string {
	switch {
	case !SafePartPath(part.Path):
		return fmt.Sprintf("unsafe part path %q", part.Path)
	case seen[part.Path]:
		return fmt.Sprintf("duplicate part %q", part.Path)
	case !sha256Hex.MatchString(part.SHA256) || !sha256Hex.MatchString(part.PlainSHA256):
		return fmt.Sprintf("part %q has a bad checksum", part.Path)
	case part.Size < 0 || part.PlainSize < 0:
		return fmt.Sprintf("part %q has a negative size", part.Path)
	}

	return ""
}

// Encode is the canonical JSON of the manifest.
func (m Manifest) Encode() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}

	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("backups: encode manifest: %w", err)
	}

	return append(raw, '\n'), nil
}

// DecodeManifest reads and validates a manifest; unknown fields are refused.
func DecodeManifest(raw []byte) (Manifest, error) {
	var m Manifest

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrInvalidManifest, err)
	}

	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}

	return m, nil
}

// PartsFor lists the parts the scope covers. A profile scope never includes the instance part or
// another profile's parts.
func (m Manifest) PartsFor(s Scope) []Part {
	var out []Part

	for _, p := range m.Parts {
		if s.Covers(p.Path) {
			out = append(out, p)
		}
	}

	return out
}

// HasProfile reports whether the set holds a part for the profile of s (always true for the whole
// instance).
func (m Manifest) HasProfile(s Scope) bool {
	if s.IsInstance() {
		return true
	}

	for _, e := range m.Profiles {
		if e.User == s.User() && e.Profile == s.Profile() {
			return true
		}
	}

	return false
}
