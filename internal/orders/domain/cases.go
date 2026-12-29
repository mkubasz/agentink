package domain

import (
	"cmp"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/textclip"
)

// EventProposalDecided says what the owner did with one proposed change.
const EventProposalDecided = "ProposalDecided"

// The events of other contexts that cases and rounds are read from.
const (
	eventQuestionAsked     = "QuestionAsked"
	eventQuestionWithdrawn = "QuestionWithdrawn"
	eventAnswerConfirmed   = "AnswerConfirmed"
	eventCheckWaiverAsked  = "CheckWaiverAsked"
	eventSpecChanged       = "SpecChanged"
)

// What the owner decided about a proposal.
const (
	DecisionAccepted = "accepted"
	DecisionRejected = "rejected"
)

// ProposalDecided is the payload of the event of the same name.
type ProposalDecided struct {
	RunID    string `json:"run_id"`
	Proposal int    `json:"proposal"`
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
	SpecID   string `json:"spec_id,omitempty"`
	OrderID  string `json:"order_id,omitempty"`
	OldText  string `json:"old_text"`
	NewText  string `json:"new_text"`
	Why      string `json:"why"`
}

// DecidedTexts are the texts of a change as the log keeps them, for the runs after
// it. Of a long one it is the part around the first difference, and says so.
func DecidedTexts(p api.ImproveProposal) (was, now, why string) {
	at := 0
	for at < min(len(p.OldText), len(p.NewText)) && p.OldText[at] == p.NewText[at] {
		at++
	}

	from := max(0, at-decidedLead)

	return cutDecided(p.OldText, from), cutDecided(p.NewText, from), cutRunes(p.Why, maxWhyRunes)
}

func cutDecided(s string, from int) string {
	if len(s) <= MaxDecidedBytes {
		return s
	}

	note := fmt.Sprintf("\n[cut: a part of a text of %d KB]", kilobytes(s))
	for from > 0 && !utf8.RuneStart(s[from]) {
		from--
	}

	return textclip.Head(s[from:], MaxDecidedBytes-len(note)) + note
}

// The kinds of a case.
const (
	CaseRecommended      = "recommended"
	CaseOther            = "other"
	CaseNoRecommendation = "no recommendation"
	CaseNoChoice         = "no choice"
	CaseStamp            = "stamp"
	CaseRejected         = "rejected proposal"
)

// How much of the owner's decisions one run sends.
const (
	MaxCases     = 60
	MaxCaseBytes = 96 << 10
	// MaxDecidedBytes is what the log keeps of each text of a decided change.
	MaxDecidedBytes = 2 << 10
	// decidedLead is how much of it stands before the first difference.
	decidedLead = 300
)

// ActorUnknown stands for the actor of a round asked at a step nobody recorded.
const ActorUnknown = "unknown"

// heldBackEvery is the share of specs whose cases only check the judge.
const heldBackEvery = 5

// CaseOption is one answer the owner could give.
type CaseOption struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Recommended bool   `json:"recommended,omitempty"`
}

// Case is one decision of the owner that a text is held against.
type Case struct {
	// Ref names the case inside one run, "C1"; models copy it, so it is short.
	Ref     string
	ID      string
	Kind    string
	SpecID  string
	OrderID string
	At      time.Time

	Title   string
	Body    string
	Options []CaseOption
	Chosen  string
	// Words is what the owner wrote: a note, or why a proposal was rejected.
	Words string

	// A rejected proposal has these in place of a question.
	OldText, NewText, Why string
}

// Line is the case as a model reads it: one line of JSON.
func (c Case) Line() string {
	raw, _ := json.Marshal(struct { //nolint:errchkjson // strings and bools always marshal
		Ref     string       `json:"case"`
		Kind    string       `json:"kind"`
		Spec    string       `json:"spec,omitempty"`
		Title   string       `json:"title,omitempty"`
		Body    string       `json:"question,omitempty"`
		Options []CaseOption `json:"options,omitempty"`
		Chosen  string       `json:"chosen,omitempty"`
		Words   string       `json:"owner_words,omitempty"`
		OldText string       `json:"old_text,omitempty"`
		NewText string       `json:"rejected_text,omitempty"`
		Why     string       `json:"proposed_because,omitempty"`
	}{
		Ref: c.Ref, Kind: c.Kind, Spec: c.SpecID, Title: c.Title, Body: c.Body, Options: c.Options,
		Chosen: c.Chosen, Words: c.Words, OldText: c.OldText, NewText: c.NewText, Why: c.Why,
	})

	return string(raw)
}

// Selection is what one run sends, and how much it does not.
type Selection struct {
	Cases []Case
	// LeftOut did not fit; HeldBack belongs to specs that only check the judge.
	LeftOut, HeldBack int
}

