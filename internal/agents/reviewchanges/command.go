// Package reviewchanges is the slice of the owner's review of a mission's
// changes (ADR 0034): comments on lines, a verdict, and one line to the agent
// when the review asks for changes.
package reviewchanges

import "github.com/mkubasz/agentink/internal/platform/api"

// PutComment writes a comment, or new words for the one with the same id.
type PutComment struct {
	MissionID string
	CommentID string
	api.PutReviewCommentRequest
}

// RemoveComment takes a comment out of the open review.
type RemoveComment struct {
	MissionID string
	CommentID string
	Revision  int
}

// Finish closes the open review, or one without comments, with a verdict.
type Finish struct {
	MissionID string
	api.FinishReviewRequest
}
