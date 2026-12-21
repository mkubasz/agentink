package recordactivity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/redact"
)

// ErrMismatch means the body names another mission than the path.
var ErrMismatch = errors.New("recordactivity: mission_id in the body differs from the path")

// Publisher appends an event to a project's log and its projections.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Options wires the slice. Bus and Missions may be nil (no state events);
// Ended may be nil (no run ends but by session_end).
type Options struct {
	Bus      Publisher
	Missions *domain.Missions
	// Ended reports when a run that is not a mission (an expedition) ended,
	// so its timeline shows ended whatever its agent last sent.
	Ended func(id string) (time.Time, bool)
	// Live hears of each stored record, as a nudge with no content: the open
	// timeline reads the record through GET (ADR 0016, R12). May be nil.
	Live LivePublisher
	// OnTelemetryChanged fires when live subagent or shell telemetry of an
	// active mission changes. May be nil.
	OnTelemetryChanged func(missionID, project string, at time.Time)
	Now                func() time.Time
}

// LivePublisher fans a nudge out to open timelines.
type LivePublisher interface {
	Publish(api.EventStreamMessage)
}

// EventActivity is the type of the nudge on the activity stream.
const EventActivity = "activity"

const activityLockStripes = 128

// Handler records and reads mission activity.
type Handler struct {
	store              *activitylog.Store
	bus                Publisher
	missions           *domain.Missions
	ended              func(string) (time.Time, bool)
	live               LivePublisher
	onTelemetryChanged func(missionID, project string, at time.Time)
	now                func() time.Time

	// stripes orders append, decide and publish per mission without blocking
	// unrelated active missions behind one global mutex.
	stripes [activityLockStripes]sync.Mutex
	// recent holds, per stripe and under its lock, the fingerprints of the
	// last records of each mission, to drop a doubled hook delivery.
	recent [activityLockStripes]map[string][]recentRecord
}

func stripeOf(id string) int {
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(id))

	return int(hasher.Sum32() % activityLockStripes)
}

func (h *Handler) missionLock(id string) *sync.Mutex {
	return &h.stripes[stripeOf(id)]
}

// New wires the slice over the activity store.
func New(store *activitylog.Store, opts Options) *Handler {
	h := &Handler{
		store:              store,
		bus:                opts.Bus,
		missions:           opts.Missions,
		ended:              opts.Ended,
		live:               opts.Live,
		onTelemetryChanged: opts.OnTelemetryChanged,
		now:                opts.Now,
	}
	if h.now == nil {
		h.now = time.Now
	}

	return h
}

// Handle validates one agent record and appends it.
func (h *Handler) Handle(ctx context.Context, cmd Record) (api.MissionActivity, error) {
	rec := cmd.Activity
	if rec.MissionID == "" {
		rec.MissionID = cmd.ID
	}

	if rec.MissionID != cmd.ID {
		return api.MissionActivity{}, ErrMismatch
	}

	if !activitylog.ValidID(cmd.ID) {
		return api.MissionActivity{}, activitylog.ErrBadID
	}

	if err := domain.ValidateAgentActivity(rec); err != nil {
		return api.MissionActivity{}, err
	}

	rec.Input, rec.Output, rec.Text = masked(rec.Input), masked(rec.Output), masked(rec.Text)

	stripe := stripeOf(cmd.ID)
	lock := &h.stripes[stripe]
	lock.Lock()
	defer lock.Unlock()

	sum := fingerprint(rec)
	if seq, dup := h.duplicateOf(stripe, rec, sum); dup {
		rec.Seq = seq

		return rec, nil
	}

	stored, err := h.store.Append(rec)
	if err != nil {
		return api.MissionActivity{}, fmt.Errorf("recordactivity: %w", err)
	}

	h.remember(stripe, stored, sum)

	telemetryChanged := false
	if h.missions != nil {
		telemetryChanged = h.missions.UpdateActivityTelemetry(stored.MissionID, stored)
	}

	h.publishState(ctx, stored)

	if telemetryChanged && h.onTelemetryChanged != nil {
		h.onTelemetryChanged(stored.MissionID, stored.Project, stored.At)
	}

	if h.live != nil {
		h.live.Publish(api.EventStreamMessage{
			ID: strconv.FormatInt(stored.Seq, 10), Type: EventActivity,
			Project: stored.Project, Subject: "mission/" + stored.MissionID, At: stored.At,
		})
	}

	return stored, nil
}

