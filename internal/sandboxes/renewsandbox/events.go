package renewsandbox

import "github.com/mkubasz/agentink/internal/sandboxes/domain"

// Emits lists what an accepted renew writes to the outbox; a safe retry writes nothing.
var Emits = []domain.EventType{domain.EventDesiredChanged, domain.EventOperationSuperseded}
