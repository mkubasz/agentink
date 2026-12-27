package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	inboxdomain "github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

var questionULIDRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)

// canRetryDelivery reports whether questionID has a target that the delivery
// worker wakes: a rex pane while Rex delivery is on (ADR 0023), or a registered
// machine (ADR 0022).
func (a *App) canRetryDelivery(questionID string) bool {
	return a.deliver.CanRetry(questionID)
}

// handleRetryDelivery handles POST /v1/questions/{id}/retry-delivery by
// enqueuing one async rex wake onto deliveranswer.Worker (ADR 0023).
func (a *App) handleRetryDelivery(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !questionULIDRe.MatchString(id) {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("deliveranswer: question id must be a 26-character ULID"))

		return
	}

	q, ok := a.questions.Get(id)
	if !ok {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("deliveranswer: unknown question %q", id))

		return
	}

	if q.Status != inboxdomain.StatusConfirmed {
		httpapi.WriteError(w, http.StatusConflict, fmt.Errorf("deliveranswer: question %s is in status %q, want confirmed", id, q.Status))

		return
	}

	if strings.TrimSpace(q.DeliveryError) == "" {
		httpapi.WriteError(w, http.StatusConflict, fmt.Errorf("deliveranswer: question %s has no delivery failure to retry", id))

		return
	}

	if !a.canRetryDelivery(id) {
		httpapi.WriteError(w, http.StatusConflict, deliveranswer.ErrNoRexTarget)

		return
	}

	if err := a.deliver.RetryQuestion(r.Context(), q.Project, id); err != nil {
		httpapi.WriteError(w, mapRetryDeliveryErr(err), err)

		return
	}

	httpapi.WriteJSON(w, http.StatusAccepted, api.RetryDeliveryResponse{
		Queued:     true,
		QuestionID: id,
	})
}

func mapRetryDeliveryErr(err error) int {
	switch {
	case errors.Is(err, deliveranswer.ErrRetryAlreadyInFlight),
		errors.Is(err, deliveranswer.ErrNoRexTarget):
		return http.StatusConflict
	case errors.Is(err, deliveranswer.ErrQueueFull):
		return http.StatusTooManyRequests
	case errors.Is(err, deliveranswer.ErrWorkerClosed):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

func extractDeliveryFailedReason(raw json.RawMessage) string {
	var d struct {
		Reason string `json:"reason"`
	}

	_ = json.Unmarshal(raw, &d)

	return deliveranswer.SanitizeReason(d.Reason)
}

// recoverDelivery acts on the wakes the last run left behind (ADR 0053): one
// whose effect never started runs once now; one that was attempted is not typed
// again, and the owner sees DeliveryFailed with the retry button instead.
func (a *App) recoverDelivery(ctx context.Context) {
	n, err := a.deliver.Recover(ctx)
	if err != nil {
		a.logger.Warn("delivery recovery incomplete", "err", err)
	}

	if n > 0 {
		a.logger.Info("delivery recovery", "intents", n)
	}
}