// publishState emits MissionStateChanged into the mission's project log when
// the record moves its state (or binds a previously unknown agent session id).
// For externally registered sessions, a non-clear SessionEnd also marks the
// mission finished cleanly.
func (h *Handler) publishState(ctx context.Context, rec api.MissionActivity) {
	if h.bus == nil || h.missions == nil {
		return
	}

	view, ok := h.missions.Get(rec.MissionID)
	if !ok {
		return
	}

	cur := domain.ActivityStateOf(view)
	next, changed := domain.DecideActivityState(cur, rec)
	sessionID := strings.TrimSpace(rec.AgentSessionID)
	bindsSession := sessionID != "" && view.AgentSessionID != sessionID

	if changed || bindsSession {
		if !changed {
			next = cur
			if next.Since.IsZero() {
				next.Since = rec.At
			}
		}

		raw, err := json.Marshal(domain.MissionStateChangedData{
			MissionID:      rec.MissionID,
			State:          next.State,
			Tool:           next.Tool,
			Detail:         next.Detail,
			AgentSessionID: sessionID,
			Since:          next.Since,
		})
		if err == nil {
			now := h.now().UTC()
			_ = h.bus.Publish(ctx, eventlog.Envelope{
				ID:            eventlog.NewID(now),
				Type:          domain.EventMissionStateChanged,
				At:            now,
				Project:       domain.StreamProject(view.Project),
				Subject:       "mission/" + rec.MissionID,
				Rev:           1,
				CorrelationID: rec.MissionID,
				Data:          raw,
			})
		}
	}

	// Closing a manually opened/external session (e.g. Claude inside a shell Rex pane
	// or plain terminal) finishes the mission cleanly; ignore `/clear` resets and
	// subagent session events.
	if rec.Kind == api.ActivitySessionEnd && strings.TrimSpace(rec.SubagentID) == "" && !domain.IsTerminalMissionStatus(view.Status) &&
		(view.RuntimeKind == domain.RuntimeKindExternal || view.Workflow == "External Session") &&
		(rec.Text == nil || !strings.EqualFold(strings.TrimSpace(rec.Text.Text), "clear")) {
		raw, err := json.Marshal(domain.MissionFinishedData{MissionID: rec.MissionID, ExitCode: 0})
		if err == nil {
			now := h.now().UTC()
			_ = h.bus.Publish(ctx, eventlog.Envelope{
				ID:            eventlog.NewID(now),
				Type:          domain.EventMissionFinished,
				At:            now,
				Project:       domain.StreamProject(view.Project),
				Subject:       "mission/" + rec.MissionID,
				Rev:           1,
				CorrelationID: rec.MissionID,
				Data:          raw,
			})
		}
	}
}

// MarkHub adds a hub_stopped or hub_started marker to the timeline of every
// run still live (AQ4 A, R18): the timeline then shows when the hub was not
// listening. A run that ended, by its records, its mission's status or its
// expedition's, gets none. Errors are joined; one bad file stops no other.
func (h *Handler) MarkHub(kind string, at time.Time) error {
	ids, err := h.store.IDs()
	if err != nil {
		return fmt.Errorf("recordactivity: %w", err)
	}

	var errs []error

	for _, id := range ids {
		lock := h.missionLock(id)
		lock.Lock()

		if h.isLive(id) {
			if _, err := h.store.Append(domain.HubMarker(id, kind, at)); err != nil {
				errs = append(errs, fmt.Errorf("recordactivity: mark %s: %w", id, err))
			}
		}

		lock.Unlock()
	}

	return errors.Join(errs...)
}

// isLive reports whether a run may still be going: not ended by its records
// and not terminal by its mission or expedition.
func (h *Handler) isLive(id string) bool {
	if h.missions != nil {
		if view, ok := h.missions.Get(id); ok && domain.IsTerminalMissionStatus(view.Status) {
			return false
		}
	}

	st, err := h.stateOf(id)

	return err == nil && st.State != domain.ActivityEnded
}

// isMission reports whether the missions projection knows id.
func (h *Handler) isMission(id string) bool {
	if h.missions == nil {
		return false
	}

	_, ok := h.missions.Get(id)

	return ok
}

// stateOf is the activity state the timeline shows: a mission's from its
// projection, any other run's folded from its records.
func (h *Handler) stateOf(id string) (domain.ActivityState, error) {
	if h.missions != nil {
		if view, ok := h.missions.Get(id); ok {
			return domain.ActivityStateOf(view), nil
		}
	}

	all, err := h.store.All(id)
	if err != nil {
		return domain.ActivityState{}, fmt.Errorf("recordactivity: %w", err)
	}

	st := domain.FoldActivityState(all)

	if h.ended != nil {
		if at, ok := h.ended(id); ok {
			st = domain.EndedAt(st, at)
		}
	}

	return st, nil
}

