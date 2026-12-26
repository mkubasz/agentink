package activity

import (
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

func BenchmarkDecideActivityState(b *testing.B) {
	current := ActivityState{State: ActivityWorking, Since: t0}
	record := at(api.ActivityTurnEnd, 1)

	b.ReportAllocs()

	for b.Loop() {
		DecideActivityState(current, record)
	}
}

func BenchmarkFoldActivityState(b *testing.B) {
	kinds := [...]string{api.ActivityPrompt, api.ActivityToolStart, api.ActivityToolEnd, api.ActivityTurnEnd}
	records := make([]api.MissionActivity, 1000)

	for i := range records {
		records[i] = at(kinds[i%len(kinds)], i)
	}

	b.ReportAllocs()

	for b.Loop() {
		FoldActivityState(records)
	}

	b.ReportMetric(float64(len(records)), "records/op")
}
