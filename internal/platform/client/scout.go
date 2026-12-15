package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// ScoutEquipment lists all Scout equipment slots with masked secret status.
func (c *Client) ScoutEquipment(ctx context.Context) ([]api.ScoutEquipmentItem, error) {
	var out []api.ScoutEquipmentItem

	return out, c.call(ctx, http.MethodGet, "/v1/scout/equipment", nil, &out)
}

// UpsertScoutEquipment updates or creates one equipment item.
func (c *Client) UpsertScoutEquipment(ctx context.Context, id string, req api.UpsertScoutEquipmentRequest) (api.ScoutEquipmentItem, error) {
	var out api.ScoutEquipmentItem

	return out, c.call(ctx, http.MethodPut, "/v1/scout/equipment/"+url.PathEscape(id), req, &out)
}

// ScoutExpeditions lists Scout expeditions matching optional query filters.
func (c *Client) ScoutExpeditions(ctx context.Context, project, status string) ([]api.ScoutExpedition, error) {
	p := "/v1/scout/expeditions"
	vals := url.Values{}

	if project != "" {
		vals.Set("project", project)
	}

	if status != "" {
		vals.Set("status", status)
	}

	if enc := vals.Encode(); enc != "" {
		p += "?" + enc
	}

	var out []api.ScoutExpedition

	return out, c.call(ctx, http.MethodGet, p, nil, &out)
}

// ScoutExpedition returns one expedition with its saved report markdown.
func (c *Client) ScoutExpedition(ctx context.Context, id string) (api.ScoutExpedition, error) {
	var out api.ScoutExpedition

	return out, c.call(ctx, http.MethodGet, "/v1/scout/expeditions/"+url.PathEscape(id), nil, &out)
}

// CreateScoutExpedition creates a Scholar-planned Scout expedition.
func (c *Client) CreateScoutExpedition(ctx context.Context, req api.CreateScoutExpeditionRequest) (api.ScoutExpedition, error) {
	var out api.ScoutExpedition

	return out, c.call(ctx, http.MethodPost, "/v1/scout/expeditions", req, &out)
}

// LaunchScoutExpedition launches a planned Scout expedition.
func (c *Client) LaunchScoutExpedition(ctx context.Context, id string) (api.ScoutExpedition, error) {
	var out api.ScoutExpedition

	return out, c.call(ctx, http.MethodPost, "/v1/scout/expeditions/"+url.PathEscape(id)+"/launch", struct{}{}, &out)
}

// UpdateScoutWaypoint updates a waypoint status, note, and sources count.
func (c *Client) UpdateScoutWaypoint(ctx context.Context, id, wpID string, req api.UpdateScoutWaypointRequest) (api.ScoutExpedition, error) {
	var out api.ScoutExpedition

	p := "/v1/scout/expeditions/" + url.PathEscape(id) + "/waypoints/" + url.PathEscape(wpID)

	return out, c.call(ctx, http.MethodPost, p, req, &out)
}

// AppendScoutNote appends one journal note to an expedition.
func (c *Client) AppendScoutNote(ctx context.Context, id string, req api.AppendScoutNoteRequest) (api.ScoutExpedition, error) {
	var out api.ScoutExpedition

	return out, c.call(ctx, http.MethodPost, "/v1/scout/expeditions/"+url.PathEscape(id)+"/notes", req, &out)
}

// SaveScoutReport persists a Markdown report for an expedition.
func (c *Client) SaveScoutReport(ctx context.Context, id string, req api.SaveScoutReportRequest) (api.ScoutExpedition, error) {
	var out api.ScoutExpedition

	return out, c.call(ctx, http.MethodPost, "/v1/scout/expeditions/"+url.PathEscape(id)+"/report", req, &out)
}

// StopScoutExpedition stops an expedition.
func (c *Client) StopScoutExpedition(ctx context.Context, id string) (api.ScoutExpedition, error) {
	var out api.ScoutExpedition

	return out, c.call(ctx, http.MethodPost, "/v1/scout/expeditions/"+url.PathEscape(id)+"/stop", struct{}{}, &out)
}

// ScoutSandbox inspects the OpenShell + Marimo research sandbox for one expedition.
func (c *Client) ScoutSandbox(ctx context.Context, id string) (api.ScoutSandboxStatus, error) {
	var out api.ScoutSandboxStatus

	return out, c.call(ctx, http.MethodGet, "/v1/scout/expeditions/"+url.PathEscape(id)+"/sandbox", nil, &out)
}

// InitScoutSandbox scaffolds the Python 3.14 + uv + uv_build + Marimo + OpenShell lab workspace.
func (c *Client) InitScoutSandbox(ctx context.Context, id string, req api.InitScoutSandboxRequest) (api.ScoutSandboxStatus, error) {
	var out api.ScoutSandboxStatus

	return out, c.call(ctx, http.MethodPost, "/v1/scout/expeditions/"+url.PathEscape(id)+"/sandbox/init", req, &out)
}
