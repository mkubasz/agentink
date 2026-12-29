// Package configstore reads and writes the backup settings file instance/backup.yaml and the run
// history instance/backup-history.jsonl, and builds the derived rows of the database mirror
// (INK-52, ADR 0051). The YAML is the source of truth; it holds secret references, never values.
package configstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
)

// Errors of the store.
var (
	// ErrNotConfigured says there is no settings file: the feature is not set up, which is not a boot error.
	ErrNotConfigured = errors.New("configstore: no backup settings file")
	// ErrInsecureMode says the file is readable by others; the hub refuses to use it.
	ErrInsecureMode = errors.New("configstore: the backup settings file must be mode 0600")
	// ErrInvalid wraps a file that does not decode or does not match its contract.
	ErrInvalid = errors.New("configstore: invalid backup settings file")
)

// maxFileBytes bounds the settings file.
const maxFileBytes = 1 << 20

// Store is the settings file at one path (layout.Instance.BackupSettings()).
type Store struct{ path string }

// New returns a store for the file at path.
func New(path string) *Store { return &Store{path: path} }

// Path is the file's path.
func (s *Store) Path() string { return s.path }

// Load reads, strictly decodes, contract-checks, defaults and validates the file. Every failure is
// loud and names the file; none of them repeats a value from it.
func (s *Store) Load() (domain.Settings, error) {
	info, err := os.Stat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return domain.Settings{}, ErrNotConfigured
	}

	if err != nil {
		return domain.Settings{}, fmt.Errorf("configstore: %w", err)
	}

	if info.Mode().Perm()&0o077 != 0 {
		return domain.Settings{}, fmt.Errorf("%w: %s is %o, run chmod 600", ErrInsecureMode, s.path, info.Mode().Perm())
	}

	raw, err := readLimited(s.path)
	if err != nil {
		return domain.Settings{}, err
	}

	return Decode(raw, s.path)
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // the hub's own settings path
	if err != nil {
		return nil, fmt.Errorf("configstore: %w", err)
	}

	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("configstore: %w", err)
	}

	if len(raw) > maxFileBytes {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", ErrInvalid, path, maxFileBytes)
	}

	return raw, nil
}

// Decode parses YAML text as settings (name labels the errors). It checks the JSON Schema contract
// first, so a literal credential or an unknown key is refused with the schema's words, then decodes
// strictly, fills the defaults and runs Validate.
func Decode(raw []byte, name string) (domain.Settings, error) {
	var generic any
	if err := yaml.Unmarshal(raw, &generic); err != nil {
		return domain.Settings{}, fmt.Errorf("%w: %s: %w", ErrInvalid, name, err)
	}

	doc, err := json.Marshal(generic)
	if err != nil {
		return domain.Settings{}, fmt.Errorf("%w: %s: %w", ErrInvalid, name, err)
	}

	if err := contracts.Validate("backups/config/v1/config", doc); err != nil {
		return domain.Settings{}, fmt.Errorf("%w: %s: %w", ErrInvalid, name, redactContract(err))
	}

	var settings domain.Settings

	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)

	if err := dec.Decode(&settings); err != nil {
		return domain.Settings{}, fmt.Errorf("%w: %s: %w", ErrInvalid, name, err)
	}

	settings = settings.WithDefaults()
	if err := settings.Validate(); err != nil {
		return domain.Settings{}, fmt.Errorf("%s: %w", name, err)
	}

	return settings, nil
}

// redactContract keeps a schema error from echoing the offending value: the JSON Schema library
// prints "got <value>" for some failures, and the value might be a credential typed in by mistake.
func redactContract(error) error {
	return errors.New("does not match the backups config contract (a credential must be a secret:env|file|pm: reference; run `agentink-cli backup config validate` for the field)")
}

// Save validates the settings (a missing key is an error, never a plain set) and writes the file
// atomically with mode 0600.
func (s *Store) Save(settings domain.Settings) error {
	settings = settings.WithDefaults()
	if err := settings.Validate(); err != nil {
		return err //nolint:wrapcheck // the domain's own error
	}

	raw, err := yaml.Marshal(settings)
	if err != nil {
		return fmt.Errorf("configstore: encode: %w", err)
	}

	// Round trip through the same checks as Load, so the file written is a file that loads.
	if _, err := Decode(raw, s.path); err != nil {
		return err
	}

	if err := atomicfile.Write(s.path, raw); err != nil {
		return fmt.Errorf("configstore: %w", err)
	}

	return nil
}
