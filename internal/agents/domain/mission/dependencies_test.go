package mission_test

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	depIDRun    = "M_RUN"
	depIDFin    = "M_FIN"
	depIDDirty  = "M_DIRTY"
	depIDUnsure = "M_UNSURE"
	depIDFail   = "M_FAIL"
	depIDStop   = "M_STOP"
	depIDWT1    = "M_WT1"
	depIDWT2    = "M_WT2"
	depIDOther  = "M_OTHER"
	depIDHost   = "M_HOST"
	depIDCycleA = "M_CYCLE_A"
	depIDCycleB = "M_CYCLE_B"
	depTestProj = "demo"
)

func dependencyTestLookup() func(string) (api.MissionView, bool) {
	views := map[string]api.MissionView{
		depIDRun:    {MissionID: depIDRun, Project: depTestProj, Status: mission.MissionStatusRunning},
		depIDFin:    {MissionID: depIDFin, Project: depTestProj, Status: mission.MissionStatusFinished, EndCommit: "abc123", EndDirty: 0},
		depIDDirty:  {MissionID: depIDDirty, Project: depTestProj, Status: mission.MissionStatusFinished, EndCommit: "abc123", EndDirty: 1},
		depIDUnsure: {MissionID: depIDUnsure, Project: depTestProj, Status: mission.MissionStatusFinished, EndCommit: "abc123", EndUnconfirmed: true},
		depIDFail:   {MissionID: depIDFail, Project: depTestProj, Status: mission.MissionStatusFailed},
		depIDStop:   {MissionID: depIDStop, Project: depTestProj, Status: mission.MissionStatusStopped},
		depIDWT1:    {MissionID: depIDWT1, Project: depTestProj, Status: mission.MissionStatusRunning, Worktree: &api.MissionWorktree{Dir: "/wt/1", Branch: "agentink/M_WT1"}},
		depIDWT2:    {MissionID: depIDWT2, Project: depTestProj, Status: mission.MissionStatusRunning, Worktree: &api.MissionWorktree{Dir: "/wt/2", Branch: "agentink/M_WT2"}},
		depIDOther:  {MissionID: depIDOther, Project: "other", Status: mission.MissionStatusRunning},
		depIDHost:   {MissionID: depIDHost, Project: depTestProj, Status: mission.MissionStatusRunning, Host: testHost},
		depIDCycleA: {MissionID: depIDCycleA, Project: depTestProj, Status: mission.MissionStatusQueued, DependsOn: []string{depIDCycleB}},
		depIDCycleB: {MissionID: depIDCycleB, Project: depTestProj, Status: mission.MissionStatusQueued, DependsOn: []string{depIDCycleA}},
	}

	return func(id string) (api.MissionView, bool) {
		v, ok := views[id]

		return v, ok
	}
}

func TestDecideQueue_DependenciesAndNoHeadOfLineStarvation(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 30, 22, 0, 0, 0, time.UTC)
	lookup := dependencyTestLookup()

	runDependencyValidationCases(t, now, lookup)
	runDecideQueueStarvationCases(t, now, lookup)
}

