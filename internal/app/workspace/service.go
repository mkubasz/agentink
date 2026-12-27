// Package workspace is the part of the hub that looks at files and git for the
// panel: the file viewer and search, attachments, what a mission changed, the
// module marks of a project and the module context of an agent's prompt. It was
// split out of internal/app (INK-53): app only builds a Service and mounts its
// handlers.
package workspace

import (
	"log/slog"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/review"
	"github.com/mkubasz/agentink/internal/agents/recordchanges"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	projdomain "github.com/mkubasz/agentink/internal/projects/domain"
	specdomain "github.com/mkubasz/agentink/internal/specflow/domain"
)

// Deps are what the Service reads. Every field is owned by internal/app.
type Deps struct {
	DataDir       string
	Registry      *projdomain.Registry
	Modules       *projdomain.ModuleMaps
	Missions      *mission.Missions
	Reviews       *review.Reviews
	Activity      *activitylog.Store
	RecordChanges *recordchanges.Handler
	Specs         *specdomain.Store
	Logger        *slog.Logger
}

// Service answers the file, attachment, change and module routes.
type Service struct {
	dataDir       string
	registry      *projdomain.Registry
	modules       *projdomain.ModuleMaps
	missions      *mission.Missions
	reviews       *review.Reviews
	activity      *activitylog.Store
	recordChanges *recordchanges.Handler
	specstore     *specdomain.Store
	suppliers     *supplierLogs
	logger        *slog.Logger
}

// New builds an empty Service so its handlers can be mounted before the stores
// they read exist; Attach fills it in. internal/app builds the routes first and
// the projects, activity and review stores later.
func New() *Service { return &Service{suppliers: newSupplierLogs()} }

// Attach gives the Service the stores it reads, before the first request.
func (svc *Service) Attach(d Deps) {
	svc.dataDir, svc.registry, svc.modules, svc.missions = d.DataDir, d.Registry, d.Modules, d.Missions
	svc.reviews, svc.activity, svc.recordChanges = d.Reviews, d.Activity, d.RecordChanges
	svc.specstore, svc.logger = d.Specs, d.Logger
}

// UseRecordChanges sets the worker that records what a mission changed. It is
// built from MissionWorkdir, so it cannot be in Attach's Deps.
func (svc *Service) UseRecordChanges(h *recordchanges.Handler) { svc.recordChanges = h }

// SetTimeouts replaces every limit a request waits for git or a slow disk. Only
// tests call it, before they start: a busy machine must not fail them.
func SetTimeouts(d time.Duration) {
	missionChangesTimeout, recordTimeout, gitDiffTimeout, shippedTimeout, supplierReadTimeout = d, d, d, d, d
}

// SetSupplierClock replaces the clock that ages the cached commits of other
// projects; tests call it before the first preview.
func (svc *Service) SetSupplierClock(now func() time.Time) { svc.suppliers.now = now }

// SetSupplierLimit replaces the time that a reading of other projects' commits
// may take; tests call it before the first preview.
func (svc *Service) SetSupplierLimit(d time.Duration) { svc.suppliers.limit = d }
