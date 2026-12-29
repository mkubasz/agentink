package recordcheck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
	"github.com/mkubasz/agentink/internal/platform/redact"
	"github.com/mkubasz/agentink/internal/platform/specguard"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

const (
	// maxWords is how long a line of somebody's own words may be.
	maxWords = 500
	// maxEvidence and maxEvidenceFiles bound what the hub reads for one result.
	maxEvidence      = 10 << 20
	maxEvidenceFiles = 20
)

var errBadSeen = errors.New("recordcheck: not a result that was seen")

// seen completes a result that somebody saw in a browser or by hand: it needs a
// line about it and files that show it, and it is about the code of this moment.
func seen(ctx context.Context, at domain.SpecCheckout, row specguard.Row, cmd Command, data *domain.CheckRecordedData) error {
	words, err := words(cmd.Tail)

	switch {
	case row.Runnable():
		return fmt.Errorf("%w: ink runs %s itself: ink check run %s %s", errBadSeen, row.ID, data.SpecID, row.ID)
	case row.Place != specguard.PlaceLocal && row.Place != specguard.PlaceBrowser:
		return fmt.Errorf("%w: the owner starts %s (%s) and passes it in the panel", errBadSeen, row.ID, row.Where)
	case err != nil:
		return fmt.Errorf("%w: say in a line what was seen: %w", errBadSeen, err)
	case len(cmd.Evidence) == 0 || len(cmd.Evidence) > maxEvidenceFiles:
		return fmt.Errorf("%w: it needs 1 to %d files that show it", errBadSeen, maxEvidenceFiles)
	case cmd.Fingerprint != at.Tree.ID:
		return errCodeChanged
	}

	data.Tail, data.ExitCode = words, 0

	for _, path := range cmd.Evidence {
		file, err := evidence(ctx, at, path)
		if err != nil {
			return fmt.Errorf("%w: %s: %w", errBadSeen, path, err)
		}

		data.Evidence = append(data.Evidence, file)
	}

	return nil
}

// words is a line of somebody's own words, fit to be kept.
func words(s string) (string, error) {
	s = strings.TrimSpace(plaintext.Line(redact.Patterns(s)))
	if n := utf8.RuneCountInString(s); n == 0 || n > maxWords {
		return "", fmt.Errorf("it needs 1 to %d characters", maxWords)
	}

	return s, nil
}

// evidence reads a file that shows what was seen. It is in the checkout, because
// the hub reads no other file for a client, and it is no part of the code there:
// adding it would end every other result.
func evidence(ctx context.Context, at domain.SpecCheckout, path string) (api.CheckEvidence, error) {
	keep := fmt.Errorf("Fix: keep it under %s", filepath.Join(at.Root, filepath.FromSlash(specguard.Evidence), at.Spec.Summary.ID)+"/") //nolint:staticcheck // the line that ink prints

	if !filepath.IsAbs(path) {
		return api.CheckEvidence{}, errors.New("not an absolute path")
	}

	file, err := filepath.EvalSymlinks(path)
	if err != nil {
		return api.CheckEvidence{}, errors.New("there is no such file")
	}

	rel, err := filepath.Rel(at.Root, file)
	if err != nil || !filepath.IsLocal(rel) {
		return api.CheckEvidence{}, fmt.Errorf("it is outside the checkout\n%w", keep)
	}

	out := api.CheckEvidence{Path: filepath.ToSlash(rel)}

	counted, err := specguard.Counts(ctx, at.Root, at.Tree.ID, out.Path)
	if err != nil {
		return api.CheckEvidence{}, err //nolint:wrapcheck // it says what it did
	}

	if counted {
		return api.CheckEvidence{}, fmt.Errorf("it is part of the code, so every other result would end with it\n%w", keep)
	}

	out.Size, out.SHA256, err = digest(file)

	return out, err
}

func digest(path string) (int64, string, error) {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return 0, "", errors.New("not a file")
	}

	f, err := os.Open(path) //nolint:gosec // a file of the project's checkout
	if err != nil {
		return 0, "", errors.New("it cannot be read")
	}

	defer f.Close() //nolint:errcheck // only read

	h := sha256.New()

	size, err := io.Copy(h, io.LimitReader(f, maxEvidence+1))

	switch {
	case err != nil:
		return 0, "", errors.New("it cannot be read")
	case size == 0:
		return 0, "", errors.New("it is empty")
	case size > maxEvidence:
		return 0, "", fmt.Errorf("it is larger than %d MB", maxEvidence>>20)
	}

	return size, hex.EncodeToString(h.Sum(nil)), nil
}
