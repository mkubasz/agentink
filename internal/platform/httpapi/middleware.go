package httpapi

import (
	"bufio"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

type responseCapture struct {
	http.ResponseWriter
	status      int
	written     int64
	wroteHeader bool
	firstByteAt time.Time
}

func (rc *responseCapture) WriteHeader(code int) {
	if !rc.wroteHeader {
		rc.status = code
		rc.wroteHeader = true
		rc.firstByteAt = time.Now()
	}

	rc.ResponseWriter.WriteHeader(code)
}

func (rc *responseCapture) Write(p []byte) (int, error) {
	if !rc.wroteHeader {
		rc.status = http.StatusOK
		rc.wroteHeader = true
		rc.firstByteAt = time.Now()
	}

	n, err := rc.ResponseWriter.Write(p)
	rc.written += int64(n)

	return n, err
}

func (rc *responseCapture) isSSE() bool {
	ct := rc.Header().Get("Content-Type")
	mediaType, _, _ := strings.Cut(ct, ";")

	return strings.EqualFold(strings.TrimSpace(mediaType), "text/event-stream")
}

// Flush preserves http.Flusher for streaming handlers such as SSEBroker.
func (rc *responseCapture) Flush() {
	if fl, ok := rc.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

// Hijack lets a handler take over the connection, as the WebSocket session channel does. The
// status is recorded as 101 Switching Protocols, which is what the upgrade answers.
func (rc *responseCapture) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := rc.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("httpapi: the ResponseWriter does not support hijacking")
	}

	conn, rw, err := hj.Hijack()
	if err == nil && !rc.wroteHeader {
		rc.status, rc.wroteHeader, rc.firstByteAt = http.StatusSwitchingProtocols, true, time.Now()
	}

	return conn, rw, err //nolint:wrapcheck // the standard library's own error
}

// Unwrap lets http.ResponseController reach the underlying ResponseWriter.
func (rc *responseCapture) Unwrap() http.ResponseWriter {
	return rc.ResponseWriter
}

// RecoverPanic catches panics from next, logs the stack trace with slog, and
// writes a 500 JSON error if headers have not been written yet. http.ErrAbortHandler goes on to
// net/http, which cuts the connection so that the client sees the answer is not whole.
func RecoverPanic(logger *slog.Logger, next http.Handler) http.Handler {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capW := &responseCapture{ResponseWriter: w, status: http.StatusOK}

		defer func() {
			if rec := recover(); rec != nil {
				if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(rec)
				}

				logger.Error("http handler panicked",
					slog.String("method", r.Method),
					slog.String("path", normalizedPattern(r)),
					slog.Any("panic", rec),
					slog.String("stack", string(debug.Stack())),
				)

				if !capW.wroteHeader {
					WriteError(capW, http.StatusInternalServerError, errors.New("httpapi: internal server error"))
				}
			}
		}()

		next.ServeHTTP(capW, r)
	})
}

// LogAccess logs structured HTTP request/response metadata using the normalized
// route pattern (r.Pattern) without logging query strings, headers, or bodies. A
// request whose handler panics is logged too, with response.aborted.
func LogAccess(logger *slog.Logger, next http.Handler) http.Handler {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		capW := &responseCapture{ResponseWriter: w, status: http.StatusOK}

		finished := false

		defer func() { logRequest(logger, r, capW, start, !finished) }()

		next.ServeHTTP(capW, r)

		finished = true
	})
}

func logRequest(logger *slog.Logger, r *http.Request, capW *responseCapture, start time.Time, aborted bool) {
	path := normalizedPattern(r)
	reqGroup := slog.Group("request",
		slog.String("method", r.Method),
		slog.String("path", path),
	)

	status := capW.status
	if aborted && !capW.wroteHeader {
		status = http.StatusInternalServerError
	}

	response := []any{slog.Int("status", status), slog.Int64("size", capW.written)}
	if aborted {
		response = append(response, slog.Bool("aborted", true))
	}

	if capW.isSSE() {
		ttfb := time.Since(start)
		if !capW.firstByteAt.IsZero() {
			ttfb = capW.firstByteAt.Sub(start)
		}

		response = append(response,
			slog.Int64("ttfb_ms", ttfb.Milliseconds()),
			slog.Int64("stream_duration_ms", time.Since(start).Milliseconds()),
		)
		logger.Debug("access_stream", reqGroup, slog.Group("response", response...))

		return
	}

	response = append(response, slog.Int64("duration_ms", time.Since(start).Milliseconds()))

	if strings.HasPrefix(path, "/healthz/") {
		logger.Debug("access", reqGroup, slog.Group("response", response...))

		return
	}

	logger.Info("access", reqGroup, slog.Group("response", response...))
}

func normalizedPattern(r *http.Request) string {
	if method, path, ok := strings.Cut(r.Pattern, " "); ok && method == r.Method {
		return path
	}

	if r.Pattern != "" {
		return r.Pattern
	}

	return r.URL.Path
}
