// Package client is how `ink` talks to `inkd`: JSON over HTTP on the daemon's
// Unix socket. It knows nothing of the worker (ADR 0007).
package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// ErrUnreachable means no daemon answered on the socket.
var ErrUnreachable = errors.New("inkd is not running")

// ErrWaitTimeout means --wait expired before the owner confirmed an answer.
var ErrWaitTimeout = errors.New("timed out waiting for answer")

// APIError is a non-2xx answer from the daemon.
type APIError struct {
	Status int
	Msg    string
}

func (e *APIError) Error() string { return fmt.Sprintf("inkd: %d: %s", e.Status, e.Msg) }

// Client calls the daemon.
type Client struct {
	http   *http.Client
	stream *http.Client
	base   string
}

// New returns a client for the daemon on socketPath.
func New(socketPath string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer

			return d.DialContext(ctx, "unix", socketPath)
		},
	}

	return &Client{
		http:   &http.Client{Transport: tr, Timeout: 30 * time.Second},
		stream: &http.Client{Transport: tr, Timeout: 0},
		base:   "http://inkd",
	}
}

// NewHTTP returns a client for a daemon reachable over plain HTTP (tests).
func NewHTTP(base string, hc *http.Client) *Client {
	streamClient := &http.Client{Transport: hc.Transport, Timeout: 0}

	return &Client{http: hc, stream: streamClient, base: base}
}

// Status asks the daemon how it is.
func (c *Client) Status(ctx context.Context) (api.Status, error) {
	var out api.Status

	return out, c.call(ctx, http.MethodGet, "/v1/status", nil, &out)
}

// Ask submits a question.
func (c *Client) Ask(ctx context.Context, req api.AskRequest) (api.AskResponse, error) {
	var out api.AskResponse

	return out, c.call(ctx, http.MethodPost, "/v1/questions", req, &out)
}

// Inbox lists the open questions, for one project when project is not empty.
func (c *Client) Inbox(ctx context.Context, project string) ([]api.InboxRow, error) {
	path := "/v1/inbox"
	if project != "" {
		path += "?project=" + url.QueryEscape(project)
	}

	var out []api.InboxRow

	return out, c.call(ctx, http.MethodGet, path, nil, &out)
}

// Question returns where one question stands, with its answer once confirmed.
func (c *Client) Question(ctx context.Context, id string) (api.Question, error) {
	var out api.Question

	return out, c.call(ctx, http.MethodGet, "/v1/questions/"+url.PathEscape(id), nil, &out)
}

// AddDevice registers a reader and returns its token once.
func (c *Client) AddDevice(ctx context.Context, req api.AddDeviceRequest) (api.AddDeviceResponse, error) {
	var out api.AddDeviceResponse

	return out, c.call(ctx, http.MethodPost, "/v1/devices", req, &out)
}

// RevokeDevice ends a reader's access.
func (c *Client) RevokeDevice(ctx context.Context, name string) error {
	var out struct{}

	return c.call(ctx, http.MethodDelete, "/v1/devices/"+url.PathEscape(name), nil, &out)
}

// Devices lists the readers.
func (c *Client) Devices(ctx context.Context) ([]api.Device, error) {
	var out []api.Device

	return out, c.call(ctx, http.MethodGet, "/v1/devices", nil, &out)
}

// RegisterProject adds a project.
func (c *Client) RegisterProject(ctx context.Context, req api.RegisterProjectRequest) (api.Project, error) {
	var out api.Project

	return out, c.call(ctx, http.MethodPost, "/v1/projects", req, &out)
}

// Projects lists the registered projects.
func (c *Client) Projects(ctx context.Context) ([]api.Project, error) {
	var out []api.Project

	return out, c.call(ctx, http.MethodGet, "/v1/projects", nil, &out)
}

// ConfirmAnswer submits a confirmed answer to a question.
func (c *Client) ConfirmAnswer(ctx context.Context, id string, req api.ConfirmAnswerRequest) (api.Question, error) {
	var out api.Question

	return out, c.call(ctx, http.MethodPost, "/v1/questions/"+url.PathEscape(id)+"/answer", req, &out)
}

