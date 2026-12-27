// Package chat is the vertical slice serving Estate Steward
// profile/provider management, provider connection tests, and normalized SSE
// streaming inference.
package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	stewardcli "github.com/mkubasz/agentink/internal/steward/domain/cli"
	stewardfactory "github.com/mkubasz/agentink/internal/steward/domain/factory"
	stewardprovider "github.com/mkubasz/agentink/internal/steward/domain/provider"
	stewardvault "github.com/mkubasz/agentink/internal/steward/domain/vault"
)

// Options configures the Steward HTTP handler slice.
type Options struct {
	Vault           *stewardvault.Vault
	FactoryOpts     stewardprovider.FactoryOptions
	SessionManager  *stewardcli.SessionManager
	OnConfigUpdated func(api.StewardConfigPublic)
	Now             func() time.Time
}

// Handler serves /v1/steward/* routes.
type Handler struct {
	vault           *stewardvault.Vault
	factoryOpts     stewardprovider.FactoryOptions
	sessions        *stewardcli.SessionManager
	onConfigUpdated func(api.StewardConfigPublic)
	now             func() time.Time
}

// New constructs a Steward chat & profile HTTP handler.
func New(opts Options) *Handler {
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	sessions := opts.SessionManager
	if sessions == nil {
		sessions = stewardcli.NewSessionManager(stewardcli.SessionManagerOptions{
			FactoryOpts: opts.FactoryOpts,
			Now:         now,
		})
	}

	return &Handler{
		vault:           opts.Vault,
		factoryOpts:     opts.FactoryOpts,
		sessions:        sessions,
		onConfigUpdated: opts.OnConfigUpdated,
		now:             now,
	}
}

// Close idempotently drains and terminates all resident Steward CLI sessions.
func (h *Handler) Close() error {
	if h.sessions == nil {
		return nil
	}

	return h.sessions.Close()
}

// HandleGetConfig handles GET /v1/steward/config (all secrets masked).
func (h *Handler) HandleGetConfig(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, h.vault.Public())
}

// HandleUpdateConfig handles PUT /v1/steward/config.
func (h *Handler) HandleUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var req api.UpdateStewardConfigRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	updated, err := h.vault.UpdateConfig(req, h.now())
	if err != nil {
		httpapi.WriteError(w, mapStewardErr(err), err)

		return
	}

	h.sessions.InvalidateVault(h.vault)

	if h.onConfigUpdated != nil {
		h.onConfigUpdated(updated)
	}

	httpapi.WriteJSON(w, http.StatusOK, updated)
}

// HandleUpsertProvider handles PUT /v1/steward/providers/{id}.
func (h *Handler) HandleUpsertProvider(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req api.UpsertStewardProviderRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	item, err := h.vault.UpsertProvider(id, req, h.now())
	if err != nil {
		httpapi.WriteError(w, mapStewardErr(err), err)

		return
	}

	h.sessions.InvalidateVault(h.vault)

	httpapi.WriteJSON(w, http.StatusOK, item)
}

// HandleDeleteProvider handles DELETE /v1/steward/providers/{id}.
func (h *Handler) HandleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := h.vault.DeleteProvider(id); err != nil {
		httpapi.WriteError(w, mapStewardErr(err), err)

		return
	}

	h.sessions.InvalidateVault(h.vault)

	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

// HandleCloseSession handles POST /v1/steward/sessions/{id}/close.
func (h *Handler) HandleCloseSession(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !stewardcli.ValidSessionID(id) {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("%w: %q", stewardprovider.ErrBadSessionID, id))

		return
	}

	closed := h.sessions.CloseSession(id)
	httpapi.WriteJSON(w, http.StatusOK, api.StewardSessionCloseResponse{
		Closed:    closed,
		SessionID: id,
	})
}

// HandleTestProvider handles POST /v1/steward/test.
func (h *Handler) HandleTestProvider(w http.ResponseWriter, r *http.Request) {
	var req api.StewardTestRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	cfg, _, err := h.vault.ResolveProvider(req.ProviderID)
	if err != nil {
		httpapi.WriteError(w, mapStewardErr(err), err)

		return
	}

	provider, err := stewardfactory.BuildProvider(cfg, h.factoryOpts)
	if err != nil {
		httpapi.WriteError(w, mapStewardErr(err), err)

		return
	}

	res := provider.TestConnection(r.Context(), req.Model, req.Ping)
	httpapi.WriteJSON(w, http.StatusOK, api.StewardTestResponse{
		OK:         res.OK,
		ProviderID: cfg.ID,
		Kind:       cfg.Kind,
		Model:      res.Model,
		LatencyMS:  res.LatencyMS,
		Message:    res.Message,
	})
}

