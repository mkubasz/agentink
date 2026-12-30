package mission

import (
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Overlay state values in deterministic priority order:
// running > pre_clarifying > prep_questions > dependency_blocked > prep_failed > scheduled > queued.
const (
	OverlayStateRunning           = "running"
	OverlayStatePreClarifying     = "pre_clarifying"
	OverlayStatePrepQuestions     = "prep_questions"
	OverlayStateDependencyBlocked = "dependency_blocked"
	OverlayStatePrepFailed        = "prep_failed"
	OverlayStateScheduled         = "scheduled"
	OverlayStateQueued            = "queued"
)

func overlayRank(state string) int {
	switch state {
	case OverlayStateRunning:
		return 7
	case OverlayStatePreClarifying:
		return 6
	case OverlayStatePrepQuestions:
		return 5
	case OverlayStateDependencyBlocked:
		return 4
	case OverlayStatePrepFailed:
		return 3
	case OverlayStateScheduled:
		return 2
	case OverlayStateQueued:
		return 1
	default:
		return 0
	}
}

// ComputeOverlay projects the highest-priority active mission overlay for every
// linked (project, spec_id) pair in O(active) time, immune to list limits (ADR 0077).
func ComputeOverlay(missions *Missions, openPrepCount func(missionID string) int, now time.Time) map[string]api.SpecMissionOverlay {
	if missions == nil {
		return nil
	}

	active := missions.Active()
	if len(active) == 0 {
		return nil
	}

	type best struct {
		ov        api.SpecMissionOverlay
		rank      int
		createdAt time.Time
	}

	picked := make(map[string]best)

	for _, m := range active {
		if m.Project == "" || m.SpecID == "" {
			continue
		}

		ov := missionOverlay(missions, m, openPrepCount, now)
		rank := overlayRank(ov.State)
		key := m.Project + "/" + m.SpecID

		prev, exists := picked[key]
		if !exists || rank > prev.rank || (rank == prev.rank && (m.CreatedAt.After(prev.createdAt) || (m.CreatedAt.Equal(prev.createdAt) && m.MissionID > prev.ov.MissionID))) {
			picked[key] = best{ov: ov, rank: rank, createdAt: m.CreatedAt}
		}
	}

	out := make(map[string]api.SpecMissionOverlay, len(picked))
	for k, b := range picked {
		out[k] = b.ov
	}

	return out
}

// ComputeOverlayFor returns the highest-priority active mission overlay for one
// (project, spec_id), or nil when none exists.
func ComputeOverlayFor(missions *Missions, openPrepCount func(missionID string) int, now time.Time, project, specID string) *api.SpecMissionOverlay {
	if project == "" || specID == "" {
		return nil
	}

	all := ComputeOverlay(missions, openPrepCount, now)
	if ov, ok := all[project+"/"+specID]; ok {
		return &ov
	}

	return nil
}

func missionOverlay(missions *Missions, m api.MissionView, openPrepCount func(string) int, now time.Time) api.SpecMissionOverlay {
	openPrep := 0
	if openPrepCount != nil {
		openPrep = openPrepCount(m.MissionID)
	}

	prepared := m.PreClarify && m.PrepState == PrepStateReady && openPrep == 0

	var notBefore *time.Time

	if m.NotBefore != nil {
		t := *m.NotBefore
		notBefore = &t
	}

	if m.Status == MissionStatusRunning || m.Status == MissionStatusLaunching {
		return api.SpecMissionOverlay{
			MissionID: m.MissionID,
			State:     OverlayStateRunning,
			Prepared:  prepared,
			NotBefore: notBefore,
		}
	}

	wait, blocked := nonFolderWait(Waiter{
		MissionID:     m.MissionID,
		DependsOn:     m.DependsOn,
		NotBefore:     m.NotBefore,
		PreClarify:    m.PreClarify,
		PrepState:     m.PrepState,
		OpenPrepCount: openPrep,
	}, now, missions.Get)

	state, waitReason := overlayStateForWait(wait, blocked, m.NotBefore, now)

	return api.SpecMissionOverlay{
		MissionID:  m.MissionID,
		State:      state,
		Prepared:   prepared,
		NotBefore:  notBefore,
		WaitReason: waitReason,
	}
}

func overlayStateForWait(wait api.MissionWait, blocked bool, notBefore *time.Time, now time.Time) (string, string) {
	futureSched := notBefore != nil && !now.IsZero() && now.Before(*notBefore)
	if !blocked {
		if futureSched {
			return OverlayStateScheduled, WaitsForNotBefore
		}

		return OverlayStateQueued, wait.Reason
	}

	switch wait.Reason {
	case WaitsForPreClarifying:
		return OverlayStatePreClarifying, wait.Reason
	case WaitsForPrepQuestions:
		return OverlayStatePrepQuestions, wait.Reason
	case WaitsForDependencyBlocked:
		return OverlayStateDependencyBlocked, wait.Reason
	case WaitsForPrepFailed:
		return OverlayStatePrepFailed, wait.Reason
	case WaitsForNotBefore:
		return OverlayStateScheduled, wait.Reason
	case WaitsForDependency:
		if futureSched {
			return OverlayStateScheduled, wait.Reason
		}

		return OverlayStateQueued, wait.Reason
	default:
		return OverlayStateQueued, wait.Reason
	}
}
