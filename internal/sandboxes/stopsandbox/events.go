package stopsandbox

import "github.com/mkubasz/agentink/internal/sandboxes/domain"

// Emits lists what an accepted stop writes to the outbox; a safe retry writes nothing.
var Emits = []domain.EventType{domain.EventDesiredChanged, domain.EventOperationSuperseded}
