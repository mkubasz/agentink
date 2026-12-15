package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
)

const (
	defaultPerCheckTimeout = 2 * time.Second
	defaultWholeTimeout    = 3 * time.Second
)

// DependencyCheck defines one bounded readiness dependency probe.
type DependencyCheck struct {
	Name     string
	Check    func(ctx context.Context) error
	inFlight chan struct{}
}

// DependencyStatus is the JSON status reported for one readiness dependency.
type DependencyStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// LiveResponse is returned by GET /healthz/live.
type LiveResponse struct {
	Status string `json:"status"`
}

// ReadyResponse is returned by GET /healthz/ready.
type ReadyResponse struct {
	Status       string             `json:"status"`
	Dependencies []DependencyStatus `json:"dependencies"`
}

// HealthOption configures HealthHandler timeouts.
type HealthOption func(*HealthHandler)

// WithHealthTimeouts sets per-check and overall readiness timeouts.
func WithHealthTimeouts(perCheck, whole time.Duration) HealthOption {
	return func(h *HealthHandler) {
		if perCheck > 0 {
			h.perCheckTimeout = perCheck
		}

		if whole > 0 {
			h.wholeTimeout = whole
		}
	}
}

// HealthHandler serves /healthz/live and /healthz/ready with parallel,
// concurrency-bounded (cap 1 per dependency) readiness checks.
type HealthHandler struct {
	checks          []DependencyCheck
	logger          *slog.Logger
	perCheckTimeout time.Duration
	wholeTimeout    time.Duration
}

// NewHealthHandler wires bounded readiness probes.
func NewHealthHandler(checks []DependencyCheck, logger *slog.Logger, opts ...HealthOption) *HealthHandler {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	managed := make([]DependencyCheck, len(checks))
	for i, c := range checks {
		c.inFlight = make(chan struct{}, 1)
		managed[i] = c
	}

	h := &HealthHandler{
		checks:          managed,
		logger:          logger,
		perCheckTimeout: defaultPerCheckTimeout,
		wholeTimeout:    defaultWholeTimeout,
	}

	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}

	return h
}

// HandleLive serves GET /healthz/live without touching external dependencies.
func (h *HealthHandler) HandleLive(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, LiveResponse{Status: "ok"})
}

type indexedHealthStatus struct {
	index  int
	status DependencyStatus
}

// HandleReady serves GET /healthz/ready by running all dependency checks in
// parallel under a shared wholeTimeout and per-dependency inFlight semaphore.
func (h *HealthHandler) HandleReady(w http.ResponseWriter, r *http.Request) {
	deps := make([]DependencyStatus, len(h.checks))
	allHealthy := len(h.checks) > 0

	if len(h.checks) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), h.wholeTimeout)
		defer cancel()

		results := make(chan indexedHealthStatus, len(h.checks))

		for i, c := range h.checks {
			go h.runCheck(ctx, i, c, results)
		}

		h.collectResults(ctx, r.Context(), results, deps)

		for _, d := range deps {
			if d.Status != "connected" {
				allHealthy = false
			}
		}
	}

	resp := ReadyResponse{Status: "not_ready", Dependencies: deps}
	code := http.StatusServiceUnavailable

	if allHealthy {
		resp.Status = "ready"
		code = http.StatusOK
	}

	WriteJSON(w, code, resp)
}

func (h *HealthHandler) collectResults(ctx, reqCtx context.Context, results <-chan indexedHealthStatus, deps []DependencyStatus) {
	received := make([]bool, len(h.checks))

	for count := 0; count < len(h.checks); {
		select {
		case res := <-results:
			if !received[res.index] {
				deps[res.index] = res.status
				received[res.index] = true
				count++
			}
		case <-ctx.Done():
			status := "timeout"
			if errors.Is(reqCtx.Err(), context.Canceled) {
				status = "cancelled"
			}

			for i, c := range h.checks {
				if !received[i] {
					deps[i] = DependencyStatus{Name: c.Name, Status: status}
					received[i] = true
					count++
				}
			}
		}
	}
}

func (h *HealthHandler) runCheck(parent context.Context, index int, c DependencyCheck, results chan<- indexedHealthStatus) {
	ctx, cancel := context.WithTimeout(parent, h.perCheckTimeout)
	defer cancel()

	var err error

	select {
	case c.inFlight <- struct{}{}:
		if ctx.Err() != nil {
			<-c.inFlight

			err = ctx.Err()

			break
		}

		checked := make(chan error, 1)

		go func() {
			defer func() { <-c.inFlight }()

			checked <- c.Check(ctx)
		}()

		select {
		case err = <-checked:
			if ctx.Err() != nil {
				err = ctx.Err()
			}
		case <-ctx.Done():
			err = ctx.Err()
		}
	case <-ctx.Done():
		err = ctx.Err()
	}

	status := DependencyStatus{Name: c.Name, Status: "connected"}

	switch {
	case errors.Is(err, context.DeadlineExceeded):
		status.Status = "timeout"
	case errors.Is(err, context.Canceled):
		status.Status = "cancelled"
	case err != nil:
		status.Status = "disconnected"
	}

	if err != nil {
		h.logger.Error("readiness dependency check failed",
			slog.String("dependency", c.Name),
			slog.String("status", status.Status),
			slog.Any("err", err),
		)
	}

	results <- indexedHealthStatus{index: index, status: status}
}
