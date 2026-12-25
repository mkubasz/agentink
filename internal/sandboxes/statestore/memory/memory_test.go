package memory_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
)

func TestMemoryStore_Conformance(t *testing.T) {
	t.Parallel()

	conformance.RunStateStore(t, func(*testing.T) domain.Store { return memory.New() })
}
