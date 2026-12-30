package recordactivity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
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
	Missions *agentmission.Missions
	// Ended reports when a run that is not a mission (an expedition) ended,
	// so its timeline shows ended whatever its agent last sent.
	Ended func(id string) (time.Time, bool)
	// Live hears of each stored record, as a nudge with no content: the open
	// timeline reads the record through GET (ADR 0016, R12). May be nil.
	Live LivePublisher
	// OnTelemetryChanged fires when live subagent or shell telemetry of an
	// active mission changes. May be nil.
	OnTelemetryChanged func(missionID, project string, at time.Time)
	// OnTurnEnd fires when an agent ended its turn, also a mission's of another
	// machine. It must not wait. May be nil.
	OnTurnEnd func(missionID string)
	Logger    *slog.Logger // nil discards
	Now       func() time.Time
}

// LivePublisher fans a nudge out to open timelines.
type LivePublisher interface {
	Publish(api.EventStreamMessage)
}

// EventActivity is the type of the nudge on the activity stream.
const EventActivity = "activity"

const activityLockStripes = 128

// finishTimeout bounds the end of a session, with the wait for another one's.
const finishTimeout = 5 * time.Second

// Handler records and reads mission activity.
type Handler struct {
	store              *activitylog.Store
	bus                Publisher
	missions           *agentmission.Missions
	ended              func(string) (time.Time, bool)
	live               LivePublisher
	onTelemetryChanged func(missionID, project string, at time.Time)
	onTurnEnd          func(missionID string)
	logger             *slog.Logger
	now                func() time.Time

	// stripes orders append, decide and publish per mission without blocking
	// unrelated active missions behind one global mutex.
	stripes [activityLockStripes]sync.Mutex
	// recent holds, per stripe and under its lock, the fingerprints of the
	// last records of each mission, to drop a doubled hook delivery.
	recent [activityLockStripes]map[string][]recentRecord
	// origins hold, the same way, the last number of each epoch for the missions of
	// other machines.
	origins [activityLockStripes]map[string]map[string]uint64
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
		onTurnEnd:          opts.OnTurnEnd,
		logger:             opts.Logger,
		now:                opts.Now,
	}
	if h.now == nil {
		h.now = time.Now
	}

	if h.logger == nil {
		h.logger = slog.New(slog.DiscardHandler)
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

	if err := activity.ValidateAgentActivity(rec); err != nil {
		return api.MissionActivity{}, err
	}

	rec.Input, rec.Output, rec.Text = masked(rec.Input), masked(rec.Output), masked(rec.Text)

	stored, ends, err := h.record(ctx, cmd, rec)
	if ends != nil {
		h.finish(ctx, *ends) // it may wait, and the next records of the stripe must not
	}

	return stored, err
}

// record appends rec and tells of it. It returns the session that rec closes.
func (h *Handler) record(ctx context.Context, cmd Record, rec api.MissionActivity) (stored api.MissionActivity, ends *api.MissionView, err error) {
	stripe := stripeOf(cmd.ID)
	lock := &h.stripes[stripe]
	lock.Lock()
	defer lock.Unlock()

	sum := fingerprint(rec)

	seq, has, err := h.has(stripe, cmd, rec, sum)
	if err != nil {
		return api.MissionActivity{}, nil, err
	}

	if has {
		rec.Seq = seq

		return rec, nil, nil
	}

	rec.OriginSeq = cmd.Origin

	stored, err = h.store.Append(rec)
	if err != nil {
		return api.MissionActivity{}, nil, fmt.Errorf("recordactivity: %w", err)
	}

	if o := cmd.Origin; o != nil {
		h.origins[stripe][rec.MissionID][o.Epoch] = o.N
	}

	h.remember(stripe, stored, sum)

	return stored, h.tell(ctx, stored), nil
}

// tell passes a stored record on to what follows a mission. It returns the session
// that the record closes.
func (h *Handler) tell(ctx context.Context, stored api.MissionActivity) (ends *api.MissionView) {
	telemetryChanged := false
	if h.missions != nil {
		telemetryChanged = h.missions.UpdateActivityTelemetry(stored.MissionID, stored)
	}

	ends = h.publishState(ctx, stored)

	if telemetryChanged && h.onTelemetryChanged != nil {
		h.onTelemetryChanged(stored.MissionID, stored.Project, stored.At)
	}

	if h.onTurnEnd != nil && stored.Kind == api.ActivityTurnEnd && strings.TrimSpace(stored.SubagentID) == "" {
		h.onTurnEnd(stored.MissionID)
	}

	if h.live != nil {
		h.live.Publish(api.EventStreamMessage{
			ID: strconv.FormatInt(stored.Seq, 10), Type: EventActivity,
			Project: stored.Project, Subject: "mission/" + stored.MissionID, At: stored.At,
		})
	}

	return ends
}