func runDependencyValidationCases(t *testing.T, now time.Time, lookup func(string) (api.MissionView, bool)) {
	t.Helper()

	future := now.Add(2 * time.Hour)

	valCases := []struct {
		name    string
		in      mission.DependencyCheckInput
		wantErr error
	}{
		{"host combined with depends_on refused 422", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, Host: testHost, DependsOn: []string{depIDRun}, Lookup: lookup}, mission.ErrHostQueueUnsupported},
		{"host combined with not_before refused 422", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, Host: testHost, NotBefore: &future, Lookup: lookup}, mission.ErrHostQueueUnsupported},
		{"unknown parent refused", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, DependsOn: []string{"NOPE"}, Lookup: lookup}, mission.ErrInvalidDependency},
		{"self dependency refused", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, DependsOn: []string{"C"}, Lookup: lookup}, mission.ErrInvalidDependency},
		{"cycle refused", mission.DependencyCheckInput{MissionID: depIDCycleA, Project: depTestProj, DependsOn: []string{depIDCycleB}, Lookup: lookup}, mission.ErrInvalidDependency},
		{"cross-project parent refused", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, DependsOn: []string{depIDOther}, Lookup: lookup}, mission.ErrInvalidDependency},
		{"remote host parent refused", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, DependsOn: []string{depIDHost}, Lookup: lookup}, mission.ErrInvalidDependency},
		{"failed parent refused", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, DependsOn: []string{depIDFail}, Lookup: lookup}, mission.ErrInvalidDependency},
		{"dirty finished parent refused", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, DependsOn: []string{depIDDirty}, Lookup: lookup}, mission.ErrInvalidDependency},
		{"unconfirmed parent refused", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, DependsOn: []string{depIDUnsure}, Lookup: lookup}, mission.ErrInvalidDependency},
		{"two worktree parents refused", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, Worktree: true, DependsOn: []string{depIDWT1, depIDWT2}, Lookup: lookup}, mission.ErrInvalidDependency},
		{"worktree parent with worktree=false refused 422", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, Worktree: false, DependsOn: []string{depIDWT1}, Lookup: lookup}, mission.ErrDependentRequiresWorktree},
		{"single worktree parent with worktree=true allowed", mission.DependencyCheckInput{MissionID: "C", Project: depTestProj, Worktree: true, DependsOn: []string{depIDWT1}, Lookup: lookup}, nil},
	}

	for _, tc := range valCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if err := mission.DecideDependencies(tc.in); !errors.Is(err, tc.wantErr) {
				t.Fatalf("DecideDependencies = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func runDecideQueueStarvationCases(t *testing.T, now time.Time, lookup func(string) (api.MissionView, bool)) {
	t.Helper()

	const repoA, repoB = "/repo-a", "/repo-b"

	future := now.Add(2 * time.Hour)
	past := now.Add(-1 * time.Minute)

	qCases := []struct {
		name string
		in   mission.QueueInput
		want map[string]api.MissionWait
	}{
		{
			name: "dependency waiter does not starve younger waiter of same folder",
			in: mission.QueueInput{
				Waiting:   []mission.Waiter{{MissionID: "C", Folder: repoA, DependsOn: []string{depIDRun}}, {MissionID: "B", Folder: repoA}},
				MaxActive: 2, Now: now, Lookup: lookup,
			},
			want: map[string]api.MissionWait{"C": {Reason: mission.WaitsForDependency, MissionID: depIDRun}},
		},
		{
			name: "not_before future blocks waiter without starving younger waiter; past not_before is eligible",
			in: mission.QueueInput{
				Waiting:   []mission.Waiter{{MissionID: "S1", Folder: repoA, NotBefore: &future}, {MissionID: "S2", Folder: repoA, NotBefore: &past}},
				MaxActive: 2, Now: now, Lookup: lookup,
			},
			want: map[string]api.MissionWait{"S1": {Reason: mission.WaitsForNotBefore}},
		},
		{
			name: "failed, stopped, dirty, or unconfirmed parent puts dependent in dependency_blocked without starving folder",
			in: mission.QueueInput{
				Waiting: []mission.Waiter{
					{MissionID: "C_FAIL", Folder: repoA, DependsOn: []string{depIDFail}},
					{MissionID: "C_DIRTY", Folder: repoA, DependsOn: []string{depIDDirty}},
					{MissionID: "C_UNSURE", Folder: repoA, DependsOn: []string{depIDUnsure}},
					{MissionID: "C_STOP", Folder: repoA, DependsOn: []string{depIDStop}},
					{MissionID: "READY", Folder: repoA},
				},
				MaxActive: 2, Now: now, Lookup: lookup,
			},
			want: map[string]api.MissionWait{
				"C_FAIL":   {Reason: mission.WaitsForDependencyBlocked, MissionID: depIDFail},
				"C_DIRTY":  {Reason: mission.WaitsForDependencyBlocked, MissionID: depIDDirty},
				"C_UNSURE": {Reason: mission.WaitsForDependencyBlocked, MissionID: depIDUnsure},
				"C_STOP":   {Reason: mission.WaitsForDependencyBlocked, MissionID: depIDStop},
			},
		},
		{
			name: "prep gates do not starve younger waiter of same folder",
			in: mission.QueueInput{
				Waiting: []mission.Waiter{
					{MissionID: "P1", Folder: repoB, PreClarify: true, PrepState: mission.PrepStatePreClarifying},
					{MissionID: "P2", Folder: repoB, PreClarify: true, PrepState: mission.PrepStateReady, OpenPrepCount: 2},
					{MissionID: "P3", Folder: repoB, PreClarify: true, PrepState: mission.PrepStateFailed},
					{MissionID: "P4", Folder: repoB, PreClarify: true, PrepState: mission.PrepStateReady, OpenPrepCount: 0, DependsOn: []string{depIDFin}},
				},
				MaxActive: 2, Now: now, Lookup: lookup,
			},
			want: map[string]api.MissionWait{
				"P1": {Reason: mission.WaitsForPreClarifying},
				"P2": {Reason: mission.WaitsForPrepQuestions},
				"P3": {Reason: mission.WaitsForPrepFailed},
			},
		},
	}

	for _, tc := range qCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := mission.DecideQueue(tc.in); !maps.Equal(got, tc.want) {
				t.Errorf("DecideQueue = %+v, want %+v", got, tc.want)
			}
		})
	}
}
