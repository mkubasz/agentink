// Package specbridge adapts a profile's inbox to what the spec flow asks of it.
package specbridge

import (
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
