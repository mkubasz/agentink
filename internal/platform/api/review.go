package api

import (
	"time"
)

// MissionChangedFile is one path that differs from the mission's base in
// GET /v1/missions/{id}/changes (INK-13). ByAgent marks the mission's own; in
// one with no recorded start those are the paths its Write/Edit records named.
type MissionChangedFile struct {
	Path      string     `json:"path"`
	Status    string     `json:"status"`
	Untracked bool       `json:"untracked,omitempty"`
	Additions int        `json:"additions"`
	Deletions int        `json:"deletions"`
	Binary    bool       `json:"binary,omitempty"`
	ByAgent   bool       `json:"by_agent,omitempty"`
	Writes    int        `json:"writes,omitempty"`
	LastSeq   int64      `json:"last_seq,omitempty"`
	LastAt    *time.Time `json:"last_at,omitempty"`
	// Base is the commit that holds the old side: the mission's start, or the
	// parent of the first commit of the file when that was made on a branch without
	// the start. It is empty for a new file and, with no_start, for HEAD. At is the
	// commit that holds the new side, empty when that is the file on disk.
	Base string `json:"base,omitempty"`
	At   string `json:"at,omitempty"`
	// Group is mission, other or before (ADR 0034). Why explains other (unknown,
	// mission:<id> or commit_outside) and Evidence mission (hook, commit, mtime
	// or directory: it lies in the mission's own).
	Group    string   `json:"group,omitempty"`
	Why      string   `json:"why,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
	// Shared marks a file of the mission that somebody else also changed, and
	// ChangedAfterEnd one that is no longer as the mission left it.
	Shared          bool `json:"shared,omitempty"`
	ChangedAfterEnd bool `json:"changed_after_end,omitempty"`
	// Branch holds the mission's commit of the file when HEAD does not.
	Branch string `json:"branch,omitempty"`
	// SHA256 names the content of the new side, so that a reader sees when it is
	// another one. It is empty for a deleted file.
	SHA256 string `json:"sha256,omitempty"`
	// Critical marks a file of a module the owner marked as important in the
	// project's map; Module is that module's name.
	Critical bool   `json:"critical,omitempty"`
	Module   string `json:"module,omitempty"`
	// UsedBy names the projects whose modules depend on this file.
	UsedBy []string `json:"used_by,omitempty"`
}

// MissionChangesResponse is GET /v1/missions/{id}/changes: what changed in the
// mission's folder since StartCommit, committed or not. The files of critical
// modules come first, then those other projects use, the mission's own, the
// rest, and what was there before it. Base and BaseCommit are HEAD now.
// StartCommit is empty when the branch had no commit then. Notes name what the
// list lacks: no_start, base_gone, dir_gone, incomplete.
type MissionChangesResponse struct {
	MissionID   string               `json:"mission_id"`
	Project     string               `json:"project,omitempty"`
	Root        string               `json:"root"`
	Base        string               `json:"base"`
	BaseCommit  string               `json:"base_commit,omitempty"`
	StartCommit string               `json:"start_commit,omitempty"`
	Notes       []string             `json:"notes,omitempty"`
	Files       []MissionChangedFile `json:"files"`
	AgentFiles  int                  `json:"agent_files"`
	Additions   int                  `json:"additions"`
	Deletions   int                  `json:"deletions"`
	Truncated   bool                 `json:"truncated,omitempty"`
}

// ReviewComment is the owner's comment on lines of a file a mission changed.
type ReviewComment struct {
	ID        string `json:"comment_id"`
	Path      string `json:"path"`
	Side      string `json:"side"` // old or new
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	// SHA256 is the file's content when the comment was written, and Quote its
	// first commented lines: they say whether the lines are still the same.
	SHA256    string    `json:"sha256"`
	Quote     string    `json:"quote,omitempty"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MissionReview is one round of the owner's review of a mission's changes
// (ADR 0034). Delivery says whether the agent heard of a review that asks for
// changes: not_sent, sending, sent or failed; it is empty for any other.
type MissionReview struct {
	ID             string          `json:"review_id"`
	MissionID      string          `json:"mission_id"`
	Project        string          `json:"project"`
	Status         string          `json:"status"` // open or finished
	Verdict        string          `json:"verdict,omitempty"`
	Note           string          `json:"note,omitempty"`
	Comments       []ReviewComment `json:"comments"`
	OpenedAt       time.Time       `json:"opened_at"`
	FinishedAt     *time.Time      `json:"finished_at,omitempty"`
	Delivery       string          `json:"delivery,omitempty"`
	DeliveredBy    string          `json:"delivered_by,omitempty"` // input or reopen
	DeliveredAt    *time.Time      `json:"delivered_at,omitempty"`
	DeliveryReason string          `json:"delivery_reason,omitempty"`
	// DeliveryHeldBy is the mission that works in the folder of an ended one, whose
	// agent was therefore not started for the review.
	DeliveryHeldBy string `json:"delivery_held_by,omitempty"`
}

// DeliverReviewRequest is POST /v1/reviews/{rid}/deliver; the body is optional.
type DeliverReviewRequest struct {
	// ShareFolder starts the agent of an ended mission also where another one works.
	ShareFolder bool `json:"share_folder,omitempty"`
}

// MissionReviewsResponse is GET /v1/missions/{id}/reviews. A write names the
// Revision it was made against; Finished is newest first.
type MissionReviewsResponse struct {
	MissionID string          `json:"mission_id"`
	Revision  int             `json:"revision"`
	Open      *MissionReview  `json:"open"`
	Finished  []MissionReview `json:"finished"`
}

// ReviewCommentPlace is where a comment stands in the file as it is now.
// Outdated says that its lines are not there any more, or not only once.
type ReviewCommentPlace struct {
	StartLine int  `json:"start_line"`
	EndLine   int  `json:"end_line"`
	Outdated  bool `json:"outdated,omitempty"`
}

// PutReviewCommentRequest is PUT /v1/missions/{id}/review/comments/{cid}: a new
// comment, or new words for one that is there.
type PutReviewCommentRequest struct {
	Revision  int    `json:"revision"`
	Path      string `json:"path"`
	Side      string `json:"side"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	SHA256    string `json:"sha256"`
	Quote     string `json:"quote"`
	Text      string `json:"text"`
}

// FinishReviewRequest is POST /v1/missions/{id}/review/finish. Close, only with
// accept, also stops the mission.
type FinishReviewRequest struct {
	Revision int    `json:"revision"`
	Verdict  string `json:"verdict"` // accept or changes
	Note     string `json:"note,omitempty"`
	Close    bool   `json:"close,omitempty"`
}

// FinishReviewResponse holds the finished review. CloseError is why the mission
// was not stopped though the review was accepted.
type FinishReviewResponse struct {
	Review     MissionReview `json:"review"`
	Closed     bool          `json:"closed,omitempty"`
	CloseError string        `json:"close_error,omitempty"`
}