// question is one the owner was asked, with the answer when there is one.
type question struct {
	Case

	actor, round string
	withdrawn    bool
	answered     bool
}

// CaseBook folds one project's events into the owner's decisions and the rounds
// in which they were asked. It is read anew for every run.
type CaseBook struct {
	questions map[string]*question
	order     []string
	rejected  []Case
	waivers   map[string]bool
	steps     map[string]string
	unnamed   map[string]int // per spec and actor: which round without a name is open
}

// NewCaseBook returns an empty book.
func NewCaseBook() *CaseBook {
	return &CaseBook{
		questions: map[string]*question{}, waivers: map[string]bool{}, steps: map[string]string{}, unnamed: map[string]int{},
	}
}

// Apply folds one event; the kinds it does not know change nothing.
func (b *CaseBook) Apply(e eventlog.Envelope) error {
	var err error

	switch e.Type {
	case eventQuestionAsked:
		err = b.asked(e)
	case eventAnswerConfirmed:
		err = b.answered(e)
	case eventQuestionWithdrawn:
		if q := b.questions[questionID(e)]; q != nil {
			q.withdrawn = true
		}
	case eventCheckWaiverAsked:
		var data struct {
			QuestionID string `json:"question_id"`
		}

		if err = json.Unmarshal(e.Data, &data); err == nil {
			b.waivers[data.QuestionID] = true
		}
	case eventSpecChanged:
		var data struct {
			SpecID string `json:"spec_id"`
			Step   string `json:"step"`
		}

		if err = json.Unmarshal(e.Data, &data); err == nil {
			b.steps[data.SpecID] = data.Step
		}
	case EventProposalDecided:
		err = b.decided(e)
	}

	if err != nil {
		return fmt.Errorf("orders: %s %s: %w", e.Type, e.ID, err)
	}

	return nil
}

// unnamedRound begins the round of questions asked with no round id: those of one
// actor together, until one of them is answered.
const unnamedRound = "\x00"

// asker is the actor of a question at its spec.
func (q *question) asker() string { return q.SpecID + " " + q.actor }

// openRound is the round without a name that a question asked now would be in.
func (b *CaseBook) openRound(q *question) string {
	return unnamedRound + strconv.Itoa(b.unnamed[q.asker()]) + " " + q.actor
}

func questionID(e eventlog.Envelope) string { return strings.TrimPrefix(e.Subject, "question/") }

func (b *CaseBook) asked(e eventlog.Envelope) error {
	var data struct {
		Question struct {
			Title   string       `json:"title"`
			Body    string       `json:"body"`
			SpecID  string       `json:"spec_id"`
			RoundID string       `json:"round_id"`
			Options []CaseOption `json:"options"`
			Spec    struct {
				Path string `json:"path"`
			} `json:"spec"`
		} `json:"question"`
	}

	if err := json.Unmarshal(e.Data, &data); err != nil {
		return err
	}

	id, asked := questionID(e), data.Question

	q := b.questions[id]
	if q == nil {
		spec := cmp.Or(asked.SpecID, specOfPath(asked.Spec.Path))
		q = &question{
			Case: Case{ID: id, SpecID: spec}, actor: cmp.Or(b.steps[spec], ActorUnknown), round: asked.RoundID,
		}

		if q.round == "" {
			q.round = b.openRound(q)
		}

		b.questions[id] = q
		b.order = append(b.order, id)
	}

	// A question asked again under its id is a new wording, not a new round.
	q.Title, q.Body, q.Options = asked.Title, asked.Body, asked.Options

	return nil
}

func (b *CaseBook) answered(e eventlog.Envelope) error {
	q := b.questions[questionID(e)]
	if q == nil {
		return nil // nothing to hold a text against
	}

	var data struct {
		Words  string `json:"words"`
		Fields map[string]struct {
			Value any `json:"value"`
		} `json:"fields"`
	}

	if err := json.Unmarshal(e.Data, &data); err != nil {
		return err
	}

	if q.round == b.openRound(q) && !b.waivers[questionID(e)] {
		b.unnamed[q.asker()]++
	}

	q.answered, q.At, q.Words = true, e.At, data.Words
	q.Chosen, _ = data.Fields["choice"].Value.(string)
	q.Chosen = strings.ToUpper(strings.TrimSpace(q.Chosen))
	q.Kind = answerKind(q.Case)

	if approved, ok := data.Fields["stamp"].Value.(bool); ok && q.Kind == CaseNoChoice {
		q.Kind, q.Chosen = CaseStamp, "refused"
		if approved {
			q.Chosen = "approved"
		}
	}

	return nil
}

