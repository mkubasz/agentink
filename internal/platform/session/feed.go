package session

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// EventQuestionAsked is the channel event of a question asked; the other, answer_recorded, is in decide.go.
const EventQuestionAsked = "question_asked"

// Domain event types of the inbox the feed knows. They are strings here because the platform may
// not import a context's domain (ADR 0001); the test in internal/app proves that every inbox type
// is mapped below or listed as denied.
const (
	domainQuestionAsked   = "QuestionAsked"
	domainAnswerConfirmed = "AnswerConfirmed"
)

// feedRow maps one domain event type to one channel event for the listed token kinds.
type feedRow struct {
	name  string
	kinds []string
}

// feedRows is the allow-list (ADR 0069): deny by default. A domain type that has no row is never
// sent to any device, whatever its kind. Adding a row is an owner decision (the spec's table).
var feedRows = map[string]feedRow{
	domainQuestionAsked:   {name: EventQuestionAsked, kinds: []string{KindClient}},
	domainAnswerConfirmed: {name: EventAnswerRecorded, kinds: []string{KindClient}},
}

// Projection is a domain event as the channel carries it: the name, what it is about (ids and
// revision only, never words or a body), the token kinds that may see it, and the key that makes
// a second delivery harmless.
type Projection struct {
	Name       string
	QuestionID string
	Rev        int
	Audience   []string
	Key        string
}

// FeedTypes lists the domain event types that have a row, sorted: the types that ring the
// doorbell.
func FeedTypes() []string {
	out := make([]string, 0, len(feedRows))
	for t := range feedRows {
		out = append(out, t)
	}

	slices.Sort(out)

	return out
}

// Project maps a domain event to its channel event for a token kind. It reads the envelope's
// subject and revision only, never its data, so no word of an answer can reach a projection.
func Project(kind string, e eventlog.Envelope) (Projection, bool) {
	p, ok := projectAll(e)
	if !ok || !slices.Contains(p.Audience, kind) {
		return Projection{}, false
	}

	return p, true
}

// projectAll maps an event for every kind that allows it; the audience lists those kinds.
func projectAll(e eventlog.Envelope) (Projection, bool) {
	row, ok := feedRows[e.Type]
	if !ok {
		return Projection{}, false
	}

	id, ok := strings.CutPrefix(e.Subject, "question/")
	if !ok || !questionIDRe.MatchString(id) || e.Rev < 1 {
		return Projection{}, false
	}

	return Projection{
		Name: row.name, QuestionID: id, Rev: e.Rev, Audience: slices.Clone(row.kinds),
		Key: row.name + "/" + id + "/" + strconv.Itoa(e.Rev),
	}, true
}

func (p Projection) String() string { return fmt.Sprintf("%s(%s r%d)", p.Name, p.QuestionID, p.Rev) }
