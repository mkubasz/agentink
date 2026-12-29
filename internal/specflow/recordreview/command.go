package recordreview

import "github.com/mkubasz/agentink/internal/platform/api"

// Command is one review round: the request body of
// POST /v1/projects/{slug}/specs/{id}/review-rounds.
type Command = api.ReviewRoundRequest
