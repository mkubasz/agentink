package daemon

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

func missionsIn(t *testing.T, dir string) *missions {
	t.Helper()

	s, err := openMissions(&missions{limit: 2, now: time.Now, logger: slog.New(slog.DiscardHandler)}, dir)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

// TestMissions_StopBeforeCommitStartsNoAgent: the stop comes when the directory is
// ready and Rex was not asked yet, so nothing that could be cut is running.
func TestMissions_StopBeforeCommitStartsNoAgent(t *testing.T) {
	t.Parallel()

	s := missionsIn(t, t.TempDir())
	quit := false

	m, err := s.reserve(&hostpb.Launch{MissionId: "m1", Project: "agentink"}, func() { quit = true })
	if err != nil {
		t.Fatal(err)
	}

	s.askToStop(&hostpb.Stop{MissionId: "m1", Project: "agentink"})

	if err := s.commit(m, "boot-1"); !errors.Is(err, errStopped) || !quit || s.record(m).Asked {
		t.Fatalf("commit after a stop: %v, cut %v, %+v", err, quit, s.record(m))
	}
}

// TestMissions_ForgetsTheOldest keeps the last missions that ended, and each that
// lives or that the hub has not heard the end of.
func TestMissions_ForgetsTheOldest(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := missionsIn(t, dir)

	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		t.Fatal(err)
	}

	start := time.Now().UTC()
	add := func(id, status string, after int, told bool) {
		m := &mission{rec: missionRecord{ID: id, Status: status, Told: told, Changed: start.Add(time.Duration(after) * time.Second)}}
		s.all[id] = m

		if err := s.write(&m.rec); err != nil {
			t.Fatal(err)
		}
	}

	add("lives", domain.MissionStatusRunning, 0, true)
	add("untold", domain.MissionStatusStopped, 0, false)

	for i := range keepMissions + 2 {
		add(fmt.Sprintf("m%d", i), domain.MissionStatusFinished, i+1, true)
	}

	s.trim()

	for id, want := range map[string]bool{"lives": true, "untold": true, "m0": false, "m1": false, "m2": true} {
		if (s.find(id) != nil) != want {
			t.Errorf("%s is known: %v, want %v", id, !want, want)
		}
	}

	if again := missionsIn(t, dir); len(again.all) != keepMissions+2 {
		t.Errorf("the disk has %d missions", len(again.all))
	}
}
