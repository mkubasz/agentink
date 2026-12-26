package mission_test

import (
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/eventgolden"
)

func TestGolden_MissionEvents(t *testing.T) {
	t.Parallel()

	const id = "01JX0000000000000000000001"

	eventgolden.Check(t, "events/agents/v1/mission-running", "mission-running", mission.MissionRunningData{
		MissionID: id, RuntimeKind: "rex", Handle: map[string]string{"block": "block:7"},
		AgentSessionID: "sess-1", StartCommit: "7198e95", StartDirty: 2, Skipped: []string{"skill-x"},
	})

	eventgolden.Check(t, "events/agents/v1/mission-finished", "mission-finished", mission.MissionFinishedData{
		MissionID: id, ExitCode: 0, Trace: &runtime.RunTrace{TraceID: "t1", Turns: 3, DurationMS: 1200},
		EndState: mission.EndState{EndCommit: "abc1234", EndDirty: 1},
	})

	code := 2

	eventgolden.Check(t, "events/agents/v1/mission-failed", "mission-failed", mission.MissionFailedData{
		MissionID: id, ExitCode: &code, Reason: "agent exited", EndUnconfirmed: true,
		EndState: mission.EndState{EndCommit: "abc1234"},
	})

	eventgolden.Check(t, "events/agents/v1/mission-stopped", "mission-stopped", mission.MissionStoppedData{
		MissionID: id, Reason: "stopped by owner",
	})
}
