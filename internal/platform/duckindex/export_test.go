package duckindex

import (
	"context"
	"slices"
)

// ExecForTest runs a statement on the live handle, to make the drift the verify tests look for.
func ExecForTest(ctx context.Context, idx *Index, query string) error {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	_, err := idx.db.ExecContext(ctx, query)

	return err
}

// FingerprintWithExtraColumn is the fingerprint of the DDL with one more column in its first table.
func FingerprintWithExtraColumn() string {
	changed := slices.Clone(indexTables)
	changed[0].ddl += "\n-- extra column"

	return fingerprintOf(changed)
}
