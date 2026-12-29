package contracts_test

import (
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/contracts"
)

// TestBackupContracts_Examples validates the backup contracts of INK-52 (ADR 0050, 0051): every
// schema has valid and invalid examples.
func TestBackupContracts_Examples(t *testing.T) {
	t.Parallel()

	for _, name := range contracts.BackupNames {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			checkExamples(t, name, 1, 1)
		})
	}
}

// TestBackupContracts_EverySchemaIsRegistered keeps the list and the files in step.
func TestBackupContracts_EverySchemaIsRegistered(t *testing.T) {
	t.Parallel()

	var onDisk []string

	err := fs.WalkDir(contracts.Schemas, "backups", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".schema.json") {
			return err
		}

		onDisk = append(onDisk, strings.TrimSuffix(path, ".schema.json"))

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	slices.Sort(onDisk)

	registered := slices.Clone(contracts.BackupNames)
	slices.Sort(registered)

	if !slices.Equal(onDisk, registered) {
		t.Fatalf("schemas on disk %v != registered %v", onDisk, registered)
	}
}

// TestBackupContracts_NoSecretValueAndNoPlainMode: a literal credential and a switch that turns
// encryption off are refused by the config contract (Q3 = C, ADR 0051).
func TestBackupContracts_NoSecretValueAndNoPlainMode(t *testing.T) {
	t.Parallel()

	for name, doc := range map[string]string{
		"literal s3 key":     `{"targets":{"s3":{"enabled":true,"access_key":"AKIA123"}},"encryption":{"key":"secret:env:K","key_id":"a"}}`,
		"literal sftp key":   `{"targets":{"sftp":{"enabled":true,"auth":{"private_key":"-----BEGIN"}}},"encryption":{"key":"secret:env:K","key_id":"a"}}`,
		"missing encryption": `{"targets":{"local":{"enabled":true}}}`,
		"encryption off":     `{"targets":{"local":{"enabled":true}},"encryption":{"enabled":false,"key":"secret:env:K","key_id":"a"}}`,
	} {
		if err := contracts.Validate("backups/config/v1/config", []byte(doc)); !errors.Is(err, contracts.ErrInvalid) {
			t.Errorf("%s was accepted: %v", name, err)
		}
	}
}
