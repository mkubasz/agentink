package review

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Events of the owner's review of a mission's changes (ADR 0034). Their subject
// is review/<review-id>.
const (
	EventReviewCommentPut     = "ReviewCommentPut"
	EventReviewCommentRemoved = "ReviewCommentRemoved"
	EventReviewFinished       = "ReviewFinished"
	EventReviewDelivered      = "ReviewDelivered"
	EventReviewDeliveryFailed = "ReviewDeliveryFailed"
)

// What a review says and where it stands.
const (
	ReviewOpen     = "open"
	ReviewFinished = "finished"

	ReviewAccept  = "accept"
	ReviewChanges = "changes"

	ReviewSideOld = "old"
	ReviewSideNew = "new"

	ReviewNotSent = "not_sent"
	ReviewSending = "sending"
	ReviewSent    = "sent"
	ReviewFailed  = "failed"

	ReviewByInput  = "input"
	ReviewByReopen = "reopen"
)

// Limits of one review; characters, not bytes.
const (
	MaxReviewComments     = 200
	MaxReviewCommentChars = 4000
	MaxReviewQuoteChars   = 400
	MaxReviewNoteChars    = 8000
	maxReviewPathBytes    = 4096
)

// Why a review refuses a write.
var (
	ErrBadReview       = errors.New("agents: bad review")
	ErrReviewStale     = errors.New("agents: the review changed since it was read")
	ErrReviewNotFound  = errors.New("agents: unknown review")
	ErrCommentNotFound = errors.New("agents: unknown review comment")
	ErrReviewDelivery  = errors.New("agents: the review has nothing to deliver")
	ErrNoPane          = errors.New("agents: the session has no pane the hub can type into")
	ErrPaneAsks        = errors.New("agents: the agent waits for an answer to a permission or a question; answer it, then send the review again (a refusal in its terminal reaches the hub only with the next prompt)")
	ErrReviewElsewhere = errors.New("agents: the mission is on another machine, where its agent cannot read the review")
)

