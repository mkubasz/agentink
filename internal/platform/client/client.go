// Package client is how `agentink-cli` talks to `agentinkd`: JSON over HTTP on the daemon's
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
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// ErrUnreachable means no daemon answered on the socket.
var ErrUnreachable = errors.New("agentinkd is not running")

// ErrRequestTimeout means one request ran past the client's own limit
// (RequestTimeout) while the caller's deadline still allowed more.
var ErrRequestTimeout = errors.New("agentinkd did not answer one request in time")

// ErrWaitTimeout means --wait expired before the owner confirmed an answer.
var ErrWaitTimeout = errors.New("timed out waiting for answer")

// ErrBadID means an id that is no URL path segment (empty, "." or ".."):
// the request would reach another route or none, so it is not sent.
var ErrBadID = errors.New("not an id")

// ErrUnknownRoute means the running agentinkd has no such route: it predates this
// agentink-cli and needs a restart.
var ErrUnknownRoute = errors.New("agentinkd does not know this request")

// APIError is a non-2xx answer from the daemon. UnknownRoute marks the mux's
// own plain-text 404 or 405 (no API JSON body): a route this agentinkd lacks.
type APIError struct {
	Status       int
	Msg          string
	UnknownRoute bool
	// Refusal is what a guarded move or a plan lacks; nil for every other answer.
	Refusal *api.CheckRefusal
}

func (e *APIError) Error() string { return fmt.Sprintf("agentinkd: %d: %s", e.Status, e.Msg) }

// Is lets errors.Is(err, ErrUnknownRoute) find an unknown route.
func (e *APIError) Is(target error) bool { return e.UnknownRoute && target == ErrUnknownRoute }

// Client calls the daemon.
type Client struct {
	http   *http.Client
	stream *http.Client
	base   string
}

// RequestTimeout bounds one request (a stream has none), whatever the
// caller's context allows.
const RequestTimeout = 30 * time.Second

