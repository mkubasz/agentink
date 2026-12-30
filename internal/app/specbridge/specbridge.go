// Package specbridge adapts a profile's inbox and active missions to what the spec flow asks of it.
package specbridge

import (
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
)

// Questions answers the spec flow's questions about the inbox of the same profile.
type Questions struct {
	Qs    *inboxdomain.Questions
	Store *specdomain.Store
}

// RowsBySpec is the inbox rows of one spec.
func (a Questions) RowsBySpec(project, specID string) []api.InboxRow {
	return a.Qs.Rows(inboxdomain.InboxFilter{Project: project, Status: "all", SpecID: specID}, a.Store.PlanIDForSpec)
}

// OpenCountsBySpec counts the pending questions per spec.
func (a Questions) OpenCountsBySpec() map[string]int {
	rows := a.Qs.Rows(inboxdomain.InboxFilter{Status: "pending"}, a.Store.PlanIDForSpec)
	counts := make(map[string]int, len(rows))

	for _, r := range rows {
		if r.SpecID != "" {
			counts[r.Project+"/"+r.SpecID]++
		}
	}

	return counts
}

// OpenCriticalCountsBySpec counts the pending critical questions per spec.
func (a Questions) OpenCriticalCountsBySpec() map[string]int {
	rows := a.Qs.Rows(inboxdomain.InboxFilter{Status: "pending"}, a.Store.PlanIDForSpec)
	counts := make(map[string]int, len(rows))

	for _, r := range rows {
		if r.Critical && r.SpecID != "" {
			counts[r.Project+"/"+r.SpecID]++
		}
	}

	return counts
}

// Missions computes linked-mission overlays for spec cards without introducing
// cross-context imports or a cycle with dispatchmission (ADR 0001, ADR 0077).
type Missions struct {
	Missions *mission.Missions
	Qs       *inboxdomain.Questions
	Now      func() time.Time
}

// Overlays returns active mission overlays keyed by "<project>/<specID>".
func (m Missions) Overlays() map[string]api.SpecMissionOverlay {
	return mission.ComputeOverlay(m.Missions, m.openPrepCount, m.now())
}

// OverlayFor returns the active mission overlay for one (project, specID).
func (m Missions) OverlayFor(project, specID string) *api.SpecMissionOverlay {
	return mission.ComputeOverlayFor(m.Missions, m.openPrepCount, m.now(), project, specID)
}

func (m Missions) now() time.Time {
	if m.Now != nil {
		return m.Now().UTC()
	}

	return time.Now().UTC()
}

func (m Missions) openPrepCount(missionID string) int {
	if m.Qs == nil || missionID == "" {
		return 0
	}

	return len(m.Qs.Rows(inboxdomain.InboxFilter{MissionID: missionID, Status: "pending"}, nil))
}
