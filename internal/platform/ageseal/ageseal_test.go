package ageseal_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"filippo.io/age"

	"github.com/mkubasz/agentink/internal/platform/ageseal"
)

const pass = "correct horse battery staple"

var fast = ageseal.Options{WorkFactor: 10}

func seal(t *testing.T, s *ageseal.Sealer, plain string) []byte {
	t.Helper()

	var out bytes.Buffer

	w, err := s.Seal(&out)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(w, plain); err != nil {
		t.Fatal(err)
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	return out.Bytes()
}

func open(s *ageseal.Sealer, enc []byte) (string, error) {
	r, err := s.Open(bytes.NewReader(enc))
	if err != nil {
		return "", err
	}

	b, err := io.ReadAll(r)

	return string(b), err
}

func TestPassphrase_SealsOpensAndWrapsOneKeyPerSet(t *testing.T) {
	t.Parallel()

	s, err := ageseal.NewSealer([]byte(pass+"\n"), fast)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(s.WrappedKey(), "BEGIN AGE ENCRYPTED FILE") || strings.Contains(s.WrappedKey(), pass) {
		t.Fatalf("wrapped key %q", s.WrappedKey())
	}

	enc := seal(t, s, "plain secret content")
	if bytes.Contains(enc, []byte("plain secret content")) {
		t.Fatal("the plain text is in the sealed bytes")
	}

	// a later restore opens it with the passphrase and the manifest's wrapped key only
	opener, err := ageseal.OpenSet([]byte(pass), s.WrappedKey())
	if err != nil {
		t.Fatal(err)
	}

	if got, err := open(opener, enc); err != nil || got != "plain secret content" {
		t.Fatalf("%q %v", got, err)
	}

	if _, err := ageseal.OpenSet([]byte("another passphrase here"), s.WrappedKey()); !errors.Is(err, ageseal.ErrWrongKey) {
		t.Fatalf("wrong passphrase: %v", err)
	}
}

func TestIdentityKey(t *testing.T) {
	t.Parallel()

	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}

	s, err := ageseal.NewSealer([]byte(id.String()), fast)
	if err != nil || s.WrappedKey() != "" {
		t.Fatalf("%v wrapped %q", err, s.WrappedKey())
	}

	enc := seal(t, s, "x")

	opener, err := ageseal.OpenSet([]byte(id.String()), "")
	if err != nil {
		t.Fatal(err)
	}

	if got, err := open(opener, enc); err != nil || got != "x" {
		t.Fatalf("%q %v", got, err)
	}

	other, _ := age.GenerateHybridIdentity()

	wrong, err := ageseal.OpenSet([]byte(other.String()), "")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := open(wrong, enc); !errors.Is(err, ageseal.ErrWrongKey) {
		t.Fatalf("another identity opened the set: %v", err)
	}

	if _, err := ageseal.OpenSet([]byte(pass), ""); !errors.Is(err, ageseal.ErrWrongKey) {
		t.Fatalf("a passphrase opened an identity set: %v", err)
	}
}

func TestClassicX25519IdentityStillWorks(t *testing.T) {
	t.Parallel()

	id, err := age.GenerateX25519Identity() //nolint:staticcheck // the owner may hold a classic identity; both kinds must open sets
	if err != nil {
		t.Fatal(err)
	}

	s, err := ageseal.NewSealer([]byte(id.String()), fast)
	if err != nil {
		t.Fatal(err)
	}

	opener, err := ageseal.OpenSet([]byte(id.String()), "")
	if err != nil {
		t.Fatal(err)
	}

	if got, err := open(opener, seal(t, s, "classic")); err != nil || got != "classic" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestRefusals(t *testing.T) {
	t.Parallel()

	if _, err := ageseal.NewSealer(nil, fast); !errors.Is(err, ageseal.ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}

	if _, err := ageseal.NewSealer([]byte("short"), fast); !errors.Is(err, ageseal.ErrWeakPassphrase) {
		t.Fatalf("weak: %v", err)
	}

	if _, err := ageseal.NewSealer([]byte("AGE-SECRET-KEY-1NOTAKEY"), fast); err == nil {
		t.Fatal("a broken identity was accepted")
	}

	s, _ := ageseal.NewSealer([]byte(pass), fast)
	enc := seal(t, s, "hello")
	enc[len(enc)-3] ^= 0xff // authenticated encryption: a changed byte is not silently read

	if got, err := open(s, enc); err == nil {
		t.Fatalf("a tampered object was read: %q", got)
	}
}

func TestEveryObjectIsAFreshEncryption(t *testing.T) {
	t.Parallel()

	s, _ := ageseal.NewSealer([]byte(pass), fast)

	if bytes.Equal(seal(t, s, "same"), seal(t, s, "same")) {
		t.Fatal("two seals of the same bytes are identical")
	}
}
