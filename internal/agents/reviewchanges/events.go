package reviewchanges

// The slice emits domain.EventReviewCommentPut, EventReviewCommentRemoved and
// EventReviewFinished for what the owner writes, and EventReviewDelivered or
// EventReviewDeliveryFailed for each attempt to tell the agent. It reacts to
// EventReviewFinished, live only: a replay sends nothing.