func answerKind(c Case) string {
	chosen := slices.IndexFunc(c.Options, func(o CaseOption) bool { return o.Key == c.Chosen })

	switch {
	case chosen < 0:
		return CaseNoChoice
	case c.Options[chosen].Recommended:
		return CaseRecommended
	case slices.ContainsFunc(c.Options, func(o CaseOption) bool { return o.Recommended }):
		return CaseOther
	default:
		return CaseNoRecommendation
	}
}

func (b *CaseBook) decided(e eventlog.Envelope) error {
	var data ProposalDecided
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return err
	}

	if data.Decision == DecisionRejected {
		b.rejected = append(b.rejected, Case{
			ID: e.ID, Kind: CaseRejected, SpecID: data.SpecID, OrderID: data.OrderID, At: e.At,
			Words: data.Reason, OldText: data.OldText, NewText: data.NewText, Why: data.Why,
		})
	}

	return nil
}

var specFileID = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]{1,15}-[0-9]+)(?:-|\.|$)`)

func specOfPath(p string) string {
	if m := specFileID.FindStringSubmatch(path.Base(p)); m != nil {
		return m[1]
	}

	return ""
}

// HeldBack reports whether a spec's answers are kept from the judge. The hash of
// the id decides, so it is the same in every run.
func HeldBack(specID string) bool {
	if specID == "" {
		return false
	}

	h := fnv.New32a()
	_, _ = h.Write([]byte(specID))

	return h.Sum32()%heldBackEvery == 0
}

// answers are the owner's confirmed answers, without those to the hub's own
// questions about a row.
func (b *CaseBook) answers() []Case {
	var out []Case

	for _, id := range b.order {
		if q := b.questions[id]; q.answered && !b.waivers[id] {
			out = append(out, q.Case)
		}
	}

	return out
}

// Select picks the cases for a run on targetSpec ("" for a prompt): the owner's
// choices against the recommendation and the rejected proposals first, then the
// newest. The answers of the spec itself stand in its text and are not sent.
func (b *CaseBook) Select(targetSpec string) Selection {
	var (
		out  Selection
		pool []Case
	)

	for _, c := range slices.Concat(b.answers(), b.rejected) {
		own := targetSpec != "" && c.SpecID == targetSpec

		switch {
		case own && c.Kind == CaseRejected:
			pool = append(pool, c)
		case own:
		case HeldBack(c.SpecID):
			out.HeldBack++
		default:
			pool = append(pool, c)
		}
	}

	slices.SortStableFunc(pool, func(x, y Case) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), y.At.Compare(x.At))
	})

	out.fill(pool, "C")

	return out
}

// fill takes the cases that fit into one call, in their order, and names them.
func (out *Selection) fill(pool []Case, prefix string) {
	size := 0

	for _, c := range pool {
		c.Ref = prefix + strconv.Itoa(len(out.Cases)+1)

		n := len(c.Line()) + 1
		if len(out.Cases) == MaxCases || size+n > MaxCaseBytes {
			out.LeftOut++

			continue
		}

		size += n

		out.Cases = append(out.Cases, c)
	}
}

func rank(c Case) int {
	if c.Kind == CaseOther || c.Kind == CaseRejected {
		return 0
	}

	return 1
}

// HeldBack are the answers that check the judge: of held-back specs, with a
// recommended option to compare it with, the newest first.
func (b *CaseBook) HeldBack() Selection {
	var pool []Case

	for _, c := range slices.Backward(b.answers()) {
		if HeldBack(c.SpecID) && (c.Kind == CaseRecommended || c.Kind == CaseOther) {
			pool = append(pool, c)
		}
	}

	var out Selection

	out.fill(pool, "H")

	return out
}

// Rounds counts the rounds of questions per actor. The first round of an actor
// on a spec is not extra; a withdrawn question and the hub's own are no round.
func (b *CaseBook) Rounds() api.QuestionRounds {
	type seat struct{ spec, actor string }

	var (
		seen  = map[[2]string]bool{}
		first = map[seat]bool{}
		specs = map[string]bool{}
		extra = map[string]int{}
	)

	for _, id := range b.order {
		q := b.questions[id]
		if q.SpecID == "" || q.withdrawn || b.waivers[id] || seen[[2]string{q.SpecID, q.round}] {
			continue
		}

		seen[[2]string{q.SpecID, q.round}] = true
		specs[q.SpecID] = true

		at := seat{q.SpecID, q.actor}
		if first[at] {
			extra[q.actor]++
		} else {
			extra[q.actor] += 0
		}

		first[at] = true
	}

	out := api.QuestionRounds{Specs: len(specs)}
	for actor, n := range extra {
		out.Extra = append(out.Extra, api.ActorRounds{Actor: actor, Extra: n})
	}

	slices.SortFunc(out.Extra, func(x, y api.ActorRounds) int {
		return cmp.Or(cmp.Compare(y.Extra, x.Extra), cmp.Compare(x.Actor, y.Actor))
	})

	return out
}
