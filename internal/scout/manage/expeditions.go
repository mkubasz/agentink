package manage

import (
	"context"
	"fmt"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/scout/domain"
)

// ListExpeditions returns expeditions matching f sorted newest first.
func (h *Handler) ListExpeditions(f domain.ExpeditionFilter) []api.ScoutExpedition {
	if h.expeditions == nil {
		return []api.ScoutExpedition{}
	}

	return h.expeditions.List(f)
}

// GetExpedition returns one expedition including its saved Markdown report if present.
func (h *Handler) GetExpedition(id string) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if h.reports != nil {
		if md, exists, err := h.reports.Load(id); err == nil && exists {
			exp.ReportMarkdown = md
			exp.HasReport = true
		}
	}

	return exp, nil
}

// CreateExpedition creates a Scholar-planned research expedition and optionally
// launches it immediately when AutoStart is true and live launch is available.
func (h *Handler) CreateExpedition(ctx context.Context, req api.CreateScoutExpeditionRequest) (api.ScoutExpedition, error) {
	if slug := strings.TrimSpace(req.Project); slug != "" && h.projects != nil {
		if _, err := h.projects.Get(slug); err != nil {
			return api.ScoutExpedition{}, fmt.Errorf("%w: %s", ErrProjectNotFound, slug)
		}
	}

	var resolvedEquip []api.ScoutEquipmentItem
	if h.vault != nil {
		resolvedEquip, _, _ = h.vault.ResolveLoadout(req.EquipmentIDs)
	}

	now := h.now().UTC()
	id := eventlog.NewID(now)

	dec, err := domain.DecideCreate(id, req, resolvedEquip)
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	if err := h.publish(ctx, streamSlug(dec.Project), id, domain.EventExpeditionCreated, dec); err != nil {
		return api.ScoutExpedition{}, err
	}

	if dec.Sandbox != nil && dec.Sandbox.Enabled && h.dataDir != "" {
		_, _ = h.InitSandbox(ctx, id, api.InitScoutSandboxRequest{
			MarimoPort: dec.Sandbox.MarimoPort,
		})
	}

	if launched, ok := h.tryAutoStart(ctx, dec); ok {
		return launched, nil
	}

	return h.GetExpedition(id)
}

func (h *Handler) tryAutoStart(ctx context.Context, dec domain.ExpeditionCreatedData) (api.ScoutExpedition, bool) {
	if !dec.AutoStart || dec.RuntimeMode != domain.RuntimeModeRex || h.launcher == nil || !h.launcher.Enabled() {
		return api.ScoutExpedition{}, false
	}

	launched, err := h.LaunchExpedition(ctx, dec.ID)
	if err == nil {
		return launched, true
	}

	// Record the launch hint in the expedition journal instead of failing creation.
	_ = h.publish(ctx, streamSlug(dec.Project), dec.ID, domain.EventJournalAppended, domain.JournalAppendedData{
		ID:      dec.ID,
		Actor:   "scholar",
		Message: "Auto-start nie uruchomił jeszcze Zwiadowcy: " + err.Error(),
	})

	return api.ScoutExpedition{}, false
}

