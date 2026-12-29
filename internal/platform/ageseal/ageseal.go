// Package ageseal is the one place that touches filippo.io/age (INK-52, ADR 0050 decision 5). It
// seals and opens the parts of a backup set. The key is an age identity ("AGE-SECRET-KEY-1...") or
// a passphrase. With a passphrase, a fresh identity is made per set and wrapped with the passphrase
// once (one scrypt per set, not one per object); the wrapped form goes in the manifest.
package ageseal

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"filippo.io/age"
)

// Errors of the package. None of them carries key material.
var (
	// ErrNoKey says no key was given: sets are never written unencrypted.
	ErrNoKey = errors.New("ageseal: no key: sets are always encrypted")
	// ErrWeakPassphrase says a passphrase is too short to protect a set.
	ErrWeakPassphrase = errors.New("ageseal: the passphrase is shorter than 12 characters; use a longer one or an age identity")
	// ErrWrongKey says the key does not open this set.
	ErrWrongKey = errors.New("ageseal: the key does not open this set")
)

// MinPassphraseLen is the shortest passphrase accepted.
const MinPassphraseLen = 12

// DefaultWorkFactor is the scrypt work factor of age's passphrase recipient.
const DefaultWorkFactor = 18

// Options tune the sealer; the zero value is the secure default.
type Options struct {
	// WorkFactor is the log2 scrypt cost of wrapping a passphrase; 0 means DefaultWorkFactor. Tests lower it.
	WorkFactor int
}

const identityPrefix = "AGE-SECRET-KEY-"

// Sealer seals and opens the objects of one set.
type Sealer struct {
	recipient  age.Recipient
	identity   age.Identity
	wrappedKey string
}

func isIdentity(key []byte) bool {
	return strings.HasPrefix(strings.TrimSpace(string(key)), identityPrefix)
}

// NewSealer builds the sealer of a new set from the key: an age identity, or a passphrase (then a
// per-set identity is generated and wrapped). The key bytes are not retained.
func NewSealer(key []byte, opt Options) (*Sealer, error) {
	key = trimKey(key)
	if len(key) == 0 {
		return nil, ErrNoKey
	}

	if isIdentity(key) {
		id, rec, err := parseIdentity(string(key))
		if err != nil {
			return nil, err
		}

		return &Sealer{recipient: rec, identity: id}, nil
	}

	if len(key) < MinPassphraseLen {
		return nil, ErrWeakPassphrase
	}

	set, err := age.GenerateHybridIdentity() // post-quantum hybrid, the identity age recommends
	if err != nil {
		return nil, fmt.Errorf("ageseal: generate set key: %w", err)
	}

	wrapped, err := wrap(set.String(), key, opt)
	if err != nil {
		return nil, err
	}

	return &Sealer{recipient: set.Recipient(), identity: set, wrappedKey: wrapped}, nil
}

// OpenSet builds the opener of an existing set from the key and the manifest's wrapped key (empty
// when the set was sealed to an age identity).
func OpenSet(key []byte, wrappedKey string) (*Sealer, error) {
	key = trimKey(key)
	if len(key) == 0 {
		return nil, ErrNoKey
	}

	if wrappedKey == "" {
		if !isIdentity(key) {
			return nil, fmt.Errorf("%w: the set was sealed to an age identity, not a passphrase", ErrWrongKey)
		}

		id, rec, err := parseIdentity(string(key))
		if err != nil {
			return nil, err
		}

		return &Sealer{recipient: rec, identity: id}, nil
	}

	if isIdentity(key) {
		return nil, fmt.Errorf("%w: the set was sealed with a passphrase", ErrWrongKey)
	}

	id, rec, err := unwrap(wrappedKey, key)
	if err != nil {
		return nil, err
	}

	return &Sealer{recipient: rec, identity: id, wrappedKey: wrappedKey}, nil
}

// parseIdentity reads an age identity of either kind: the post-quantum hybrid ("AGE-SECRET-KEY-PQ-1...")
// or the classic X25519 one ("AGE-SECRET-KEY-1...").
func parseIdentity(s string) (age.Identity, age.Recipient, error) {
	if strings.HasPrefix(s, "AGE-SECRET-KEY-PQ-1") {
		id, err := age.ParseHybridIdentity(s)
		if err != nil {
			return nil, nil, fmt.Errorf("ageseal: the age identity does not parse: %w", err)
		}

		return id, id.Recipient(), nil
	}

	id, err := age.ParseX25519Identity(s)
	if err != nil {
		return nil, nil, fmt.Errorf("ageseal: the age identity does not parse: %w", err)
	}

	return id, id.Recipient(), nil
}

func trimKey(key []byte) []byte { return []byte(strings.TrimSpace(string(key))) }

// WrappedKey is what the manifest records; empty for an age identity key.
func (s *Sealer) WrappedKey() string { return s.wrappedKey }

// Seal returns a writer whose output is the encrypted form written to dst; Close finishes the stream.
func (s *Sealer) Seal(dst io.Writer) (io.WriteCloser, error) {
	w, err := age.Encrypt(dst, s.recipient)
	if err != nil {
		return nil, fmt.Errorf("ageseal: %w", err)
	}

	return w, nil
}

// Open returns a reader of the plain bytes of an encrypted src. A wrong key fails when the header is read.
func (s *Sealer) Open(src io.Reader) (io.Reader, error) {
	r, err := age.Decrypt(src, s.identity)
	if err != nil {
		var noMatch *age.NoIdentityMatchError
		if errors.As(err, &noMatch) {
			return nil, ErrWrongKey
		}

		return nil, fmt.Errorf("ageseal: %w", err)
	}

	return r, nil
}