// HandleChat handles POST /v1/steward/chat as an SSE stream of normalized
// api.StewardStreamChunk events.
func (h *Handler) HandleChat(w http.ResponseWriter, r *http.Request) {
	var req api.StewardChatRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	if len(req.Messages) == 0 {
		httpapi.WriteError(w, http.StatusBadRequest, stewardprovider.ErrEmptyMessages)

		return
	}

	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID != "" && !stewardcli.ValidSessionID(sessionID) {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("%w: %q", stewardprovider.ErrBadSessionID, sessionID))

		return
	}

	cfg, enabled, err := h.vault.ResolveProvider(req.ProviderID)
	if err != nil {
		httpapi.WriteError(w, mapStewardErr(err), err)

		return
	}

	if !enabled {
		httpapi.WriteError(w, http.StatusConflict, stewardprovider.ErrStewardDisabled)

		return
	}

	if !cfg.Enabled {
		httpapi.WriteError(w, http.StatusConflict, fmt.Errorf("%w: %s", stewardprovider.ErrProviderDisabled, cfg.ID))

		return
	}

	chatReq := stewardprovider.ChatRequest{
		Model:         strings.TrimSpace(req.Model),
		Effort:        strings.TrimSpace(req.Effort),
		SystemPrompt:  stewardcli.MergeSystemPrompt(req.SystemPrompt, h.vault.SystemPrompt()),
		Temperature:   req.Temperature,
		Messages:      req.Messages,
		DeltaMessages: req.DeltaMessages,
		Tools:         req.Tools,
	}

	if sessionID != "" && stewardcli.SupportsResidentDialect(cfg) {
		h.handleResidentChat(w, r, sessionID, cfg, req, chatReq)

		return
	}

	if sessionID != "" {
		// Switching a warm tab to a non-resident provider closes its prior resident CLI process.
		h.sessions.CloseSession(sessionID)
	}

	h.handleOneshotChat(w, r, cfg, chatReq)
}

func (h *Handler) handleResidentChat(
	w http.ResponseWriter,
	r *http.Request,
	sessionID string,
	cfg stewardprovider.Config,
	req api.StewardChatRequest,
	chatReq stewardprovider.ChatRequest,
) {
	// Acquire the warm-session slot BEFORE writing SSE headers so 409/429
	// rejections return clean JSON HTTP errors rather than truncated streams (ADR 0023).
	lease, err := h.sessions.Acquire(
		sessionID,
		cfg,
		chatReq,
		h.vault.Temperature(),
		req.ProviderID,
		req.SystemPrompt,
	)
	if err != nil {
		httpapi.WriteError(w, mapStewardErr(err), err)

		return
	}

	writeChunk := startStewardSSE(w)

	if err := h.sessions.RunTurn(r.Context(), lease, chatReq, writeChunk); err != nil {
		if r.Context().Err() != nil {
			return
		}

		_ = writeChunk(api.StewardStreamChunk{Type: "error", Error: err.Error()})
		_ = writeChunk(api.StewardStreamChunk{Type: "done", SessionMode: stewardprovider.SessionModeWarm})
	}
}

func (h *Handler) handleOneshotChat(
	w http.ResponseWriter,
	r *http.Request,
	cfg stewardprovider.Config,
	chatReq stewardprovider.ChatRequest,
) {
	provider, err := stewardfactory.BuildProvider(cfg, h.factoryOpts)
	if err != nil {
		httpapi.WriteError(w, mapStewardErr(err), err)

		return
	}

	writeChunk := startStewardSSE(w)
	emit := func(ch api.StewardStreamChunk) error {
		if ch.Type == "done" && ch.SessionMode == "" {
			ch.SessionMode = stewardprovider.SessionModeOneshot
		}

		return writeChunk(ch)
	}

	if err := provider.StreamChat(r.Context(), chatReq, emit); err != nil {
		if r.Context().Err() != nil {
			return
		}

		_ = emit(api.StewardStreamChunk{Type: "error", Error: err.Error()})
		_ = emit(api.StewardStreamChunk{Type: "done", SessionMode: stewardprovider.SessionModeOneshot})
	}
}

func startStewardSSE(w http.ResponseWriter) func(api.StewardStreamChunk) error {
	// Clear the server's 60s WriteTimeout so streaming replies stay alive.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_ = rc.Flush()

	return func(ch api.StewardStreamChunk) error {
		raw, mErr := json.Marshal(ch)
		if mErr != nil {
			return mErr
		}

		if _, wErr := fmt.Fprintf(w, "data: %s\n\n", raw); wErr != nil {
			return wErr
		}

		_ = rc.Flush()

		return nil
	}
}

func mapStewardErr(err error) int {
	switch {
	case errors.Is(err, stewardprovider.ErrProviderUnknown):
		return http.StatusNotFound
	case errors.Is(err, stewardprovider.ErrSessionLimitReached):
		return http.StatusTooManyRequests
	case errors.Is(err, stewardprovider.ErrSessionManagerClosed):
		return http.StatusServiceUnavailable
	case errors.Is(err, stewardprovider.ErrBuiltinProtected),
		errors.Is(err, stewardprovider.ErrStewardDisabled),
		errors.Is(err, stewardprovider.ErrProviderDisabled),
		errors.Is(err, stewardprovider.ErrSessionBusy):
		return http.StatusConflict
	case errors.Is(err, stewardprovider.ErrBadProviderID),
		errors.Is(err, stewardprovider.ErrBadSessionID),
		errors.Is(err, stewardprovider.ErrInvalidKind),
		errors.Is(err, stewardprovider.ErrInvalidPermMode),
		errors.Is(err, stewardprovider.ErrInvalidLanguage),
		errors.Is(err, stewardprovider.ErrInvalidMaxActiveMissions),
		errors.Is(err, stewardprovider.ErrBadBaseURL),
		errors.Is(err, stewardprovider.ErrBadArg),
		errors.Is(err, stewardprovider.ErrEmptyMessages),
		errors.Is(err, stewardprovider.ErrUnsupportedKind):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
