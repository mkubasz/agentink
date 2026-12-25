package domain

import (
	"errors"
	"net/http"
	"strings"
)

// ProblemError is a refusal with a stable problem code and HTTP status
// (application/problem+json, contracts/sandboxes/http/v1/problem).
type ProblemError struct {
	Code   string
	Status int
	Title  string
}

func (e *ProblemError) Error() string { return "sandboxes: " + e.Title }

// Refusals. Wrap them with fmt.Errorf("%w: detail") to add the detail.
var (
	ErrInvalid               = &ProblemError{"Invalid", http.StatusBadRequest, "invalid request"}
	ErrNotFound              = &ProblemError{"NotFound", http.StatusNotFound, "not found"}
	ErrPolicyDenied          = &ProblemError{"PolicyDenied", http.StatusForbidden, "denied by policy"}
	ErrParameterNotExposed   = &ProblemError{"ParameterNotExposed", http.StatusForbidden, "parameter not exposed by the template"}
	ErrInvalidTransition     = &ProblemError{"InvalidTransition", http.StatusConflict, "invalid transition"}
	ErrPlanChanged           = &ProblemError{"PlanChanged", http.StatusConflict, "plan changed since the preview"}
	ErrIdempotencyMismatch   = &ProblemError{"IdempotencyMismatch", http.StatusConflict, "idempotency key reused with a different request"}
	ErrVersionConflict       = &ProblemError{"VersionConflict", http.StatusPreconditionFailed, "resource version does not match"}
	ErrPreconditionRequired  = &ProblemError{"PreconditionRequired", http.StatusPreconditionRequired, "If-Match is required"}
	ErrUnsupportedCapability = &ProblemError{"UnsupportedCapability", http.StatusUnprocessableEntity, "unsupported capability"}
	ErrNoMatchingVariant     = &ProblemError{"NoMatchingVariant", http.StatusUnprocessableEntity, "no variant fits the request"}
	ErrQuotaExceeded         = &ProblemError{"QuotaExceeded", http.StatusTooManyRequests, "active sandbox limit reached"}
	ErrTargetUnavailable     = &ProblemError{"TargetUnavailable", http.StatusServiceUnavailable, "target unavailable"}
	ErrStoreUnavailable      = &ProblemError{"StoreUnavailable", http.StatusServiceUnavailable, "state store unavailable"}
)

// Internal refusals of the controller and the store; they never reach a client
// as such (the API maps them to a conflict).
var (
	ErrStaleGeneration    = errors.New("sandboxes: observation for an older generation")
	ErrStaleEpoch         = errors.New("sandboxes: observation for an older runtime epoch")
	ErrStaleClaim         = errors.New("sandboxes: claim lease superseded")
	ErrClaimHeld          = errors.New("sandboxes: another controller holds the claim")
	ErrRemovalUnconfirmed = errors.New("sandboxes: removal needs a confirmed absence")
	ErrAlreadyExists      = errors.New("sandboxes: sandbox id already exists")
	ErrForeignInstance    = errors.New("sandboxes: a foreign instance holds the allocation")
)

// CodeOf returns the problem code of err, or "" when it has none.
func CodeOf(err error) string {
	var p *ProblemError
	if errors.As(err, &p) {
		return p.Code
	}

	return ""
}

// StatusOf returns the HTTP status of err; 500 when it has no problem code.
func StatusOf(err error) int {
	var p *ProblemError
	if errors.As(err, &p) {
		return p.Status
	}

	return http.StatusInternalServerError
}

// Problem is the application/problem+json body.
type Problem struct {
	Type          string      `json:"type"`
	Title         string      `json:"title"`
	Status        int         `json:"status"`
	Detail        string      `json:"detail,omitempty"`
	Code          string      `json:"code"`
	CorrelationID string      `json:"correlationId,omitempty"`
	Retryable     bool        `json:"retryable"`
	Violations    []Violation `json:"violations,omitempty"`
}

// Violation is one unmet requirement.
type Violation struct {
	Field  string `json:"field,omitempty"`
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// ProblemFor turns err into a problem body. An error without a problem code
// becomes a generic 500 that leaks nothing of the internals.
func ProblemFor(err error, correlationID string) Problem {
	var p *ProblemError
	if !errors.As(err, &p) {
		return Problem{
			Type: "about:blank", Title: "internal error", Status: http.StatusInternalServerError,
			Code: "Internal", CorrelationID: correlationID, Retryable: true,
		}
	}

	detail := strings.TrimPrefix(err.Error(), p.Error())
	detail = strings.TrimPrefix(detail, ": ")

	return Problem{
		Type:          "https://agentink.local/problems/" + kebab(p.Code),
		Title:         p.Title,
		Status:        p.Status,
		Detail:        detail,
		Code:          p.Code,
		CorrelationID: correlationID,
		Retryable:     p.Status == http.StatusServiceUnavailable || p.Status == http.StatusTooManyRequests,
	}
}

func kebab(s string) string {
	var b strings.Builder

	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('-')
			}

			r += 'a' - 'A'
		}

		b.WriteRune(r)
	}

	return b.String()
}
