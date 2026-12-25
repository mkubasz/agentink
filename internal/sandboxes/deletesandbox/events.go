package deletesandbox

import "github.com/mkubasz/agentink/internal/sandboxes/domain"

// Emits lists what an accepted delete writes; the deleted event comes later,
// from the controller's confirmed removal.
var Emits = []domain.EventType{domain.EventDesiredChanged, domain.EventOperationSuperseded}
