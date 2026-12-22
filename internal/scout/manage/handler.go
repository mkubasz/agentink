// Package manage is the vertical slice behind Scout equipment management,
// Scholar expedition planning, live Scout launch/tracking, sandbox management,
// and Markdown report persistence/export.
package manage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

// ErrProjectNotFound is returned when an expedition or export references an unknown project slug.
var ErrProjectNotFound = errors.New("scout: project not found")

// ErrLaunchDisabled is returned when live agent launching is not enabled on agentink-service.
var ErrLaunchDisabled = errors.New("scout: live agent launch is disabled (start agentink-service with --enable-agent-launch)")

// ErrRuntimeUnavailable is returned when no runtime adapter is configured.
var ErrRuntimeUnavailable = errors.New("scout: runtime unavailable")

// Publisher emits Scout lifecycle events onto the hub event bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Projects resolves registered projects by slug.
type Projects interface {
	Get(slug string) (api.Project, error)
}

// Options configures the Scout manage Handler.
type Options struct {
	Bus           Publisher
	Projects      Projects
	Expeditions   *domain.Expeditions
	Vault         *domain.EquipmentVault
	Reports       *domain.ReportStore
	Launcher      domain.Launcher
	SandboxRunner domain.SandboxRunner
	DataDir       string
	SocketPath    string
	InkBin        string
	Now           func() time.Time
}

// Handler coordinates Scout equipment, Scholar plans, live launches, sandboxes, and reports.
type Handler struct {
	bus           Publisher
	projects      Projects
	expeditions   *domain.Expeditions
	vault         *domain.EquipmentVault
	reports       *domain.ReportStore
	launcher      domain.Launcher
	sandboxRunner domain.SandboxRunner
	dataDir       string
	socketPath    string
	inkBin        string
	now           func() time.Time
}

// New constructs a Scout manage Handler.
func New(opts Options) *Handler {
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	inkBin := strings.TrimSpace(opts.InkBin)
	if inkBin == "" {
		inkBin = resolveInkBinary()
	}

	return &Handler{
		bus:           opts.Bus,
		projects:      opts.Projects,
		expeditions:   opts.Expeditions,
		vault:         opts.Vault,
		reports:       opts.Reports,
		launcher:      opts.Launcher,
		sandboxRunner: opts.SandboxRunner,
		dataDir:       opts.DataDir,
		socketPath:    strings.TrimSpace(opts.SocketPath),
		inkBin:        inkBin,
		now:           now,
	}
}

// Close releases background resources owned by the Scout handler (such as
// in-flight OpenShell sandbox startup pipelines).
func (h *Handler) Close() {
	if h != nil && h.sandboxRunner != nil {
		h.sandboxRunner.Close()
	}
}

// ListEquipment returns all built-in and custom equipment slots with secrets masked.
func (h *Handler) ListEquipment() []api.ScoutEquipmentItem {
	if h.vault == nil {
		return []api.ScoutEquipmentItem{}
	}

	return h.vault.List()
}

// UpsertEquipment updates a built-in equipment slot or creates/updates a custom tool.
func (h *Handler) UpsertEquipment(id string, req api.UpsertScoutEquipmentRequest) (api.ScoutEquipmentItem, error) {
	if h.vault == nil {
		return api.ScoutEquipmentItem{}, domain.ErrEquipmentUnknown
	}

	return h.vault.Upsert(id, req, h.now())
}

// DeleteEquipment removes a custom equipment item.
func (h *Handler) DeleteEquipment(id string) error {
	if h.vault == nil {
		return domain.ErrEquipmentUnknown
	}

	return h.vault.Delete(id)
}

// resolveInkBinary locates the sibling `agentink-cli` binary next to `agentink-service` (e.g. ./bin/agentink-cli)
// or on PATH, falling back to "agentink-cli".
func resolveInkBinary() string {
	if exe, err := os.Executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(exe), "agentink-cli")
		if st, err := os.Stat(sibling); err == nil && !st.IsDir() {
			return sibling
		}
	}

	if p, err := exec.LookPath("agentink-cli"); err == nil {
		return p
	}

	return "agentink-cli"
}

func (h *Handler) resolveWorkdir(exp api.ScoutExpedition) string {
	if exp.Project != "" && h.projects != nil {
		if proj, err := h.projects.Get(exp.Project); err == nil && proj.Path != "" {
			return proj.Path
		}
	}

	if h.dataDir != "" {
		// Use one stable shared workspace (<data>/scouts) so interactive CLIs
		// (agy/claude) do not ask for folder trust on every new expedition ULID.
		dir := filepath.Join(h.dataDir, "scouts")
		_ = os.MkdirAll(dir, 0o700)

		return dir
	}

	cwd, _ := os.Getwd()

	return cwd
}

func (h *Handler) attachHubEnv(env map[string]string) map[string]string {
	if env == nil {
		env = map[string]string{}
	}

	if h.socketPath != "" {
		env["AGENTINK_SOCKET"] = h.socketPath
	}

	if h.inkBin != "" && h.inkBin != "agentink-cli" {
		env["AGENTINK_BIN"] = h.inkBin
	}

	return env
}

func (h *Handler) publish(ctx context.Context, project, expeditionID, eventType string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("scout: marshal %s: %w", eventType, err)
	}

	now := h.now().UTC()
	env := eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          eventType,
		At:            now,
		Project:       project,
		Subject:       "scout/" + expeditionID,
		Rev:           1,
		CorrelationID: expeditionID,
		Data:          raw,
	}

	return h.bus.Publish(ctx, env)
}

func streamSlug(project string) string {
	if s := strings.TrimSpace(project); s != "" {
		return s
	}

	return domain.GlobalStreamSlug
}

func firstNonEmpty(a, b string) string {
	if s := strings.TrimSpace(a); s != "" {
		return s
	}

	return strings.TrimSpace(b)
}

// verifyAncestorWithinRoot walks up from startDir until it finds an existing
// ancestor and checks that its symlink-resolved path stays inside realRoot.
func verifyAncestorWithinRoot(realRoot, startDir string, sentinel error) error {
	probe := startDir

	for {
		if resolved, err := filepath.EvalSymlinks(probe); err == nil {
			rel, relErr := filepath.Rel(realRoot, resolved)
			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return fmt.Errorf("%w: symlink escapes root", sentinel)
			}

			return nil
		}

		next := filepath.Dir(probe)
		if next == probe {
			return fmt.Errorf("%w: unresolvable path", sentinel)
		}

		probe = next
	}
}