// publishState emits MissionStateChanged into the mission's project log when
// the record moves its state (or binds a previously unknown agent session id).
// It returns the externally registered session that a non-clear SessionEnd closes.
func (h *Handler) publishState(ctx context.Context, rec api.MissionActivity) (ends *api.MissionView) {
	if h.bus == nil || h.missions == nil {
		return nil
	}

	unlock := h.missions.LockState(rec.MissionID)
	defer unlock()

	view, ok := h.missions.Get(rec.MissionID)
	if !ok {
		return nil
	}

	cur := agentmission.ActivityStateOf(view)
	if activity.IsLateRecord(view.AgentSessionID, cur, rec) {
		return nil
	}

	next, changed := activity.DecideActivityState(cur, rec)
	sessionID := strings.TrimSpace(rec.AgentSessionID)
	bindsSession := sessionID != "" && view.AgentSessionID != sessionID

	if changed || bindsSession {
		if !changed {
			next = cur
			if next.Since.IsZero() {
				next.Since = rec.At
			}
		}

		h.publishMissionEvent(ctx, view.Project, rec.MissionID, activity.EventMissionStateChanged, activity.MissionStateChangedData{
			MissionID:          rec.MissionID,
			State:              next.State,
			Tool:               next.Tool,
			Detail:             next.Detail,
			SubagentID:         next.SubagentID,
			ToolCallID:         next.ToolCallID,
			PendingPermissions: next.PendingPermissions,
			AgentSessionID:     sessionID,
			Since:              next.Since,
		})
	}

	if !endsExternalSession(rec, view) {
		return nil
	}

	if sessionID != "" {
		view.AgentSessionID = sessionID
	}

	return &view
}

// finish ends a session that its agent closed, unless somebody else ended it first
// or started another agent in it. The hook that brought the record may stop waiting
// meanwhile.
func (h *Handler) finish(ctx context.Context, view api.MissionView) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()

	release, err := h.missions.Claim(ctx, view.MissionID)
	if err != nil {
		h.logger.WarnContext(ctx, "recordactivity: a closed session was not ended", "mission_id", view.MissionID, "err", err)

		return
	}

	defer release()

	now, ok := h.missions.Get(view.MissionID)
	if !ok || agentmission.IsTerminalMissionStatus(now.Status) || now.AgentSessionID != view.AgentSessionID || !maps.Equal(now.Handle, view.Handle) {
		return
	}

	fin := agentmission.FinishedData{MissionID: view.MissionID}

	if view.Host == "" {
		end := gitrepo.ReadState(ctx, view.Cwd)
		fin.EndState = agentmission.EndState{EndCommit: end.Head, EndDirty: end.Dirty}
	}

	h.publishMissionEvent(ctx, view.Project, view.MissionID, agentmission.EventMissionFinished, fin)
}

// endsExternalSession reports whether rec closes a manually opened/external
// session (e.g. Claude inside a shell Rex pane or plain terminal), which
// finishes the mission cleanly; `/clear` resets and subagent session events do
// not count.
func endsExternalSession(rec api.MissionActivity, view api.MissionView) bool {
	return rec.Kind == api.ActivitySessionEnd && strings.TrimSpace(rec.SubagentID) == "" && !agentmission.IsTerminalMissionStatus(view.Status) &&
		(view.RuntimeKind == runtime.RuntimeKindExternal || view.Workflow == "External Session") &&
		(rec.Text == nil || !strings.EqualFold(strings.TrimSpace(rec.Text.Text), "clear"))
}

// publishMissionEvent appends one mission-scoped event to the mission's project
// log; an event that cannot be encoded or published is dropped.
func (h *Handler) publishMissionEvent(ctx context.Context, project, missionID, eventType string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}

	now := h.now().UTC()
	_ = h.bus.Publish(ctx, eventlog.Envelope{
		ID:            eventlog.NewID(now),
		Type:          eventType,
		At:            now,
		Project:       agentmission.StreamProject(project),
		Subject:       "mission/" + missionID,
		Rev:           1,
		CorrelationID: missionID,
		Data:          raw,
	})
}