// WithdrawQuestion takes back a pending question (QuestionWithdrawn).
func (c *Client) WithdrawQuestion(ctx context.Context, id string, req api.WithdrawQuestionRequest) (api.Question, error) {
	var out api.Question

	return out, c.call(ctx, http.MethodPost, "/v1/questions/"+url.PathEscape(id)+"/withdraw", req, &out)
}

// ConfirmBatch atomically confirms a round of staged answers.
func (c *Client) ConfirmBatch(ctx context.Context, req api.ConfirmBatchRequest) (api.ConfirmBatchResponse, error) {
	var out api.ConfirmBatchResponse

	return out, c.call(ctx, http.MethodPost, "/v1/questions/confirm-batch", req, &out)
}

// WaitQuestion blocks on GET /v1/events until question id is confirmed or
// withdrawn, or ctx expires. Deadline expiry maps to ErrWaitTimeout (never ErrUnreachable).
func (c *Client) WaitQuestion(ctx context.Context, id string) (api.Question, error) {
	q, err := c.Question(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			return api.Question{}, ErrWaitTimeout
		}

		return api.Question{}, err
	}

	if isSettled(q.Status) {
		return q, nil
	}

	target := c.base + "/v1/events?subject=" + url.QueryEscape("question/"+id)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return api.Question{}, fmt.Errorf("client: wait request: %w", err)
	}

	resp, err := c.stream.Do(req)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return api.Question{}, ErrWaitTimeout
		}

		return api.Question{}, fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return api.Question{}, &APIError{Status: resp.StatusCode, Msg: http.StatusText(resp.StatusCode)}
	}

	// Re-check once after subscribing so an answer arriving between the initial
	// GET and SSE connect is never missed.
	if fresh, checkErr := c.Question(ctx, id); checkErr == nil && isSettled(fresh.Status) {
		return fresh, nil
	}

	return c.readWaitStream(ctx, resp.Body, id)
}

func (c *Client) readWaitStream(ctx context.Context, body io.Reader, id string) (api.Question, error) {
	reader := bufio.NewReader(body)
	eventType := ""

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				return api.Question{}, ErrWaitTimeout
			}

			return api.Question{}, fmt.Errorf("client: wait stream: %w", err)
		}

		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, "event:"); ok {
			eventType = strings.TrimSpace(after)

			continue
		}

		if strings.HasPrefix(trimmed, "data:") && (eventType == "AnswerConfirmed" || eventType == "AnswerDelivered" || eventType == "QuestionWithdrawn") {
			fetchCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			q, qErr := c.Question(fetchCtx, id)

			cancel()

			if qErr == nil && isSettled(q.Status) {
				return q, nil
			}
		}
	}
}

// isSettled reports whether waiting is over: the owner answered, or the
// question was withdrawn and will never be answered.
func isSettled(status string) bool {
	return status == "confirmed" || status == "delivered" || status == "withdrawn"
}

// Specs lists spec summaries matching optional query filters.
func (c *Client) Specs(ctx context.Context, query map[string]string) ([]api.SpecSummary, error) {
	p := "/v1/specs"

	if len(query) > 0 {
		vals := url.Values{}

		for k, v := range query {
			if v != "" {
				vals.Set(k, v)
			}
		}

		if enc := vals.Encode(); enc != "" {
			p += "?" + enc
		}
	}

	var out []api.SpecSummary

	return out, c.call(ctx, http.MethodGet, p, nil, &out)
}

// SpecDetail returns one spec refreshed from disk.
func (c *Client) SpecDetail(ctx context.Context, project, id string) (api.SpecDetail, error) {
	var out api.SpecDetail

	return out, c.call(ctx, http.MethodGet, "/v1/projects/"+url.PathEscape(project)+"/specs/"+url.PathEscape(id), nil, &out)
}

