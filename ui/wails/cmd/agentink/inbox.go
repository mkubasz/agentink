package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// inboxRow is the part of agentinkd's GET /v1/inbox row that the native inbox shows.
// The shell is a separate module, so it keeps its own copy of the few fields it reads.
type inboxRow struct {
	QuestionID string    `json:"question_id"`
	Project    string    `json:"project"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	Critical   bool      `json:"critical"`
	Status     string    `json:"status"`
	AskedAt    time.Time `json:"asked_at"`
}

// line is the one-line label of a row; a critical question is marked.
func (r inboxRow) line() string {
	label := r.Project + " · " + r.Title
	if r.Critical {
		return "● " + label
	}
	return label
}

const inboxBodyLimit = 4 << 20

// fetchInbox reads the open questions from the hub at base (the panel URL) and
// returns them critical first, then newest first.
func fetchInbox(ctx context.Context, client *http.Client, base string) ([]inboxRow, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/v1/inbox", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hub answered %d for /v1/inbox", resp.StatusCode)
	}
	var rows []inboxRow
	if err := json.NewDecoder(io.LimitReader(resp.Body, inboxBodyLimit)).Decode(&rows); err != nil {
		return nil, fmt.Errorf("read /v1/inbox: %w", err)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Critical != rows[j].Critical {
			return rows[i].Critical
		}
		return rows[i].AskedAt.After(rows[j].AskedAt)
	})
	return rows, nil
}

// inboxSummary is the header line above the list.
func inboxSummary(rows []inboxRow, err error) string {
	switch {
	case err != nil:
		return "Hub unreachable: " + err.Error()
	case len(rows) == 0:
		return "Inbox is empty"
	}
	critical := 0
	for _, r := range rows {
		if r.Critical {
			critical++
		}
	}
	return fmt.Sprintf("%d open · %d critical", len(rows), critical)
}
