package domain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// maxManifestBytes bounds how much of an object is read as a manifest.
const maxManifestBytes = 8 << 20

// ReadManifest reads and validates the manifest of set id on t, or ErrNotFound when the set is
// absent or was never committed.
func ReadManifest(ctx context.Context, t Target, id SetID) (Manifest, error) {
	rc, err := t.Get(ctx, ManifestKey(id))
	if err != nil {
		return Manifest{}, fmt.Errorf("backups: manifest of %s: %w", id, err)
	}

	defer func() { _ = rc.Close() }()

	raw, err := io.ReadAll(io.LimitReader(rc, maxManifestBytes))
	if err != nil {
		return Manifest{}, fmt.Errorf("backups: read manifest of %s: %w", id, err)
	}

	m, err := DecodeManifest(raw)
	if err != nil {
		return Manifest{}, err
	}

	if m.ID != id {
		return Manifest{}, fmt.Errorf("%w: manifest names set %s, found under %s", ErrInvalidManifest, m.ID, id)
	}

	return m, nil
}

// SetInfo is one committed set on a target.
type SetInfo struct {
	ID       SetID
	Manifest Manifest
}

// ListSets returns the committed sets of t, newest first. A directory without a manifest is an
// incomplete set and is not listed; a manifest that does not validate is skipped and reported in
// the joined error beside the sets that did load.
func ListSets(ctx context.Context, t Target) ([]SetInfo, error) {
	objs, err := t.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("backups: list %s: %w", t.Kind(), err)
	}

	var (
		sets []SetInfo
		errs []error
	)

	for _, o := range objs {
		raw, ok := strings.CutSuffix(o.Key, "/"+ManifestName)
		if !ok {
			continue
		}

		id, err := ParseSetID(raw)
		if err != nil {
			continue
		}

		m, err := ReadManifest(ctx, t, id)
		if err != nil {
			errs = append(errs, err)

			continue
		}

		sets = append(sets, SetInfo{ID: id, Manifest: m})
	}

	slices.SortFunc(sets, func(a, b SetInfo) int { return strings.Compare(string(b.ID), string(a.ID)) })

	return sets, errors.Join(errs...)
}

// IncompleteSets lists the set ids that have objects but no manifest (a crashed run).
func IncompleteSets(ctx context.Context, t Target) ([]SetID, error) {
	objs, err := t.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("backups: list %s: %w", t.Kind(), err)
	}

	committed := map[SetID]bool{}
	seen := map[SetID]bool{}

	for _, o := range objs {
		head, _, found := strings.Cut(o.Key, "/")
		if !found {
			continue
		}

		id, err := ParseSetID(head)
		if err != nil {
			continue
		}

		seen[id] = true

		if o.Key == ManifestKey(id) {
			committed[id] = true
		}
	}

	var out []SetID

	for id := range seen {
		if !committed[id] {
			out = append(out, id)
		}
	}

	slices.Sort(out)

	return out, nil
}

// DeleteSet removes a set from t, manifest first so a half-deleted set is never listed as a set.
func DeleteSet(ctx context.Context, t Target, id SetID) error {
	if err := t.Delete(ctx, ManifestKey(id)); err != nil {
		return fmt.Errorf("backups: delete manifest of %s: %w", id, err)
	}

	objs, err := t.List(ctx, string(id)+"/")
	if err != nil {
		return fmt.Errorf("backups: list set %s: %w", id, err)
	}

	var errs []error

	for _, o := range objs {
		errs = append(errs, t.Delete(ctx, o.Key))
	}

	return errors.Join(errs...)
}
