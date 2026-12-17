package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// MissionResume returns where a mission left off plus its answered and pending questions.
func (c *Client) MissionResume(ctx context.Context, id string) (api.MissionResume, error) {
	var out api.MissionResume

	return out, c.call(ctx, http.MethodGet, "/v1/missions/"+url.PathEscape(id)+"/resume", nil, &out)
}

// KnowledgeGraph queries the DuckDB / DuckPGQ Decision Knowledge Graph.
func (c *Client) KnowledgeGraph(ctx context.Context, q map[string]string) (api.KnowledgeGraphResponse, error) {
	p := "/v1/knowledge/graph"
	vals := url.Values{}

	for k, v := range q {
		if v != "" {
			vals.Set(k, v)
		}
	}

	if enc := vals.Encode(); enc != "" {
		p += "?" + enc
	}

	var out api.KnowledgeGraphResponse

	return out, c.call(ctx, http.MethodGet, p, nil, &out)
}

// KnowledgeEnrich triggers batch semantic tagging of decisions into the Knowledge Base.
func (c *Client) KnowledgeEnrich(ctx context.Context, req api.KnowledgeEnrichRequest) (api.KnowledgeEnrichResponse, error) {
	var out api.KnowledgeEnrichResponse

	return out, c.call(ctx, http.MethodPost, "/v1/knowledge/enrich", req, &out)
}

// InstallDuckPGQ explicitly installs and loads the DuckPGQ community extension.
func (c *Client) InstallDuckPGQ(ctx context.Context) (api.DuckPGQStatusResponse, error) {
	var out api.DuckPGQStatusResponse

	return out, c.call(ctx, http.MethodPost, "/v1/knowledge/duckpgq/install", struct{}{}, &out)
}

// GenerateBusinessReport builds a Business & Architecture Report with Mermaid before/after diagrams.
func (c *Client) GenerateBusinessReport(ctx context.Context, req api.BusinessReportRequest) (api.BusinessReport, error) {
	var out api.BusinessReport

	return out, c.call(ctx, http.MethodPost, "/v1/knowledge/report", req, &out)
}