// MoveSpec moves a spec card with spec_hash CAS.
func (c *Client) MoveSpec(ctx context.Context, project, id string, req api.MoveSpecRequest) (api.SpecDetail, error) {
	var out api.SpecDetail

	return out, c.call(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(project)+"/specs/"+url.PathEscape(id)+"/move", req, &out)
}

// LogSpec appends a single-line log note with spec_hash CAS.
func (c *Client) LogSpec(ctx context.Context, project, id string, req api.LogSpecRequest) (api.SpecDetail, error) {
	var out api.SpecDetail

	return out, c.call(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(project)+"/specs/"+url.PathEscape(id)+"/log", req, &out)
}

// Plans lists base plans for project (or all projects when empty).
func (c *Client) Plans(ctx context.Context, project string) ([]api.PlanView, error) {
	p := "/v1/plans"
	if project != "" {
		p += "?project=" + url.QueryEscape(project)
	}

	var out []api.PlanView

	return out, c.call(ctx, http.MethodGet, p, nil, &out)
}

// Workflows returns workflow definitions for project (or all projects when empty).
func (c *Client) Workflows(ctx context.Context, project string) (api.WorkflowsResponse, error) {
	p := "/v1/workflows"
	if project != "" {
		p += "?project=" + url.QueryEscape(project)
	}

	var out api.WorkflowsResponse

	return out, c.call(ctx, http.MethodGet, p, nil, &out)
}

// PreviewMission resolves skill/doc preamble and CLI command preview for project.
func (c *Client) PreviewMission(ctx context.Context, project string, req api.MissionPreviewRequest) (api.MissionPreviewResponse, error) {
	var out api.MissionPreviewResponse

	return out, c.call(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(project)+"/missions/preview", req, &out)
}

// LaunchMission launches a tracked agent mission for project.
func (c *Client) LaunchMission(ctx context.Context, project string, req api.LaunchMissionRequest) (api.MissionView, error) {
	var out api.MissionView

	return out, c.call(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(project)+"/missions", req, &out)
}

// Missions lists tracked missions matching optional query filters.
func (c *Client) Missions(ctx context.Context, query map[string]string) ([]api.MissionView, error) {
	p := "/v1/missions"

	if len(query) > 0 {
		vals := url.Values{}

		for k, v := range query {
			if v != "" {
				vals.Set(k, v)
			}
		}

		if enc := vals.Encode(); enc != "" {
			p += "?" + enc
		}
	}

	var out []api.MissionView

	return out, c.call(ctx, http.MethodGet, p, nil, &out)
}

// FocusMission focuses an active mission in its runtime.
func (c *Client) FocusMission(ctx context.Context, missionID string) (api.FocusMissionResponse, error) {
	var out api.FocusMissionResponse

	return out, c.call(ctx, http.MethodPost, "/v1/missions/"+url.PathEscape(missionID)+"/focus", struct{}{}, &out)
}

// StopMission stops a non-terminal mission cleanly.
func (c *Client) StopMission(ctx context.Context, missionID string) (api.MissionView, error) {
	var out api.MissionView

	return out, c.call(ctx, http.MethodPost, "/v1/missions/"+url.PathEscape(missionID)+"/stop", struct{}{}, &out)
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader

	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("client: marshal: %w", err)
		}

		body = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return fmt.Errorf("client: request: %w", err)
	}

	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}

	defer resp.Body.Close() //nolint:errcheck // read-only response body

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("client: read: %w", err)
	}

	if resp.StatusCode/100 != 2 {
		var apiErr api.Error

		_ = json.Unmarshal(raw, &apiErr)

		if apiErr.Error == "" {
			apiErr.Error = http.StatusText(resp.StatusCode)
		}

		return &APIError{Status: resp.StatusCode, Msg: apiErr.Error}
	}

	if len(bytes.TrimSpace(raw)) == 0 {
		return nil // 204 No Content
	}

	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("client: decode: %w", err)
	}

	return nil
}
