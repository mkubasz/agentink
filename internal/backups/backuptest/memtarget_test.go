package backuptest_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/backups/backuptest"
	"github.com/mkubasz/agentink/internal/backups/domain"
)

func TestMemTarget_Conformance(t *testing.T) {
	t.Parallel()

	backuptest.RunTargetConformance(t, func(*testing.T) domain.Target { return backuptest.NewMemTarget(domain.KindLocal) })
}
