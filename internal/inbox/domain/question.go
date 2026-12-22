// Package domain is the inbox context: the lifecycle of a question from the
// moment an agent asks it to the moment its answer is delivered (ADR 0001).
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Event types the inbox folds.
const (
	EventAsked          = "QuestionAsked"
	EventWithdrawn      = "QuestionWithdrawn"
	EventRendered       = "PageRendered"
	EventPublished      = "PagePublished"
	EventReceived       = "InkReceived"
	EventRecognized     = "AnswerRecognized"
	EventConfirming     = "ConfirmationRequested"
	EventConfirmed      = "AnswerConfirmed"
	EventBatchConfirmed = "AnswerBatchConfirmed"
	EventRejected       = "AnswerRejected"
	EventDelivered      = "AnswerDelivered"
	EventDeliveryFailed = "DeliveryFailed"
)

// Statuses a question moves through; the inbox shows every one but the last two.
const (
	StatusAsked      = "asked"
	StatusRendered   = "rendered"
	StatusPublished  = "published"
	StatusReceived   = "received"
	StatusConfirming = "confirming"
	StatusConfirmed  = "confirmed"
	StatusDelivered  = "delivered"
	StatusWithdrawn  = "withdrawn"
)

// Asked is the payload of QuestionAsked: the question as the agent gave it
// (contracts/question.schema.json) and the hash that defines its revision.
type Asked struct {
	Question    json.RawMessage `json:"question"`
	ContentHash string          `json:"content_hash"`
	// Host is the registered machine whose agent asked; empty on the Mac (ADR 0022).
	Host string `json:"host,omitempty"`
}

// head is the part of a question the inbox projections index.
type head struct {
	Kind      string   `json:"kind"`
	Title     string   `json:"title"`
	Critical  bool     `json:"critical"`
	SpecID    string   `json:"spec_id"`
	MissionID string   `json:"mission_id"`
	RoundID   string   `json:"round_id"`
	PlanID    string   `json:"plan_id"`
	Area      string   `json:"area"`
	Tags      []string `json:"tags"`
	Spec      *struct {
		Path string `json:"path"`
	} `json:"spec"`
}

var specIDPrefixRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,15}-[0-9]+)(?:-|\.|$)`)

// DeriveSpecID returns explicit if set, otherwise extracts a leading spec ID
// (e.g. INK-3) from specPath's file name.
func DeriveSpecID(explicit, specPath string) string {
	if explicit != "" {
		return explicit
	}

	if specPath == "" {
		return ""
	}

	m := specIDPrefixRe.FindStringSubmatch(path.Base(specPath))
	if len(m) == 2 {
		return m[1]
	}

	return ""
}

// IsPendingStatus reports whether a question still awaits an owner answer
// (every status strictly before confirmed).
func IsPendingStatus(status string) bool {
	switch status {
	case StatusAsked, StatusRendered, StatusPublished, StatusReceived, StatusConfirming:
		return true
	default:
		return false
	}
}

// PlanLookup resolves a base plan id for a (project, specID) pair at query time.
type PlanLookup func(project, specID string) string

// InboxFilter narrows inbox listings by project, status bucket and context.
type InboxFilter struct {
	Project   string
	Status    string // "", "pending", "answered", "all"
	SpecID    string
	MissionID string
	RoundID   string
	PlanID    string
	Area      string
	Tag       string
}

// ContentHash is the hash of what the owner sees: kind, title, body, options
// and items. A change to any of them is a new question revision (ADR 0005).
func ContentHash(question json.RawMessage) (string, error) {
	var q struct {
		Kind    string          `json:"kind"`
		Title   string          `json:"title"`
		Body    string          `json:"body"`
		Options json.RawMessage `json:"options"`
		Items   json.RawMessage `json:"items"`
	}

	if err := json.Unmarshal(question, &q); err != nil {
		return "", fmt.Errorf("inbox: content hash: %w", err)
	}

	canon, err := json.Marshal(q)
	if err != nil {
		return "", fmt.Errorf("inbox: content hash: %w", err)
	}

	sum := sha256.Sum256(canon)

	return hex.EncodeToString(sum[:16]), nil
}

// Inbox is the projection the owner reads: every open question, critical
// ones first, then the oldest. It is rebuilt from the log at start.
type Inbox struct {
	mu   sync.RWMutex
	rows map[string]api.InboxRow
}

// NewInbox returns an empty inbox.
func NewInbox() *Inbox { return &Inbox{rows: map[string]api.InboxRow{}} }

// Apply folds one event; unrelated types are ignored.
func (in *Inbox) Apply(e eventlog.Envelope) error {
	in.mu.Lock()
	defer in.mu.Unlock()

	switch e.Type {
	case EventAsked:
		return in.applyAsked(e)
	case EventRendered, EventPublished, EventReceived, EventRecognized, EventConfirming, EventConfirmed:
		in.setStatus(questionID(e.Subject), statusFor(e.Type))
	case EventDeliveryFailed:
		in.applyDeliveryFailed(e)
	case EventDelivered, EventWithdrawn:
		delete(in.rows, questionID(e.Subject))
	}

	return nil
}

func (in *Inbox) applyDeliveryFailed(e eventlog.Envelope) {
	id := questionID(e.Subject)

	row, ok := in.rows[id]
	if !ok || row.Status != StatusConfirmed {
		return
	}

	row.DeliveryError = extractDeliveryError(e.Data)
	at := e.At.UTC()
	row.DeliveryFailedAt = &at
	in.rows[id] = row
}

func (in *Inbox) applyAsked(e eventlog.Envelope) error {
	var d Asked
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("inbox: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	var h head
	if err := json.Unmarshal(d.Question, &h); err != nil {
		return fmt.Errorf("inbox: bad question in %s: %w", e.ID, err)
	}

	id := questionID(e.Subject)

	rev := e.Rev
	if rev <= 0 {
		rev = 1
	}

	specPath := ""
	if h.Spec != nil {
		specPath = h.Spec.Path
	}

	in.rows[id] = api.InboxRow{
		QuestionID: id, Project: e.Project, Rev: rev, Kind: h.Kind, Title: h.Title,
		Critical: h.Critical, Status: StatusAsked,
		SpecID: DeriveSpecID(h.SpecID, specPath), MissionID: h.MissionID, RoundID: h.RoundID, PlanID: h.PlanID, Area: h.Area,
		Tags: append([]string(nil), h.Tags...), AskedAt: e.At, Host: d.Host,
	}

	return nil
}

func (in *Inbox) setStatus(id, status string) {
	if row, ok := in.rows[id]; ok {
		row.Status = status
		if status == StatusConfirmed {
			row.DeliveryError = ""
			row.DeliveryFailedAt = nil
		}

		in.rows[id] = row
	}
}

func statusFor(eventType string) string {
	switch eventType {
	case EventRendered:
		return StatusRendered
	case EventPublished:
		return StatusPublished
	case EventReceived, EventRecognized:
		return StatusReceived
	case EventConfirming:
		return StatusConfirming
	case EventConfirmed:
		return StatusConfirmed
	case EventDelivered:
		return StatusDelivered
	default:
		return StatusAsked
	}
}

func questionID(subject string) string {
	const prefix = "question/"
	if len(subject) > len(prefix) && subject[:len(prefix)] == prefix {
		return subject[len(prefix):]
	}

	return subject
}

// Rows returns the open questions, for one project or all, critical first,
// then oldest first.
func (in *Inbox) Rows(project string) []api.InboxRow {
	in.mu.RLock()
	defer in.mu.RUnlock()

	out := make([]api.InboxRow, 0, len(in.rows))

	for _, r := range in.rows {
		if project == "" || r.Project == project {
			out = append(out, r)
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Critical != out[j].Critical {
			return out[i].Critical
		}

		if !out[i].AskedAt.Equal(out[j].AskedAt) {
			return out[i].AskedAt.Before(out[j].AskedAt)
		}

		return out[i].QuestionID < out[j].QuestionID
	})

	return out
}

// Open counts questions awaiting an owner answer (status before confirmed).
func (in *Inbox) Open() int {
	in.mu.RLock()
	defer in.mu.RUnlock()

	n := 0

	for _, r := range in.rows {
		if IsPendingStatus(r.Status) {
			n++
		}
	}

	return n
}

// Now is the clock the slices use; tests replace it.
var Now = time.Now

// Questions is the projection behind `agentink-cli answer`: every question the hub
// has seen, its status, and the confirmed answer with the owner's words.
// Unlike the Inbox it keeps delivered and withdrawn questions.
type Questions struct {
	mu   sync.RWMutex
	byID map[string]api.Question
}

// NewQuestions returns an empty projection.
func NewQuestions() *Questions { return &Questions{byID: map[string]api.Question{}} }

// confirmed is the part of an AnswerConfirmed payload the projection keeps.
type confirmed struct {
	Words       string `json:"words"`
	ConfirmedAt string `json:"confirmed_at"`
}

// Apply folds one event; unrelated types are ignored.
func (qs *Questions) Apply(e eventlog.Envelope) error {
	qs.mu.Lock()
	defer qs.mu.Unlock()

	id := questionID(e.Subject)

	switch e.Type {
	case EventAsked:
		return qs.applyAsked(e, id)
	case EventConfirmed:
		return qs.applyConfirmed(e, id)
	case EventDeliveryFailed:
		qs.applyDeliveryFailed(e, id)
	case EventRendered, EventPublished, EventReceived, EventRecognized, EventConfirming, EventDelivered:
		qs.setStatus(id, statusFor(e.Type))
	case EventWithdrawn:
		qs.setStatus(id, StatusWithdrawn)
	}

	return nil
}

func (qs *Questions) applyDeliveryFailed(e eventlog.Envelope, id string) {
	q, ok := qs.byID[id]
	if !ok || q.Status != StatusConfirmed {
		return
	}

	q.DeliveryError = extractDeliveryError(e.Data)
	at := e.At.UTC()
	q.DeliveryFailedAt = &at
	qs.byID[id] = q
}

func extractDeliveryError(data json.RawMessage) string {
	var d struct {
		Reason string `json:"reason"`
	}

	_ = json.Unmarshal(data, &d)
	if reason := strings.TrimSpace(d.Reason); reason != "" {
		return reason
	}

	return "delivery failed"
}

func (qs *Questions) applyAsked(e eventlog.Envelope, id string) error {
	var d Asked
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("inbox: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	var h head
	if err := json.Unmarshal(d.Question, &h); err != nil {
		return fmt.Errorf("inbox: bad question in %s: %w", e.ID, err)
	}

	rev := e.Rev
	if rev <= 0 {
		rev = 1
	}

	specPath := ""
	if h.Spec != nil {
		specPath = h.Spec.Path
	}

	qs.byID[id] = api.Question{
		QuestionID: id, Project: e.Project, Rev: rev, Kind: h.Kind, Title: h.Title,
		Critical: h.Critical, Status: StatusAsked,
		SpecID: DeriveSpecID(h.SpecID, specPath), MissionID: h.MissionID, RoundID: h.RoundID, PlanID: h.PlanID, Area: h.Area,
		Tags:     append([]string(nil), h.Tags...),
		Question: append(json.RawMessage(nil), d.Question...),
		AskedAt:  e.At,
		Host:     d.Host,
	}

	return nil
}

func (qs *Questions) applyConfirmed(e eventlog.Envelope, id string) error {
	q, ok := qs.byID[id]
	if !ok {
		return fmt.Errorf("inbox: %s for unknown question %s", e.Type, id)
	}

	var c confirmed
	if err := json.Unmarshal(e.Data, &c); err != nil {
		return fmt.Errorf("inbox: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	at := e.At
	if t, err := time.Parse(time.RFC3339Nano, c.ConfirmedAt); err == nil {
		at = t
	}

	q.Status = StatusConfirmed

	q.Answer = append(json.RawMessage(nil), e.Data...)
	q.Words = c.Words
	q.ConfirmedAt = &at
	q.DeliveryError = ""
	q.DeliveryFailedAt = nil
	qs.byID[id] = q

	return nil
}

// setStatus moves a known question to status; withdrawn is terminal, so a
// late page or ink event never revives a question the owner took back.
func (qs *Questions) setStatus(id, status string) {
	if q, ok := qs.byID[id]; ok && q.Status != StatusWithdrawn {
		q.Status = status
		if status == StatusDelivered {
			q.DeliveryError = ""
			q.DeliveryFailedAt = nil
		}

		qs.byID[id] = q
	}
}

// Get returns one question, or false when the hub never saw it.
func (qs *Questions) Get(id string) (api.Question, bool) {
	qs.mu.RLock()
	defer qs.mu.RUnlock()

	q, ok := qs.byID[id]
	if ok {
		q.Tags = append([]string(nil), q.Tags...)
		q.Question = append(json.RawMessage(nil), q.Question...)
		q.Answer = append(json.RawMessage(nil), q.Answer...)
		q.ConfirmedAt = cloneTimePtr(q.ConfirmedAt)
		q.DeliveryFailedAt = cloneTimePtr(q.DeliveryFailedAt)
	}

	return q, ok
}

// HostAwaiting returns the questions of registered machines whose confirmed answer
// was neither delivered nor failed: answers that may not have gone on the link.
func (qs *Questions) HostAwaiting() []api.Question {
	qs.mu.RLock()

	ids := make([]string, 0)

	for id, q := range qs.byID {
		if q.Host != "" && q.Status == StatusConfirmed && q.DeliveryError == "" {
			ids = append(ids, id)
		}
	}

	qs.mu.RUnlock()

	slices.Sort(ids)

	out := make([]api.Question, 0, len(ids))

	for _, id := range ids {
		if q, ok := qs.Get(id); ok {
			out = append(out, q)
		}
	}

	return out
}

// Rows returns inbox rows matching f, deriving PlanID through planLookup when
// a question names a spec_id without an explicit plan_id.
func (qs *Questions) Rows(f InboxFilter, planLookup PlanLookup) []api.InboxRow {
	qs.mu.RLock()
	defer qs.mu.RUnlock()

	out := make([]api.InboxRow, 0, len(qs.byID))

	for _, q := range qs.byID {
		row, ok := matchQuestionRow(q, f, planLookup)
		if !ok {
			continue
		}

		out = append(out, row)
	}

	sortInboxRows(out, f.Status == "answered")

	return out
}

func matchQuestionRow(q api.Question, f InboxFilter, planLookup PlanLookup) (api.InboxRow, bool) {
	if !matchesStatus(q.Status, f.Status) {
		return api.InboxRow{}, false
	}

	if f.Project != "" && q.Project != f.Project {
		return api.InboxRow{}, false
	}

	planID := q.PlanID
	if planID == "" && q.SpecID != "" && planLookup != nil {
		planID = planLookup(q.Project, q.SpecID)
	}

	if !matchesContext(q, planID, f) {
		return api.InboxRow{}, false
	}

	return api.InboxRow{
		QuestionID: q.QuestionID, Project: q.Project, Rev: q.Rev,
		Kind: q.Kind, Title: q.Title, Critical: q.Critical, Status: q.Status,
		SpecID: q.SpecID, MissionID: q.MissionID, RoundID: q.RoundID, PlanID: planID, Area: q.Area,
		Tags: append([]string(nil), q.Tags...), AskedAt: q.AskedAt, AnsweredAt: cloneTimePtr(q.ConfirmedAt),
		DeliveryError: q.DeliveryError, DeliveryFailedAt: cloneTimePtr(q.DeliveryFailedAt), Host: q.Host,
	}, true
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}

	c := *t

	return &c
}

func matchesContext(q api.Question, planID string, f InboxFilter) bool {
	if f.SpecID != "" && q.SpecID != f.SpecID {
		return false
	}

	if f.MissionID != "" && q.MissionID != f.MissionID {
		return false
	}

	if f.RoundID != "" && q.RoundID != f.RoundID {
		return false
	}

	if f.PlanID != "" && planID != f.PlanID {
		return false
	}

	if f.Area != "" && q.Area != f.Area {
		return false
	}

	if f.Tag != "" && !slices.Contains(q.Tags, f.Tag) {
		return false
	}

	return true
}

func matchesStatus(status, filter string) bool {
	switch filter {
	case "":
		return status != StatusDelivered && status != StatusWithdrawn
	case "pending":
		return IsPendingStatus(status)
	case "answered":
		return status == StatusConfirmed || status == StatusDelivered
	case "all":
		return status != StatusWithdrawn
	default:
		return false
	}
}

func sortInboxRows(out []api.InboxRow, newestAnsweredFirst bool) {
	if newestAnsweredFirst {
		sort.Slice(out, func(i, j int) bool {
			ti, tj := out[i].AskedAt, out[j].AskedAt
			if out[i].AnsweredAt != nil {
				ti = *out[i].AnsweredAt
			}

			if out[j].AnsweredAt != nil {
				tj = *out[j].AnsweredAt
			}

			if !ti.Equal(tj) {
				return ti.After(tj)
			}

			return out[i].QuestionID < out[j].QuestionID
		})

		return
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Critical != out[j].Critical {
			return out[i].Critical
		}

		if !out[i].AskedAt.Equal(out[j].AskedAt) {
			return out[i].AskedAt.Before(out[j].AskedAt)
		}

		return out[i].QuestionID < out[j].QuestionID
	})
}
