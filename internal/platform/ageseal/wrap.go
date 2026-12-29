package ageseal

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"filippo.io/age"
	"filippo.io/age/armor"
)

// wrap encrypts the text of a per-set identity with the passphrase and returns it armored.
func wrap(identity string, passphrase []byte, opt Options) (string, error) {
	rec, err := age.NewScryptRecipient(string(passphrase))
	if err != nil {
		return "", fmt.Errorf("ageseal: passphrase: %w", err)
	}

	factor := opt.WorkFactor
	if factor == 0 {
		factor = DefaultWorkFactor
	}

	rec.SetWorkFactor(factor)

	var out bytes.Buffer

	aw := armor.NewWriter(&out)

	w, err := age.Encrypt(aw, rec)
	if err != nil {
		return "", fmt.Errorf("ageseal: wrap: %w", err)
	}

	_, werr := io.WriteString(w, identity)
	if err := errors.Join(werr, w.Close(), aw.Close()); err != nil {
		return "", fmt.Errorf("ageseal: wrap: %w", err)
	}

	return out.String(), nil
}

// unwrap reverses wrap. A wrong passphrase is ErrWrongKey.
func unwrap(wrapped string, passphrase []byte) (age.Identity, age.Recipient, error) {
	ident, err := age.NewScryptIdentity(string(passphrase))
	if err != nil {
		return nil, nil, fmt.Errorf("ageseal: passphrase: %w", err)
	}

	ident.SetMaxWorkFactor(DefaultWorkFactor + 2)

	r, err := age.Decrypt(armor.NewReader(bytes.NewReader([]byte(wrapped))), ident)
	if err != nil {
		return nil, nil, ErrWrongKey
	}

	raw, err := io.ReadAll(io.LimitReader(r, 4096))
	if err != nil {
		return nil, nil, ErrWrongKey
	}

	id, rec, err := parseIdentity(string(raw))
	if err != nil {
		return nil, nil, ErrWrongKey
	}

	return id, rec, nil
}
