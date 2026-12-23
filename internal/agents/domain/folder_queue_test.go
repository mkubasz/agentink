package domain_test

import (
	"encoding/json"
	"maps"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
)

func TestDecideQueue(t *testing.T) {
	t.Parallel()

	const here, there = "/here", "/there"

	folder := func(id string) api.MissionWait { return api.MissionWait{Reason: domain.WaitsForFolder, MissionID: id} }
	slots := api.MissionWait{Reason: domain.WaitsForSlots}

	tests := []struct {
		name string
		in   domain.QueueInput
		want map[string]api.MissionWait // what each one that may not start waits for
	}{
		{
			name: "nothing in the way",
			in:   domain.QueueInput{Waiting: []domain.Waiter{{MissionID: "a", Folder: here}, {MissionID: "b", Folder: there}}, MaxActive: 2},
		},
		{
			name: "a taken folder names who works there, and the next folder overtakes",
			in: domain.QueueInput{
				Waiting: []domain.Waiter{{MissionID: "a", Folder: here}, {MissionID: "b", Folder: there}},
				Held:    map[string]domain.Holder{here: {MissionID: "x"}}, InFlight: 1, MaxActive: 2,
			},
			want: map[string]api.MissionWait{"a": folder("x")},
		},
		{
			name: "one folder goes to the first that waits",
			in:   domain.QueueInput{Waiting: []domain.Waiter{{MissionID: "a", Folder: here}, {MissionID: "b", Folder: here}}, MaxActive: 4},
			want: map[string]api.MissionWait{"b": folder("a")},
		},
		{
			name: "one that waits for a slot keeps its folder from the next",
			in: domain.QueueInput{
				Waiting:  []domain.Waiter{{MissionID: "a", Folder: here}, {MissionID: "b", Folder: here}, {MissionID: "c", Folder: there}},
				InFlight: 1, MaxActive: 1,
			},
			want: map[string]api.MissionWait{"a": slots, "b": folder("a"), "c": slots},
		},
		{
			name: "while Rex is silent a restored one waits for it, keeps its folder and takes no slot",
			in: domain.QueueInput{
				Waiting: []domain.Waiter{
					{MissionID: "a", Folder: here, Restored: true, Share: true},
					{MissionID: "b", Folder: here},
					{MissionID: "c", Folder: there},
				},
				MaxActive: 1, Silent: true,
			},
			want: map[string]api.MissionWait{"a": {Reason: domain.WaitsForRuntime}, "b": folder("a")},
		},
		{
			name: "one that waits for its folder takes no slot",
			in: domain.QueueInput{
				Waiting: []domain.Waiter{{MissionID: "a", Folder: here}, {MissionID: "b", Folder: there}},
				Held:    map[string]domain.Holder{here: {MissionID: "x"}}, InFlight: 1, MaxActive: 2,
			},
			want: map[string]api.MissionWait{"a": folder("x")},
		},
		{
			name: "a shared one starts in a taken folder, but not without a slot",
			in: domain.QueueInput{
				Waiting: []domain.Waiter{{MissionID: "a", Folder: here, Share: true}, {MissionID: "b", Folder: here, Share: true}},
				Held:    map[string]domain.Holder{here: {MissionID: "x"}}, InFlight: 1, MaxActive: 2,
			},
			want: map[string]api.MissionWait{"b": slots},
		},
		{
			name: "no folder, no limit but the slots",
			in:   domain.QueueInput{Waiting: []domain.Waiter{{MissionID: "a"}, {MissionID: "b"}, {MissionID: "c"}}, MaxActive: 2},
			want: map[string]api.MissionWait{"c": slots},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := domain.DecideQueue(tt.in); !maps.Equal(got, tt.want) {
				t.Errorf("waits = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// Who works in a folder: a mission that the hub launched, from its launch to its
// end. A session that a person opened, or went on with outside Rex, does not count.
func TestMissions_InFolders(t *testing.T) {
	t.Parallel()

	const (
		queued   = `{"project":"agentink","profile":"claude","runtime_kind":"rex"}`
		inPane   = `{"runtime_kind":"rex","handle":{"rex_block":"b"}}`
		external = `{"runtime_kind":"external","clear_handle":true,"reason":"reconnected via agent hook"}`
	)

	tests := []struct {
		name   string
		events [][2]string
		want   bool
	}{
		{"waiting", [][2]string{{domain.EventMissionQueued, queued}}, false},
		{"asks Rex", [][2]string{{domain.EventMissionQueued, queued}, {domain.EventMissionLaunching, `{}`}}, true},
		{"in a pane", [][2]string{{domain.EventMissionQueued, queued}, {domain.EventMissionLaunching, `{}`}, {domain.EventMissionRunning, inPane}}, true},
		{"ended", [][2]string{{domain.EventMissionQueued, queued}, {domain.EventMissionLaunching, `{}`}, {domain.EventMissionStopped, `{}`}}, false},
		{
			"resumed by hand in a plain terminal",
			[][2]string{{domain.EventMissionQueued, queued}, {domain.EventMissionLaunching, `{}`}, {domain.EventMissionStopped, `{}`}, {domain.EventMissionReopened, external}},
			false,
		},
		{
			"resumed by hand in Rex",
			[][2]string{{domain.EventMissionQueued, queued}, {domain.EventMissionLaunching, `{}`}, {domain.EventMissionStopped, `{}`}, {domain.EventMissionReopened, inPane}},
			true,
		},
		{"opened by hand in Rex", [][2]string{{domain.EventMissionQueued, queued}, {domain.EventMissionRunning, inPane}}, false},
		{
			"opened by hand and reopened from the hub",
			[][2]string{
				{domain.EventMissionQueued, queued},
				{domain.EventMissionRunning, inPane},
				{domain.EventMissionStopped, `{}`},
				{domain.EventMissionReopened, `{"runtime_kind":"rex","handle":{"rex_block":"b"},"reason":"` + domain.ReopenedByOwner + `"}`},
			},
			true,
		},
		{
			"on a machine",
			[][2]string{{domain.EventMissionQueued, `{"project":"agentink","profile":"claude","runtime_kind":"host","host":"box"}`}, {domain.EventMissionLaunching, `{}`}},
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := domain.NewMissions()
			for _, e := range tt.events {
				mustApplyMission(t, m, e[0], "M1", time.Now(), json.RawMessage(e[1]))
			}

			if got := len(m.InFolders()) == 1; got != tt.want {
				t.Errorf("in its folder = %v, want %v", got, tt.want)
			}
		})
	}
}