// MarkHub adds a hub_stopped or hub_started marker to the timeline of every
// run still live (AQ4 A, R18): the timeline then shows when the hub was not
// listening. A run that ended, by its records, its mission's status or its
// expedition's, gets none, nor does one on another machine. Errors are joined; one bad file stops no other.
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
			if _, err := h.store.Append(activity.HubMarker(id, kind, at)); err != nil {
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
		if view, ok := h.missions.Get(id); ok && (view.Host != "" || agentmission.IsTerminalMissionStatus(view.Status)) {
			return false // a machine keeps the entries while the hub is down
		}
	}

	st, err := h.stateOf(id)

	return err == nil && st.State != activity.ActivityEnded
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
func (h *Handler) stateOf(id string) (activity.State, error) {
	if h.missions != nil {
		if view, ok := h.missions.Get(id); ok {
			return agentmission.ActivityStateOf(view), nil
		}
	}

	all, err := h.store.All(id)
	if err != nil {
		return activity.State{}, fmt.Errorf("recordactivity: %w", err)
	}

	st := activity.FoldActivityState(all)

	return h.applyEnded(id, st), nil
}

func (h *Handler) applyEnded(id string, st activity.State) activity.State {
	if h.ended != nil {
		if at, ok := h.ended(id); ok {
			return activity.EndedAt(st, at)
		}
	}

	return st
}

// stateForWindow computes the timeline state for win. Reverse-paged reads on
// non-mission runs (such as Scout expeditions) fold from tail records without
// scanning the entire file unless the tail contains no state-changing records.
func (h *Handler) stateForWindow(id string, win activityWindow) (activity.State, error) {
	if win.hasMoreBefore == nil {
		return h.stateOf(id)
	}

	if h.missions != nil {
		if view, ok := h.missions.Get(id); ok {
			return agentmission.ActivityStateOf(view), nil
		}
	}

	recs := win.recs
	hasMore := *win.hasMoreBefore

	if !win.fromTail {
		var err error

		recs, hasMore, err = h.store.ReadTail(id, DefaultLimit)
		if err != nil {
			return activity.State{}, fmt.Errorf("recordactivity: %w", err)
		}
	}

	return h.foldTailState(id, recs, hasMore)
}

func (h *Handler) foldTailState(id string, recs []api.MissionActivity, hasMore bool) (activity.State, error) {
	st := activity.FoldActivityState(recs)
	if st.State == "" && hasMore {
		all, err := h.store.All(id)
		if err != nil {
			return activity.State{}, fmt.Errorf("recordactivity: %w", err)
		}

		st = activity.FoldActivityState(all)
	}

	return h.applyEnded(id, st), nil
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
	filtered := isFilteredRead(queryText, kindFilter)

	var (
		win activityWindow
		err error
	)

	switch {
	case q.Tail > 0:
		win, err = h.readTail(q.ID, min(q.Tail, MaxLimit))
	case q.Before > 0:
		win, err = h.readBefore(q.ID, q.Before, limit)
	case filtered:
		win, err = h.readFiltered(q, limit, queryText, kindFilter)
	default:
		win, err = h.readUnfiltered(q, limit)
	}

	if err != nil {
		return api.MissionActivityPage{}, err
	}

	st, err := h.stateForWindow(q.ID, win)
	if err != nil {
		return api.MissionActivityPage{}, err
	}

	page := api.MissionActivityPage{
		Records:       win.recs,
		NextAfter:     win.next,
		HasMoreBefore: win.hasMoreBefore,
		State:         st.State,
		TotalRecords:  win.totalRecords,
		TotalMatched:  win.totalMatched,
		Filtered:      filtered,
	}
	if !st.Since.IsZero() {
		since := st.Since
		page.Since = &since
	}

	return page, nil
}

// activityWindow is one page of records with optional reverse-paging metadata
// and the counts a filtered read reports.
type activityWindow struct {
	recs          []api.MissionActivity
	next          int64
	hasMoreBefore *bool
	fromTail      bool
	totalRecords  int
	totalMatched  int
}

func (h *Handler) readTail(id string, limit int) (activityWindow, error) {
	recs, hasMore, err := h.store.ReadTail(id, limit)
	if errors.Is(err, activitylog.ErrNotFound) && h.isMission(id) {
		recs, hasMore, err = []api.MissionActivity{}, false, nil
	}

	if err != nil {
		return activityWindow{}, fmt.Errorf("recordactivity: %w", err)
	}

	var next int64
	if len(recs) > 0 {
		next = recs[len(recs)-1].Seq
	}

	return activityWindow{
		recs:          recs,
		next:          next,
		hasMoreBefore: &hasMore,
		fromTail:      true,
	}, nil
}

func (h *Handler) readBefore(id string, before int64, limit int) (activityWindow, error) {
	recs, hasMore, err := h.store.ReadBefore(id, before, limit)
	if errors.Is(err, activitylog.ErrNotFound) && h.isMission(id) {
		recs, hasMore, err = []api.MissionActivity{}, false, nil
	}

	if err != nil {
		return activityWindow{}, fmt.Errorf("recordactivity: %w", err)
	}

	var next int64
	if len(recs) > 0 {
		next = recs[len(recs)-1].Seq
	}

	return activityWindow{
		recs:          recs,
		next:          next,
		hasMoreBefore: &hasMore,
	}, nil
}

