package runbackup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mkubasz/agentink/internal/backups/domain"
)

// countingWriter counts the bytes written through it.
type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)

	return n, err //nolint:wrapcheck // a pass-through writer
}

// sealAll seals every staged part into dir (one file per part) and returns the manifest parts. The
// plain and the stored bytes are hashed while they stream, so the manifest describes exactly what was read.
func sealAll(staged []domain.StagedPart, sealer domain.Sealer, dir string) ([]domain.Part, error) {
	parts := make([]domain.Part, 0, len(staged))

	for _, sp := range staged {
		p, err := sealOne(sp, sealer, filepath.Join(dir, filepath.FromSlash(sp.Path)+domain.ObjectSuffix))
		if err != nil {
			return nil, err
		}

		parts = append(parts, p)
	}

	return parts, nil
}

func sealOne(sp domain.StagedPart, sealer domain.Sealer, dst string) (domain.Part, error) {
	src, err := sp.Open()
	if err != nil {
		return domain.Part{}, fmt.Errorf("runbackup: read %s: %w", sp.Path, err)
	}

	defer func() { _ = src.Close() }()

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return domain.Part{}, fmt.Errorf("runbackup: %w", err)
	}

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // a path under the run's own stage directory
	if err != nil {
		return domain.Part{}, fmt.Errorf("runbackup: %w", err)
	}

	storedHash, plainHash := sha256.New(), sha256.New()
	stored := &countingWriter{w: io.MultiWriter(f, storedHash)}

	w, err := sealer.Seal(stored)
	if err != nil {
		_ = f.Close()

		return domain.Part{}, fmt.Errorf("runbackup: seal %s: %w", sp.Path, err)
	}

	plainN, cerr := io.Copy(io.MultiWriter(w, plainHash), src)
	if err := errors.Join(cerr, w.Close(), f.Sync(), f.Close()); err != nil {
		return domain.Part{}, fmt.Errorf("runbackup: seal %s: %w", sp.Path, err)
	}

	return domain.Part{
		Path: sp.Path, Kind: sp.Kind, Size: stored.n, SHA256: hex.EncodeToString(storedHash.Sum(nil)),
		PlainSize: plainN, PlainSHA256: hex.EncodeToString(plainHash.Sum(nil)), Mode: uint32(sp.Mode.Perm()),
	}, nil
}

// putSet writes every sealed object, then the manifest last (the commit marker), then checks the
// stored sizes. It returns the bytes written.
func putSet(ctx context.Context, tg domain.Target, m domain.Manifest, manifest []byte, sealedDir string) (int64, error) {
	var total int64

	for _, p := range m.Parts {
		f, err := os.Open(filepath.Join(sealedDir, filepath.FromSlash(p.Path)+domain.ObjectSuffix)) //nolint:gosec // the run's own stage directory
		if err != nil {
			return 0, fmt.Errorf("runbackup: %w", err)
		}

		perr := tg.Put(ctx, domain.ObjectKey(m.ID, p), f)
		if err := errors.Join(perr, f.Close()); err != nil {
			return 0, fmt.Errorf("put %s: %w", p.Path, err)
		}

		total += p.Size
	}

	if err := tg.Put(ctx, domain.ManifestKey(m.ID), bytes.NewReader(manifest)); err != nil {
		return 0, fmt.Errorf("put manifest: %w", err)
	}

	for _, p := range m.Parts {
		info, err := tg.Stat(ctx, domain.ObjectKey(m.ID, p))
		if err != nil || info.Size != p.Size {
			return 0, fmt.Errorf("the target holds %s with the wrong size or not at all", p.Path)
		}
	}

	return total + int64(len(manifest)), nil
}