// New returns a client for the daemon on socketPath.
func New(socketPath string) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer

			return d.DialContext(ctx, "unix", socketPath)
		},
	}

	return &Client{
		http:   &http.Client{Transport: tr, Timeout: RequestTimeout},
		stream: &http.Client{Transport: tr, Timeout: 0},
		base:   "http://agentinkd",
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

// Review fetches one review of a mission's changes.
func (c *Client) Review(ctx context.Context, id string) (api.MissionReview, error) {
	var out api.MissionReview

	return out, c.call(ctx, http.MethodGet, "/v1/reviews/"+url.PathEscape(id), nil, &out)
}

const hostsPath = "/v1/hosts"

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

// AddHost registers a machine, or renews its code, and returns the code once.
func (c *Client) AddHost(ctx context.Context, req api.AddHostRequest) (api.AddHostResponse, error) {
	var out api.AddHostResponse

	return out, c.call(ctx, http.MethodPost, hostsPath, req, &out)
}

// Hosts lists the registered machines.
func (c *Client) Hosts(ctx context.Context) (api.HostsResponse, error) {
	var out api.HostsResponse

	return out, c.call(ctx, http.MethodGet, hostsPath, nil, &out)
}

// AllowHost lets a machine see one more project.
func (c *Client) AllowHost(ctx context.Context, name, project string) (api.Host, error) {
	var out api.Host

	return out, c.call(ctx, http.MethodPost, hostsPath+"/"+url.PathEscape(name)+"/projects/"+url.PathEscape(project), nil, &out)
}

// SetHostAddress sets where the Mac reaches a machine over SSH.
func (c *Client) SetHostAddress(ctx context.Context, name, ssh string) (api.Host, error) {
	var out api.Host

	return out, c.call(ctx, http.MethodPost, hostsPath+"/"+url.PathEscape(name)+"/ssh", api.HostAddressRequest{SSH: ssh}, &out)
}

// RevokeHost ends a machine's access; stop ends its running missions first.
func (c *Client) RevokeHost(ctx context.Context, name string, stop bool) error {
	path := hostsPath + "/" + url.PathEscape(name)
	if stop {
		path += "?stop=true"
	}

	var out struct{}

	return c.call(ctx, http.MethodDelete, path, nil, &out)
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

// Modules reads a project's module map.
func (c *Client) Modules(ctx context.Context, project string) (api.ProjectModulesResponse, error) {
	var out api.ProjectModulesResponse

	return out, c.call(ctx, http.MethodGet, "/v1/projects/"+url.PathEscape(project)+"/modules", nil, &out)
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

		if strings.HasPrefix(trimmed, "data:") && settles(eventType) {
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
// question was withdrawn or, asked on a registered machine, refused by the hub,
// and will never be answered.
func isSettled(status string) bool {
	return status == "confirmed" || status == "delivered" || status == "withdrawn" || status == "refused"
}

// settles is true for the events after which a question may be settled.
func settles(event string) bool {
	switch event {
	case "AnswerConfirmed", "AnswerDelivered", "QuestionWithdrawn", "QuestionRefused":
		return true
	default:
		return false
	}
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

// SetSpecLevel writes a spec's level: and its log line with spec_hash CAS.
func (c *Client) SetSpecLevel(ctx context.Context, project, id string, req api.SetSpecLevelRequest) (api.SpecDetail, error) {
	var out api.SpecDetail

	return out, c.call(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(project)+"/specs/"+url.PathEscape(id)+"/level", req, &out)
}

// SpecChecks reads a spec's gate rows and their states for the checkout in folder.
func (c *Client) SpecChecks(ctx context.Context, project, id, folder string) (api.SpecChecks, error) {
	var out api.SpecChecks

	return out, c.call(ctx, http.MethodGet, checksPath(project, id)+"?"+url.Values{"folder": {folder}}.Encode(), nil, &out)
}

// RecordCheck stores what a row's check showed and returns the row as it stands now.
func (c *Client) RecordCheck(ctx context.Context, project, id, row string, req api.RecordCheckRequest) (api.CheckRow, error) {
	var out api.CheckRow

	return out, c.call(ctx, http.MethodPost, checksPath(project, id)+"/"+url.PathEscape(row)+"/results", req, &out)
}

// WaiveCheck asks the owner to let a row go without a result, or says where that question stands.
func (c *Client) WaiveCheck(ctx context.Context, project, id, row string, req api.WaiveCheckRequest) (api.CheckWaiver, error) {
	var out api.CheckWaiver

	return out, c.call(ctx, http.MethodPost, checksPath(project, id)+"/"+url.PathEscape(row)+"/waiver", req, &out)
}

// ReviewRound hands over one review round and returns what the rounds so far were worth.
func (c *Client) ReviewRound(ctx context.Context, project, id string, req api.ReviewRoundRequest) (api.ReviewReport, error) {
	var out api.ReviewReport

	return out, c.call(ctx, http.MethodPost, specPath(project, id)+"/review-rounds", req, &out)
}

// ReviewReport is what the reviews of a spec's code found and missed.
func (c *Client) ReviewReport(ctx context.Context, project, id string) (api.ReviewReport, error) {
	var out api.ReviewReport

	return out, c.call(ctx, http.MethodGet, specPath(project, id)+"/review-report", nil, &out)
}

// AcceptPlan stores the spec's plan in the checkout in folder as accepted.
func (c *Client) AcceptPlan(ctx context.Context, project, id, folder string) (api.ReadyResponse, error) {
	var out api.ReadyResponse

	return out, c.call(ctx, http.MethodPost, checksPath(project, id)+"/plan", api.AcceptPlanRequest{Folder: folder}, &out)
}

// Ready asks whether the spec may move.
func (c *Client) Ready(ctx context.Context, project, id string, req api.ReadyRequest) (api.ReadyResponse, error) {
	var out api.ReadyResponse

	return out, c.call(ctx, http.MethodPost, checksPath(project, id)+"/ready", req, &out)
}

func checksPath(project, id string) string { return specPath(project, id) + "/checks" }

func specPath(project, id string) string {
	return "/v1/projects/" + url.PathEscape(project) + "/specs/" + url.PathEscape(id)
}

// RegisterSpec makes the hub read a spec file written in the project.
func (c *Client) RegisterSpec(ctx context.Context, project string, req api.RegisterSpecRequest) (api.SpecDetail, error) {
	var out api.SpecDetail

	return out, c.call(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(project)+"/specs", req, &out)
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

// Villages returns active village layouts for all registered projects (or one when project != "").
func (c *Client) Villages(ctx context.Context, project string) (api.VillagesResponse, error) {
	p := "/v1/villages"
	if project != "" {
		p += "?project=" + url.QueryEscape(project)
	}

	var out api.VillagesResponse

	return out, c.call(ctx, http.MethodGet, p, nil, &out)
}

// Village returns the active village layout for project.
func (c *Client) Village(ctx context.Context, project string) (api.ProjectVillage, error) {
	var out api.ProjectVillage

	return out, c.call(ctx, http.MethodGet, "/v1/projects/"+url.PathEscape(project)+"/village", nil, &out)
}

// SaveVillage validates and persists a project's village layout (.agentink/village.json).
func (c *Client) SaveVillage(ctx context.Context, project string, layout api.VillageLayout) (api.ProjectVillage, error) {
	var out api.ProjectVillage

	return out, c.call(ctx, http.MethodPut, "/v1/projects/"+url.PathEscape(project)+"/village", layout, &out)
}

// ResetVillage deletes .agentink/village.json and reverts the project to its default village layout.
func (c *Client) ResetVillage(ctx context.Context, project string) (api.ProjectVillage, error) {
	var out api.ProjectVillage

	return out, c.call(ctx, http.MethodDelete, "/v1/projects/"+url.PathEscape(project)+"/village", nil, &out)
}

// GenerateVillage generates a procedural village layout (optionally workflow-synced) for project.
func (c *Client) GenerateVillage(ctx context.Context, project string, req api.GenerateVillageRequest) (api.ProjectVillage, error) {
	var out api.ProjectVillage

	return out, c.call(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(project)+"/village/generate", req, &out)
}

// PreviewMission resolves skill/doc preamble and CLI command preview for project.
func (c *Client) PreviewMission(ctx context.Context, project string, req api.MissionPreviewRequest) (api.MissionPreviewResponse, error) {
	var out api.MissionPreviewResponse

	return out, c.call(ctx, http.MethodPost, "/v1/projects/"+url.PathEscape(project)+"/missions/preview", req, &out)
}

// LaunchMission launches a tracked agent mission for project (or standalone when project is empty).
func (c *Client) LaunchMission(ctx context.Context, project string, req api.LaunchMissionRequest) (api.MissionView, error) {
	var out api.MissionView

	p := "/v1/missions"
	if project != "" {
		p = "/v1/projects/" + url.PathEscape(project) + "/missions"
	}

	return out, c.call(ctx, http.MethodPost, p, req, &out)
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

// SendMissionInput sends chat text directly to an active mission's terminal.
func (c *Client) SendMissionInput(ctx context.Context, missionID, text string) (api.SendMissionInputResponse, error) {
	var out api.SendMissionInputResponse

	return out, c.call(ctx, http.MethodPost, "/v1/missions/"+url.PathEscape(missionID)+"/input", api.SendMissionInputRequest{Text: text}, &out)
}

// SendMissionKey sends a single raw key press (e.g. "1", "2", "escape") to an active mission's terminal.
func (c *Client) SendMissionKey(ctx context.Context, missionID, key string) (api.SendMissionInputResponse, error) {
	var out api.SendMissionInputResponse

	return out, c.call(ctx, http.MethodPost, "/v1/missions/"+url.PathEscape(missionID)+"/input", api.SendMissionInputRequest{Key: key}, &out)
}

// StopMission stops a non-terminal mission cleanly.
func (c *Client) StopMission(ctx context.Context, missionID string) (api.MissionView, error) {
	var out api.MissionView

	return out, c.call(ctx, http.MethodPost, "/v1/missions/"+url.PathEscape(missionID)+"/stop", struct{}{}, &out)
}

// FinishMission explicitly completes a running local mission cleanly (exit_code: 0).
func (c *Client) FinishMission(ctx context.Context, missionID string) (api.MissionView, error) {
	var out api.MissionView

	return out, c.call(ctx, http.MethodPost, "/v1/missions/"+url.PathEscape(missionID)+"/finish", struct{}{}, &out)
}

// RequeueMission updates schedule, folder/worktree, or prep retry options on a queued mission.
func (c *Client) RequeueMission(ctx context.Context, missionID string, req api.RequeueMissionRequest) (api.MissionView, error) {
	var out api.MissionView

	return out, c.call(ctx, http.MethodPost, "/v1/missions/"+url.PathEscape(missionID)+"/requeue", req, &out)
}

// RegisterMission registers a manually opened agent session or re-attaches/reopens
// an existing mission (Unix socket only).
func (c *Client) RegisterMission(ctx context.Context, req api.RegisterMissionRequest) (api.RegisterMissionResponse, error) {
	var out api.RegisterMissionResponse

	return out, c.call(ctx, http.MethodPost, "/v1/missions/register", req, &out)
}

// ReopenMission relaunches a terminal mission (resuming its saved session ID if known).
func (c *Client) ReopenMission(ctx context.Context, missionID string, req api.ReopenMissionRequest) (api.MissionView, error) {
	var out api.MissionView

	return out, c.call(ctx, http.MethodPost, "/v1/missions/"+url.PathEscape(missionID)+"/reopen", req, &out)
}

// PostActivity hands one mission activity record to the hub (socket only).
func (c *Client) PostActivity(ctx context.Context, rec api.MissionActivity) error {
	var out struct{}

	return c.call(ctx, http.MethodPost, "/v1/missions/"+url.PathEscape(rec.MissionID)+"/activity", rec, &out)
}

// Activity reads one page of a mission's timeline after seq after (0: from the start).
func (c *Client) Activity(ctx context.Context, missionID string, after int64, limit int) (api.MissionActivityPage, error) {
	vals := url.Values{}
	if after > 0 {
		vals.Set("after", strconv.FormatInt(after, 10))
	}

	if limit > 0 {
		vals.Set("limit", strconv.Itoa(limit))
	}

	p := "/v1/missions/" + url.PathEscape(missionID) + "/activity"
	if enc := vals.Encode(); enc != "" {
		p += "?" + enc
	}

	var out api.MissionActivityPage

	return out, c.call(ctx, http.MethodGet, p, nil, &out)
}

// errRead marks a response body that could not be read.
var errRead = errors.New("client: read")

// transportError names a request the client's own limit cut
// ErrRequestTimeout (the caller's deadline still allowed more), else kind.
func transportError(ctx context.Context, kind, err error) error {
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return fmt.Errorf("%w: %w", ErrRequestTimeout, err)
	}

	return fmt.Errorf("%w: %w", kind, err)
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	if err := checkSegments(path); err != nil {
		return err
	}

	body, err := encodeBody(in)
	if err != nil {
		return err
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
		return transportError(ctx, ErrUnreachable, err)
	}

	defer resp.Body.Close() //nolint:errcheck // read-only response body

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return transportError(ctx, errRead, err)
	}

	if resp.StatusCode/100 != 2 {
		var apiErr api.Error

		decodeErr := json.Unmarshal(raw, &apiErr)
		if apiErr.Error == "" {
			apiErr.Error = http.StatusText(resp.StatusCode)
		}

		unknown := decodeErr != nil && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed)

		return &APIError{Status: resp.StatusCode, Msg: apiErr.Error, UnknownRoute: unknown, Refusal: refusalIn(raw)}
	}

	if len(bytes.TrimSpace(raw)) == 0 {
		return nil // 204 No Content
	}

	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("client: decode: %w", err)
	}

	return nil
}

func refusalIn(body []byte) *api.CheckRefusal {
	var r api.CheckRefusal
	if err := json.Unmarshal(body, &r); err != nil || len(r.Missing) == 0 {
		return nil
	}

	return &r
}

// checkSegments refuses a path with an empty, "." or ".." segment: an id
// escaped into it was empty or a dot, and the mux would answer another route
// or a plain 404 ("restart agentinkd").
func checkSegments(path string) error {
	p, _, _ := strings.Cut(path, "?")
	for seg := range strings.SplitSeq(strings.TrimPrefix(p, "/"), "/") {
		if err := CheckID(seg); err != nil {
			return err
		}
	}

	return nil
}

// CheckID refuses an id or name that cannot be one path segment (empty, "."
// or ".."): callers with several ids check them all before the first request.
func CheckID(id string) error {
	if id == "" || id == "." || id == ".." {
		return fmt.Errorf("%w: %q", ErrBadID, id)
	}

	return nil
}

// encodeBody marshals a request body; nil sends none.
func encodeBody(in any) (io.Reader, error) {
	if in == nil {
		return nil, nil
	}

	b, err := json.Marshal(in)
	if err != nil {
		return nil, fmt.Errorf("client: marshal: %w", err)
	}

	return bytes.NewReader(b), nil
}
