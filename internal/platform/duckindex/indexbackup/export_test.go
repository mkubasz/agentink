package indexbackup

// FingerprintOf exposes the hashing of the DDL text, to prove that a changed DDL changes it.
func FingerprintOf(ddl string) string { return fingerprintOf(ddl) }

// ResetExpectedSchemaForTest clears the expected-schema cache for regression tests.
func ResetExpectedSchemaForTest() {
	expectedMu.Lock()
	expectedCols = nil
	expectedMu.Unlock()
}
