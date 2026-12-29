package domain

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// ErrTextChanged means that the text is not the one the run knows.
var ErrTextChanged = fmt.Errorf("%w: the text has changed since this run", ErrConflict)

var versionPattern = regexp.MustCompile(`^v(\d{1,9})$`)

// OpenProposal is a proposal of the run that waits for the owner.
func OpenProposal(run api.ImproveRun, n int) (api.ImproveProposal, error) {
	if run.State != api.ImproveWaiting {
		return api.ImproveProposal{}, fmt.Errorf("%w: the run is %s, nothing in it waits for you", ErrConflict, run.State)
	}

	i := slices.IndexFunc(run.Proposals, func(p api.ImproveProposal) bool { return p.N == n })
	if i < 0 {
		return api.ImproveProposal{}, fmt.Errorf("%w: change %d of the run", ErrNotFound, n)
	}

	if p := run.Proposals[i]; p.State != api.ProposalOpen {
		return api.ImproveProposal{}, fmt.Errorf("%w: change %d: %s already", ErrConflict, n, p.State)
	}

	return run.Proposals[i], nil
}

// Accept records that change n is written and the text is now this one. An open
// change that does not go into it any more cannot be accepted.
func Accept(run *api.ImproveRun, n int, now Target) {
	settle(run, n, api.ProposalAccepted, "")

	run.Hash = now.Hash

	for i, p := range run.Proposals {
		if _, err := ApplyChange(run.Kind, now.Text, p.OldText, p.NewText); err != nil && p.State == api.ProposalOpen {
			run.Proposals[i].State, run.Proposals[i].Reason = api.ProposalCannotApply, err.Error()
		}
	}

	closeDecided(run)
}

// Reject records that the owner does not want change n.
func Reject(run *api.ImproveRun, n int, reason string) {
	settle(run, n, api.ProposalRejected, reason)
	closeDecided(run)
}

func settle(run *api.ImproveRun, n int, state, reason string) {
	for i := range run.Proposals {
		if run.Proposals[i].N == n {
			run.Proposals[i].State, run.Proposals[i].Reason = state, reason
		}
	}
}

func closeDecided(run *api.ImproveRun) {
	if !slices.ContainsFunc(run.Proposals, func(p api.ImproveProposal) bool { return p.State == api.ProposalOpen }) {
		run.State = api.ImproveClosed
	}
}

// ChangePrompt writes one accepted change into an Order's prompt, only when it is
// still the one with this hash. The first change of a run makes a new version;
// the later ones go into that version, which has no score.
func (s *Store) ChangePrompt(id, hash, version string, p api.ImproveProposal) (api.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.indexOfLocked(id)
	if idx < 0 {
		return api.Order{}, fmt.Errorf("%w: %q", ErrNotFound, id)
	}

	prev := s.orders[idx]
	if PromptTarget(prev).Hash != hash {
		return api.Order{}, ErrTextChanged
	}

	prompt, err := ApplyChange(api.ImprovePrompt, prev.Prompt, p.OldText, p.NewText)
	if err != nil {
		return api.Order{}, fmt.Errorf("%w: %w", ErrConflict, err)
	}

	next := CloneOrder(prev)
	next.Prompt = prompt
	next.UpdatedAt = s.now().UTC().Format(time.RFC3339)
	noteChange(&next, version, prev.Prompt, fmt.Sprintf("change %d: %s", p.N, p.Why))

	if err := ValidateOrder(&next, false); err != nil {
		return api.Order{}, err
	}

	s.orders[idx] = next

	if err := s.persistLocked(); err != nil {
		s.orders[idx] = prev

		return api.Order{}, err
	}

	return CloneOrder(next), nil
}

// noteChange puts the note at the version this run made, or makes that version and
// leaves the text it replaces in the history.
func noteChange(o *api.Order, version, was, note string) {
	if version != "" && o.Version == version && len(o.History) > 0 && o.History[0].Ver == version {
		o.History[0].Note = cutRunes(o.History[0].Note+"; "+note, MaxHistoryNoteRunes-1)

		return
	}

	before := slices.IndexFunc(o.History, func(h api.OrderHistoryEntry) bool { return h.Ver == o.Version })
	if before < 0 {
		before = 0
		o.History = slices.Insert(o.History, 0, api.OrderHistoryEntry{Ver: o.Version, Score: o.Score, At: o.CreatedAt})
	}

	o.History[before].Prompt = was

	o.Version, o.Score, o.PassRate = nextVersion(*o), 0, ""
	o.History = slices.Insert(o.History, 0, api.OrderHistoryEntry{
		Ver: o.Version, Note: cutRunes("Improvement, "+note, MaxHistoryNoteRunes-1), At: o.UpdatedAt,
	})
	o.History = o.History[:min(len(o.History), MaxHistory)]
}

// nextVersion is one more than the highest version the Order has had.
func nextVersion(o api.Order) string {
	high := versionNumber(o.Version)
	for _, h := range o.History {
		high = max(high, versionNumber(h.Ver))
	}

	return "v" + strconv.Itoa(high+1)
}

func versionNumber(ver string) int {
	m := versionPattern.FindStringSubmatch(ver)
	if m == nil {
		return 1
	}

	n, _ := strconv.Atoi(m[1])

	return cmp.Or(n, 1)
}
