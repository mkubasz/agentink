package createsandbox

import "github.com/mkubasz/agentink/internal/sandboxes/domain"

// Emits lists what an accepted create writes to the outbox.
var Emits = []domain.EventType{domain.EventRequested}