// ReviewCommentPutData is the payload of ReviewCommentPut: a new comment, or new
// words for the one with the same id.
type ReviewCommentPutData struct { //nolint:revive // name kept stable through the INK-53 phase 3 package move; rename is a follow-up
	CommentID string `json:"comment_id"`
	MissionID string `json:"mission_id"`
	Path      string `json:"path"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	SHA256    string `json:"sha256"`
	Quote     string `json:"quote,omitempty"`
	Text      string `json:"text"`
}

// ReviewCommentRemovedData is the payload of ReviewCommentRemoved.
type ReviewCommentRemovedData struct { //nolint:revive // name kept stable through the INK-53 phase 3 package move; rename is a follow-up
	CommentID string `json:"comment_id"`
}

// ReviewFinishedData is the payload of ReviewFinished. It names the mission,
// because a review without comments begins with this event.
type ReviewFinishedData struct { //nolint:revive // name kept stable through the INK-53 phase 3 package move; rename is a follow-up
	MissionID string `json:"mission_id"`
	Verdict   string `json:"verdict"`
	Note      string `json:"note,omitempty"`
	Comments  int    `json:"comments"`
}

// ReviewDeliveredData is the payload of ReviewDelivered.
type ReviewDeliveredData struct { //nolint:revive // name kept stable through the INK-53 phase 3 package move; rename is a follow-up
	How string `json:"how"`
}

// ReviewDeliveryFailedData is the payload of ReviewDeliveryFailed.
type ReviewDeliveryFailedData struct { //nolint:revive // name kept stable through the INK-53 phase 3 package move; rename is a follow-up
	How    string `json:"how,omitempty"`
	Reason string `json:"reason"`
	// HeldBy is the mission that works in the folder of the ended one.
	HeldBy string `json:"held_by,omitempty"`
}

// ReviewPrompt is what an agent is told of a review that asks for changes: ids
// and the command only, never a path or the owner's words.
func ReviewPrompt(reviewID, missionID string) string { //nolint:revive // name kept stable through the INK-53 phase 3 package move; rename is a follow-up
	return fmt.Sprintf("AgentInk review %s of mission %s: changes requested. Read it with: %s", reviewID, missionID, ReviewCommand(reviewID))
}

// ReviewCommand prints the review for the agent.
func ReviewCommand(reviewID string) string { return "agentink-cli review show " + reviewID } //nolint:revive // name kept stable through the INK-53 phase 3 package move; rename is a follow-up

// Reviews is the replay-rebuilt projection of every review.
type Reviews struct {
	mu        sync.RWMutex
	byID      map[string]*api.MissionReview
	byMission map[string][]string // review ids, oldest first
	// revisions counts what the owner wrote about a mission: a write made
	// against an older count comes from a page that did not see the rest.
	revisions map[string]int
}

// NewReviews returns an empty projection.
func NewReviews() *Reviews {
	return &Reviews{byID: map[string]*api.MissionReview{}, byMission: map[string][]string{}, revisions: map[string]int{}}
}

// Apply folds one review event; other event types are ignored.
func (r *Reviews) Apply(e eventlog.Envelope) error {
	id := strings.TrimPrefix(e.Subject, "review/")

	switch e.Type {
	case EventReviewCommentPut:
		return applyReview(r, e, func(d ReviewCommentPutData) { r.putLocked(id, e, d) })
	case EventReviewCommentRemoved:
		return applyReview(r, e, func(d ReviewCommentRemovedData) { r.removeLocked(id, d) })
	case EventReviewFinished:
		return applyReview(r, e, func(d ReviewFinishedData) { r.finishLocked(id, e, d) })
	case EventReviewDelivered:
		return applyReview(r, e, func(d ReviewDeliveredData) {
			r.deliveredLocked(id, e, ReviewSent, ReviewDeliveryFailedData{How: d.How})
		})
	case EventReviewDeliveryFailed:
		return applyReview(r, e, func(d ReviewDeliveryFailedData) { r.deliveredLocked(id, e, ReviewFailed, d) })
	default:
		return nil
	}
}

func applyReview[T any](r *Reviews, e eventlog.Envelope, fold func(T)) error {
	var d T
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return fmt.Errorf("agents: bad %s data in %s: %w", e.Type, e.ID, err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	fold(d)

	return nil
}

// openLocked is the review with this id, begun by e when there is none; nil
// when it is finished.
func (r *Reviews) openLocked(id string, e eventlog.Envelope, mission string) *api.MissionReview {
	rev, ok := r.byID[id]
	if !ok {
		rev = &api.MissionReview{ID: id, MissionID: mission, Project: e.Project, Status: ReviewOpen, Comments: []api.ReviewComment{}, OpenedAt: e.At}
		r.byID[id] = rev
		r.byMission[mission] = append(r.byMission[mission], id)
	}

	if rev.Status != ReviewOpen {
		return nil
	}

	return rev
}

func (r *Reviews) putLocked(id string, e eventlog.Envelope, d ReviewCommentPutData) {
	rev := r.openLocked(id, e, d.MissionID)
	if rev == nil {
		return
	}

	c := api.ReviewComment{
		ID: d.CommentID, Path: d.Path, Side: d.Side, StartLine: d.StartLine, EndLine: d.EndLine,
		SHA256: d.SHA256, Quote: d.Quote, Text: d.Text, CreatedAt: e.At, UpdatedAt: e.At,
	}

	if i := commentIndex(rev, d.CommentID); i >= 0 {
		c.CreatedAt = rev.Comments[i].CreatedAt
		rev.Comments[i] = c
	} else {
		rev.Comments = append(rev.Comments, c)
	}

	r.revisions[rev.MissionID]++
}

func (r *Reviews) removeLocked(id string, d ReviewCommentRemovedData) {
	rev, ok := r.byID[id]
	if !ok || rev.Status != ReviewOpen {
		return
	}

	if i := commentIndex(rev, d.CommentID); i >= 0 {
		rev.Comments = slices.Delete(rev.Comments, i, i+1)
		r.revisions[rev.MissionID]++
	}
}

func (r *Reviews) finishLocked(id string, e eventlog.Envelope, d ReviewFinishedData) {
	rev := r.openLocked(id, e, d.MissionID)
	if rev == nil {
		return
	}

	at := e.At
	rev.Status, rev.Verdict, rev.Note, rev.FinishedAt = ReviewFinished, d.Verdict, d.Note, &at

	if d.Verdict == ReviewChanges {
		rev.Delivery = ReviewNotSent
	}

	r.revisions[rev.MissionID]++
}

func (r *Reviews) deliveredLocked(id string, e eventlog.Envelope, state string, d ReviewDeliveryFailedData) {
	rev, ok := r.byID[id]
	if !ok || rev.Delivery == "" || rev.Delivery == ReviewSent {
		return
	}

	rev.Delivery, rev.DeliveredBy, rev.DeliveryReason, rev.DeliveryHeldBy = state, d.How, d.Reason, d.HeldBy

	if state == ReviewSent {
		at := e.At
		rev.DeliveredAt = &at
	}
}

func commentIndex(rev *api.MissionReview, id string) int {
	return slices.IndexFunc(rev.Comments, func(c api.ReviewComment) bool { return c.ID == id })
}

// Get returns one review by id.
func (r *Reviews) Get(id string) (api.MissionReview, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rev, ok := r.byID[id]
	if !ok {
		return api.MissionReview{}, false
	}

	return cloneReview(rev), true
}

// Of returns a mission's reviews: the open one, or none, and the finished ones,
// newest first.
func (r *Reviews) Of(missionID string) api.MissionReviewsResponse {
	r.mu.RLock()
	defer r.mu.RUnlock()

	resp := api.MissionReviewsResponse{MissionID: missionID, Revision: r.revisions[missionID], Finished: []api.MissionReview{}}

	for _, id := range slices.Backward(r.byMission[missionID]) {
		rev := cloneReview(r.byID[id])
		if rev.Status == ReviewOpen {
			resp.Open = &rev
		} else {
			resp.Finished = append(resp.Finished, rev)
		}
	}

	return resp
}

func cloneReview(rev *api.MissionReview) api.MissionReview {
	out := *rev
	out.Comments = append([]api.ReviewComment{}, rev.Comments...)

	return out
}

var sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

// DecideReviewComment says why a comment cannot be put into the mission's open
// review as it stands.
func DecideReviewComment(cur api.MissionReviewsResponse, revision int, c ReviewCommentPutData) error {
	if err := cmp.Or(checkReviewLines(c), checkReviewText(c)); err != nil {
		return err
	}

	if revision != cur.Revision {
		return ErrReviewStale
	}

	if cur.Open != nil && len(cur.Open.Comments) >= MaxReviewComments && commentIndex(cur.Open, c.CommentID) < 0 {
		return fmt.Errorf("%w: at most %d comments", ErrBadReview, MaxReviewComments)
	}

	return nil
}

func checkReviewLines(c ReviewCommentPutData) error {
	switch {
	case c.Path == "" || c.Path == "." || len(c.Path) > maxReviewPathBytes || path.Clean(c.Path) != c.Path || !filepath.IsLocal(c.Path):
		return fmt.Errorf("%w: path must lie in the mission's repository", ErrBadReview)
	case c.Side != ReviewSideOld && c.Side != ReviewSideNew:
		return fmt.Errorf("%w: side must be old or new", ErrBadReview)
	case c.StartLine < 1 || c.EndLine < c.StartLine:
		return fmt.Errorf("%w: lines %d-%d", ErrBadReview, c.StartLine, c.EndLine)
	case !sha256Re.MatchString(c.SHA256):
		return fmt.Errorf("%w: sha256 must be 64 lowercase hex digits", ErrBadReview)
	default:
		return nil
	}
}

func checkReviewText(c ReviewCommentPutData) error {
	switch {
	case utf8.RuneCountInString(c.Quote) > MaxReviewQuoteChars:
		return fmt.Errorf("%w: a quote has at most %d characters", ErrBadReview, MaxReviewQuoteChars)
	case strings.TrimSpace(c.Text) == "":
		return fmt.Errorf("%w: a comment needs text", ErrBadReview)
	case utf8.RuneCountInString(c.Text) > MaxReviewCommentChars:
		return fmt.Errorf("%w: a comment has at most %d characters", ErrBadReview, MaxReviewCommentChars)
	default:
		return nil
	}
}

// DecideReviewRemoval says why a comment cannot be taken out of the open review.
func DecideReviewRemoval(cur api.MissionReviewsResponse, revision int, commentID string) error {
	if revision != cur.Revision {
		return ErrReviewStale
	}

	if cur.Open == nil || commentIndex(cur.Open, commentID) < 0 {
		return ErrCommentNotFound
	}

	return nil
}

// DecideReviewFinish is the ReviewFinished payload, or why the review cannot be
// finished so.
func DecideReviewFinish(cur api.MissionReviewsResponse, req api.FinishReviewRequest) (ReviewFinishedData, error) {
	d := ReviewFinishedData{MissionID: cur.MissionID, Verdict: req.Verdict, Note: strings.TrimSpace(req.Note)}
	if cur.Open != nil {
		d.Comments = len(cur.Open.Comments)
	}

	switch {
	case req.Verdict != ReviewAccept && req.Verdict != ReviewChanges:
		return d, fmt.Errorf("%w: verdict must be accept or changes", ErrBadReview)
	case utf8.RuneCountInString(d.Note) > MaxReviewNoteChars:
		return d, fmt.Errorf("%w: a note has at most %d characters", ErrBadReview, MaxReviewNoteChars)
	case req.Close && req.Verdict != ReviewAccept:
		return d, fmt.Errorf("%w: only an accepted mission is closed", ErrBadReview)
	case req.Revision != cur.Revision:
		return d, ErrReviewStale
	case req.Verdict == ReviewChanges && d.Comments == 0 && d.Note == "":
		return d, fmt.Errorf("%w: say what to change, in a comment or in the note", ErrBadReview)
	default:
		return d, nil
	}
}

// DecideReviewDelivery says why a review cannot be sent to the agent: it is
// open, accepted, or the agent has it already.
func DecideReviewDelivery(rev api.MissionReview, found bool) error {
	switch {
	case !found:
		return ErrReviewNotFound
	case rev.Delivery == "":
		return fmt.Errorf("%w: it asks for no changes", ErrReviewDelivery)
	case rev.Delivery == ReviewSent:
		return fmt.Errorf("%w: the agent has it", ErrReviewDelivery)
	default:
		return nil
	}
}

// DecideReviewRoute is how the agent of this mission hears of a review: a line
// typed into its pane while it runs, a reopened session after its end.
func DecideReviewRoute(m api.MissionView, found bool) (string, error) {
	switch {
	case !found:
		return "", runtime.ErrMissionNotFound
	case m.Host != "":
		return "", ErrReviewElsewhere
	case mission.IsTerminalMissionStatus(m.Status):
		return ReviewByReopen, nil
	case m.Status != mission.MissionStatusRunning:
		return ReviewByInput, runtime.ErrMissionNotActive
	case len(m.Handle) == 0:
		return ReviewByInput, ErrNoPane
	case mission.ActivityStateOf(m).State == activity.ActivityAwaitingPermission:
		return ReviewByInput, ErrPaneAsks // the line and its Enter would answer
	default:
		return ReviewByInput, nil
	}
}
