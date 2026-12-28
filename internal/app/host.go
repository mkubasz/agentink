package app

import (
	"log/slog"
	"net/http"
	"sync"

	agentprofiles "github.com/mkubasz/agentink/internal/agents/domain/profiles"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/app/installer"
	"github.com/mkubasz/agentink/internal/app/resume"
	"github.com/mkubasz/agentink/internal/app/workspace"
	hostsdomain "github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/hosts/enrollhost"
	hostsmodule "github.com/mkubasz/agentink/internal/hosts/module"
	inkdomain "github.com/mkubasz/agentink/internal/ink/domain"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/session"
	"github.com/mkubasz/agentink/internal/platform/webdav"
	scoutdomain "github.com/mkubasz/agentink/internal/scout/domain"
	stewardvault "github.com/mkubasz/agentink/internal/steward/domain/vault"
)

// HostRuntime is what every profile of the hub shares (INK-69, ADR 0070): process
// configuration and lifecycle, routes and listeners, the device registry and
// tokens, the session hub, agent runners, catalogs and credential vaults, and the
// registry of enrolled machines. Stateless handlers (workspace, resume) live here
// too; they take paths from the profile of the call (Clarify Q10).
type HostRuntime struct {
	cfg     config.Config
	version string
	logger  *slog.Logger

	closeOnce sync.Once
	closeErr  error

	mux       *http.ServeMux
	webMux    *http.ServeMux
	health    *httpapi.HealthHandler
	render    string // "on", or why rendering is off
	webdavURL string // what readers use, or why the share is off
	httpURL   string // local browser panel URL, or "off"
	share     *webdav.Handler

	bearerMu   sync.Mutex
	bearer     *httpapi.Bearer
	sessionsMu sync.Mutex
	sessions   *session.Hub
	devices    *inkdomain.Devices // projected by the profile's ink module until the instance store (slice H2c)

	runtime       agentruntime.Runtime
	agentRefs     *agentruntime.Refs
	installer     *installer.Installer
	workspace     *workspace.Service
	resume        *resume.Service
	agentProfiles *agentprofiles.Catalog
	skills        *agentprofiles.SkillsCatalog
	scoutVault    *scoutdomain.EquipmentVault
	stewardVault  *stewardvault.Vault

	hosts       *hostsdomain.Hosts // projected by the profile's hosts module until slice H2c
	hostsModule *hostsmodule.Module
	enroll      *enrollhost.Handler
	hostAddr    string // the machines' port, empty when it is off
}