// UpdatePlan edits the Scholar's waypoints, objective, scholar note, or equipment loadout.
func (h *Handler) UpdatePlan(ctx context.Context, id string, req api.UpdateScoutPlanRequest) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	dec, err := domain.DecideUpdatePlan(exp, req)
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	if err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventPlanUpdated, dec); err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// PreviewExpedition returns the generated Scholar/Scout brief, equipped tool
// summary (no raw secrets), and CLI command preview without launching anything.
func (h *Handler) PreviewExpedition(id string) (api.ScoutPreviewResponse, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutPreviewResponse{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	var (
		equip    []api.ScoutEquipmentItem
		envNames []string
	)

	if h.vault != nil {
		equip, _, envNames = h.vault.ResolveLoadout(exp.EquipmentIDs)
	}

	brief := domain.BuildScoutBrief(exp, equip, h.inkBin)

	tools := make([]string, 0, len(equip))
	for _, eq := range equip {
		tools = append(tools, eq.Name)
	}

	var cmdPreview string

	if h.launcher != nil {
		if preview, err := h.launcher.PreviewCommand(exp.Profile, exp.Model, exp.Effort, brief); err == nil {
			cmdPreview = preview
		}
	}

	return api.ScoutPreviewResponse{
		ExpeditionID:   exp.ID,
		RuntimeMode:    exp.RuntimeMode,
		EquippedTools:  tools,
		EnvVarNames:    envNames,
		CommandPreview: cmdPreview,
		BriefPreview:   brief,
	}, nil
}

// LaunchExpedition dispatches the Scout agent with its resolved equipment env
// vars and Scholar plan.
func (h *Handler) LaunchExpedition(ctx context.Context, id string) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if exp.RuntimeMode == domain.RuntimeModeAPI {
		return api.ScoutExpedition{}, domain.ErrAPIRuntimePending
	}

	if h.launcher == nil {
		return api.ScoutExpedition{}, ErrRuntimeUnavailable
	}

	if !h.launcher.Enabled() {
		return api.ScoutExpedition{}, ErrLaunchDisabled
	}

	var (
		equip []api.ScoutEquipmentItem
		env   map[string]string
	)

	if h.vault != nil {
		equip, env, _ = h.vault.ResolveLoadout(exp.EquipmentIDs)
	}

	brief := domain.BuildScoutBrief(exp, equip, h.inkBin)
	cwd := h.resolveWorkdir(exp)
	env = h.attachHubEnv(env)

	res, err := h.launcher.Launch(ctx, domain.ScoutLaunchInput{
		ExpeditionID: exp.ID,
		Project:      exp.Project,
		Cwd:          cwd,
		Profile:      exp.Profile,
		Model:        exp.Model,
		Effort:       exp.Effort,
		Prompt:       brief,
		Env:          env,
		Title:        "Scout · " + exp.Topic,
		Budget:       exp.Budget,
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	err = h.publish(ctx, streamSlug(exp.Project), id, domain.EventExpeditionLaunched, domain.ExpeditionLaunchedData{
		ID:            exp.ID,
		RuntimeMode:   exp.RuntimeMode,
		MissionID:     res.MissionID,
		RuntimeHandle: res.Handle,
		Note:          fmt.Sprintf("Zwiadowca wyruszył (tryb %s, profil %s).", exp.RuntimeMode, firstNonEmpty(exp.Profile, "agy")),
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// UpdateWaypoint updates one waypoint's status, finding note, and source count.
func (h *Handler) UpdateWaypoint(ctx context.Context, id, wpID string, req api.UpdateScoutWaypointRequest) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	dec, err := domain.DecideUpdateWaypoint(exp, wpID, req)
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	if err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventWaypointUpdated, dec); err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// AppendNote appends one Scholar, Scout, or Owner journal entry to the expedition.
func (h *Handler) AppendNote(ctx context.Context, id string, req api.AppendScoutNoteRequest) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		return api.ScoutExpedition{}, domain.ErrEmptyMessage
	}

	actor := strings.TrimSpace(req.Actor)
	if actor == "" {
		actor = "scout"
	}

	err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventJournalAppended, domain.JournalAppendedData{
		ID:         id,
		Actor:      actor,
		Message:    msg,
		WaypointID: strings.TrimSpace(req.WaypointID),
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}

// FocusExpedition brings the running Scout's Rex pane to the foreground.
func (h *Handler) FocusExpedition(ctx context.Context, id string) (api.FocusMissionResponse, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.FocusMissionResponse{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if h.launcher == nil || !h.launcher.Enabled() {
		return api.FocusMissionResponse{}, ErrLaunchDisabled
	}

	return h.launcher.Focus(ctx, exp.RuntimeHandle)
}

// SendInputExpedition sends a chat message or single key press directly to the
// running Scout's Rex terminal.
func (h *Handler) SendInputExpedition(ctx context.Context, id string, req api.SendMissionInputRequest) (api.SendMissionInputResponse, error) {
	if h.launcher == nil || !h.launcher.Enabled() {
		return api.SendMissionInputResponse{}, ErrLaunchDisabled
	}

	hasText := strings.TrimSpace(req.Text) != ""
	hasKey := strings.TrimSpace(req.Key) != ""

	if !hasText && !hasKey {
		return api.SendMissionInputResponse{}, domain.ErrEmptyMessage
	}

	if hasText && hasKey {
		return api.SendMissionInputResponse{}, fmt.Errorf("%w: provide either text or key, not both", domain.ErrEmptyMessage)
	}

	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.SendMissionInputResponse{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if exp.Status != domain.StatusRunning || len(exp.RuntimeHandle) == 0 {
		return api.SendMissionInputResponse{}, domain.ErrExpeditionNotRunning
	}

	if err := h.deliverExpeditionInput(ctx, exp.RuntimeHandle, req, hasKey); err != nil {
		return api.SendMissionInputResponse{}, err
	}

	return api.SendMissionInputResponse{
		MissionID: id,
		Sent:      true,
	}, nil
}

type expeditionKeySender interface {
	SendKey(ctx context.Context, handle map[string]string, key string) error
}

// allowedExpeditionKeys mirrors the base safe allowlist for interactive TUI
// keys. Scout expeditions never declare custom profile chords, so arbitrary
// modified chords are rejected before reaching the terminal runtime.
var allowedExpeditionKeys = map[string]string{
	"1":      "1",
	"2":      "2",
	"3":      "3",
	"4":      "4",
	"5":      "5",
	"6":      "6",
	"7":      "7",
	"8":      "8",
	"9":      "9",
	"y":      "y",
	"n":      "n",
	"enter":  "enter",
	"esc":    "escape",
	"escape": "escape",
	"up":     "up",
	"down":   "down",
	"left":   "left",
	"right":  "right",
	"tab":    "tab",
	"space":  "space",
}

func normalizeExpeditionKey(key string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return "", domain.ErrEmptyMessage
	}

	canon, ok := allowedExpeditionKeys[k]
	if !ok {
		return "", fmt.Errorf("%w: unsupported key %q", domain.ErrEmptyMessage, key)
	}

	return canon, nil
}

func (h *Handler) deliverExpeditionInput(ctx context.Context, handle map[string]string, req api.SendMissionInputRequest, isKey bool) error {
	if !isKey {
		return h.launcher.SendInput(ctx, handle, req.Text)
	}

	key, err := normalizeExpeditionKey(req.Key)
	if err != nil {
		return err
	}

	ks, ok := h.launcher.(expeditionKeySender)
	if !ok {
		return ErrRuntimeUnavailable
	}

	return ks.SendKey(ctx, handle, key)
}

// StopExpedition stops a running Scout and records ScoutExpeditionStopped.
func (h *Handler) StopExpedition(ctx context.Context, id string) (api.ScoutExpedition, error) {
	exp, ok := h.expeditions.Get(id)
	if !ok {
		return api.ScoutExpedition{}, fmt.Errorf("%w: %s", domain.ErrExpeditionNotFound, id)
	}

	if len(exp.RuntimeHandle) > 0 && h.launcher != nil && h.launcher.Enabled() {
		_ = h.launcher.Stop(ctx, exp.RuntimeHandle)
	}

	err := h.publish(ctx, streamSlug(exp.Project), id, domain.EventExpeditionStopped, domain.ExpeditionStoppedData{
		ID:     id,
		Reason: "stopped by owner",
	})
	if err != nil {
		return api.ScoutExpedition{}, err
	}

	return h.GetExpedition(id)
}
