package rex_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testFlagModel        = "--model"
	testModelOpus        = "opus"
	testShellZsh         = "zsh"
	testShellBash        = "bash"
	testSourceProcess    = "process"
	testRexMethodProcess = "process"
	testProjectDemo      = "demo"
	testProject          = "agentink"
	testProfileAgy       = "agy"
	testKeyRexBlock      = "rex_block"
)

func mustApplyMission(t *testing.T, m *mission.Missions, evType, id string, at time.Time, payload any) {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	env := eventlog.Envelope{
		ID:      eventlog.NewID(at),
		Type:    evType,
		At:      at,
		Project: testProject,
		Subject: "mission/" + id,
		Rev:     1,
		Data:    raw,
	}
	if err := m.Apply(env); err != nil {
		t.Fatalf("Apply %s: %v", evType, err)
	}
}