// HandleRead returns one page of the timeline, optionally filtered by
// case-insensitive substring query (q) and/or activity kind bucket.
func (h *Handler) HandleRead(_ context.Context, q Read) (api.MissionActivityPage, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}

	limit = min(limit, MaxLimit)

	queryText := strings.TrimSpace(q.Query)
	kindFilter := strings.TrimSpace(strings.ToLower(q.Kind))
	filtered := queryText != "" || (kindFilter != "" && kindFilter != "all")

	var (
		recs         []api.MissionActivity
		next         int64
		totalRecords int
		totalMatched int
		err          error
	)

	if filtered {
		all, readErr := h.store.All(q.ID)
		if errors.Is(readErr, activitylog.ErrNotFound) && h.isMission(q.ID) {
			all, readErr = []api.MissionActivity{}, nil
		}

		if readErr != nil {
			return api.MissionActivityPage{}, fmt.Errorf("recordactivity: %w", readErr)
		}

		totalRecords = len(all)
		matched := make([]api.MissionActivity, 0, min(len(all), limit))
		needle := strings.ToLower(queryText)

		for _, rec := range all {
			if rec.Seq <= q.After {
				continue
			}

			if !matchesActivityKind(rec.Kind, kindFilter) {
				continue
			}

			if needle != "" && !matchesActivityQuery(rec, needle) {
				continue
			}

			totalMatched++

			if len(matched) < limit {
				matched = append(matched, rec)
				next = rec.Seq
			}
		}

		recs = matched

		if next == 0 {
			next = q.After
		}
	} else {
		recs, next, err = h.store.Read(q.ID, q.After, limit)
		if errors.Is(err, activitylog.ErrNotFound) && h.isMission(q.ID) {
			// A mission from before INK-8, or one no hook has reached yet: its
			// timeline is its lifecycle alone.
			recs, next, err = []api.MissionActivity{}, q.After, nil
		}

		if err != nil {
			return api.MissionActivityPage{}, fmt.Errorf("recordactivity: %w", err)
		}
	}

	st, err := h.stateOf(q.ID)
	if err != nil {
		return api.MissionActivityPage{}, err
	}

	page := api.MissionActivityPage{
		Records:      recs,
		NextAfter:    next,
		State:        st.State,
		TotalRecords: totalRecords,
		TotalMatched: totalMatched,
		Filtered:     filtered,
	}
	if !st.Since.IsZero() {
		since := st.Since
		page.Since = &since
	}

	return page, nil
}

func matchesActivityKind(kind, filter string) bool {
	switch filter {
	case "", "all":
		return true
	case "chat", "messages":
		return kind == api.ActivityPrompt || kind == api.ActivityTurnEnd || kind == api.ActivityNotification ||
			kind == api.ActivityAssistantMessage || kind == api.ActivityThinking
	case "tools":
		return kind == api.ActivityToolStart || kind == api.ActivityToolEnd || kind == api.ActivityToolFailed
	case "errors":
		return kind == api.ActivityToolFailed || kind == api.ActivityPermissionRequest
	default:
		return strings.EqualFold(kind, filter)
	}
}

func matchesActivityQuery(rec api.MissionActivity, needle string) bool {
	if strings.Contains(strings.ToLower(rec.Kind), needle) ||
		strings.Contains(strings.ToLower(rec.Tool), needle) ||
		strings.Contains(strings.ToLower(rec.Agent), needle) {
		return true
	}

	for _, c := range []*api.ClippedText{rec.Text, rec.Input, rec.Output} {
		if c != nil && strings.Contains(strings.ToLower(c.Text), needle) {
			return true
		}
	}

	return false
}

// ServeHTTP is POST /v1/missions/{id}/activity (Unix socket only).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var rec api.MissionActivity
	if err := httpapi.Decode(r, &rec); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	if _, err := h.Handle(r.Context(), Record{ID: r.PathValue("id"), Activity: rec}); err != nil {
		httpapi.WriteError(w, statusOf(err), err)

		return
	}

	httpapi.WriteJSON(w, http.StatusAccepted, struct{}{})
}

// ServeRead is GET /v1/missions/{id}/activity?after=&limit=&q=&kind=.
func (h *Handler) ServeRead(w http.ResponseWriter, r *http.Request) {
	after, err1 := parseInt(r.URL.Query().Get("after"))
	limit, err2 := parseInt(r.URL.Query().Get("limit"))

	if err := errors.Join(err1, err2); err != nil || after < 0 || limit < 0 {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("recordactivity: after and limit are non-negative integers"))

		return
	}

	page, err := h.HandleRead(r.Context(), Read{
		ID:    r.PathValue("id"),
		After: after,
		Limit: int(limit),
		Query: r.URL.Query().Get("q"),
		Kind:  r.URL.Query().Get("kind"),
	})
	if err != nil {
		httpapi.WriteError(w, statusOf(err), err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, page)
}

// masked repeats the adapter's pattern masking: an old or foreign adapter
// must not write a credential to disk.
func masked(c *api.ClippedText) *api.ClippedText {
	if c == nil {
		return nil
	}

	out := *c
	out.Text = redact.Patterns(c.Text)

	return &out
}

func parseInt(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}

	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("recordactivity: %w", err)
	}

	return n, nil
}

func statusOf(err error) int {
	switch {
	case errors.Is(err, activitylog.ErrBadID), errors.Is(err, activitylog.ErrTooLarge),
		errors.Is(err, domain.ErrBadActivity), errors.Is(err, ErrMismatch):
		return http.StatusBadRequest
	case errors.Is(err, activitylog.ErrNotFound):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}