// readFiltered scans the whole timeline for records after q.After matching the
// query text and kind bucket, keeping the first limit of them.
func (h *Handler) readFiltered(q Read, limit int, queryText, kindFilter string) (activityWindow, error) {
	all, readErr := h.store.All(q.ID)
	if errors.Is(readErr, activitylog.ErrNotFound) && h.isMission(q.ID) {
		all, readErr = []api.MissionActivity{}, nil
	}

	if readErr != nil {
		return activityWindow{}, fmt.Errorf("recordactivity: %w", readErr)
	}

	win := activityWindow{totalRecords: len(all)}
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

		win.totalMatched++

		if len(matched) < limit {
			matched = append(matched, rec)
			win.next = rec.Seq
		}
	}

	win.recs = matched

	if win.next == 0 {
		win.next = q.After
	}

	return win, nil
}

// readUnfiltered reads one page straight from the store.
func (h *Handler) readUnfiltered(q Read, limit int) (activityWindow, error) {
	recs, next, err := h.store.Read(q.ID, q.After, limit)
	if errors.Is(err, activitylog.ErrNotFound) && h.isMission(q.ID) {
		// A mission from before INK-8, or one no hook has reached yet: its
		// timeline is its lifecycle alone.
		recs, next, err = []api.MissionActivity{}, q.After, nil
	}

	if err != nil {
		return activityWindow{}, fmt.Errorf("recordactivity: %w", err)
	}

	return activityWindow{recs: recs, next: next}, nil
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

// ServeRead is GET /v1/missions/{id}/activity?after=&tail=&before=&limit=&q=&kind=.
func (h *Handler) ServeRead(w http.ResponseWriter, r *http.Request) {
	readReq, err := parseReadQuery(r)
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	page, err := h.HandleRead(r.Context(), readReq)
	if err != nil {
		httpapi.WriteError(w, statusOf(err), err)

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, page)
}

func parseReadQuery(r *http.Request) (Read, error) {
	qv := r.URL.Query()

	after, errAfter := parseInt(qv.Get("after"))
	limit, errLimit := parseInt(qv.Get("limit"))

	if err := errors.Join(errAfter, errLimit); err != nil || after < 0 || limit < 0 {
		return Read{}, errors.New("recordactivity: after and limit are non-negative integers")
	}

	tail, hasTail, errTail := parsePositiveInt(qv, "tail")
	before, hasBefore, errBefore := parsePositiveInt(qv, "before")

	if err := errors.Join(errTail, errBefore); err != nil {
		return Read{}, err
	}

	hasAfter := qv.Get("after") != ""
	queryText := qv.Get("q")
	kindFilter := qv.Get("kind")

	if err := validateReadMode(hasAfter, hasTail, hasBefore, queryText, kindFilter); err != nil {
		return Read{}, err
	}

	return Read{
		ID:     r.PathValue("id"),
		After:  after,
		Tail:   int(min(tail, MaxLimit)),
		Before: before,
		Limit:  int(min(limit, MaxLimit)),
		Query:  queryText,
		Kind:   kindFilter,
	}, nil
}

func parsePositiveInt(qv url.Values, key string) (int64, bool, error) {
	if !qv.Has(key) {
		return 0, false, nil
	}

	n, err := strconv.ParseInt(qv.Get(key), 10, 64)
	if err != nil || n <= 0 {
		return 0, true, fmt.Errorf("recordactivity: %s must be a positive integer", key)
	}

	return n, true, nil
}

func isFilteredRead(queryText, kindFilter string) bool {
	q := strings.TrimSpace(queryText)
	k := strings.TrimSpace(strings.ToLower(kindFilter))

	return q != "" || (k != "" && k != "all")
}

func validateReadMode(hasAfter, hasTail, hasBefore bool, queryText, kindFilter string) error {
	if (hasTail && hasAfter) || (hasTail && hasBefore) || (hasAfter && hasBefore) {
		return errors.New("recordactivity: after, tail, and before are mutually exclusive")
	}

	if (hasTail || hasBefore) && isFilteredRead(queryText, kindFilter) {
		return errors.New("recordactivity: tail and before cannot be combined with q or kind filters")
	}

	return nil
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
		errors.Is(err, activity.ErrBadActivity), errors.Is(err, ErrMismatch):
		return http.StatusBadRequest
	case errors.Is(err, activitylog.ErrNotFound):
		return http.StatusNotFound
	default:
		return http.StatusInternalServerError
	}
}
