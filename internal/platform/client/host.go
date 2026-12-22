package client

import (
	"context"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// Self asks the daemon of this machine about its link to the hub.
func (c *Client) Self(ctx context.Context) (api.HostSelf, error) {
	var out api.HostSelf

	return out, c.call(ctx, http.MethodGet, "/v1/host", nil, &out)
}

// RetryRefused makes the daemon of this machine send refused items again.
func (c *Client) RetryRefused(ctx context.Context, req api.HostRetryRequest) (api.HostRetryResponse, error) {
	var out api.HostRetryResponse

	return out, c.call(ctx, http.MethodPost, "/v1/host/retry", req, &out)
}

// AddHostProject gives this machine a project's repository. A clone takes as long as
// it takes, so ctx is the only limit.
func (c *Client) AddHostProject(ctx context.Context, req api.HostProjectRequest) (api.HostProjectResponse, error) {
	var out api.HostProjectResponse

	return out, c.call(ctx, http.MethodPost, "/v1/host/projects", req, &out)
}
