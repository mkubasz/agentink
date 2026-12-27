package hubclient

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

// InboxRow is the part of agentinkd's GET /v1/inbox row that the native inbox shows.
// The shell is a separate module, so it keeps its own copy of the few fields it reads.
type InboxRow struct {
	QuestionID string    `json:"question_id"`
	Project    string    `json:"project"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	Critical   bool      `json:"critical"`
	Status     string    `json:"status"`
	AskedAt    time.Time `json:"asked_at"`
}

// Line is the one-line label of a row; a critical question is marked.
func (r InboxRow) Line() string {
	label := r.Project + " · " + r.Title
	if r.Critical {
		return "● " + label
	}

	return label
}

const inboxBodyLimit = 4 << 20

// FetchInbox reads the open questions from the hub at base (the panel URL) and
// returns them critical first, then newest first.
// InboxRefresh is the polling period of PollInbox; inboxFetchLimit bounds one fetch.
const (
	InboxRefresh    = 5 * time.Second
	inboxFetchLimit = 4 * time.Second
)

// FetchInbox reads the inbox, critical questions first and then newest first.
func FetchInbox(ctx context.Context, client *http.Client, base string) ([]InboxRow, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/v1/inbox", nil)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hub answered %d for /v1/inbox", resp.StatusCode)
	}

	var rows []InboxRow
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

// InboxSummary is the header line above the list.
func InboxSummary(rows []InboxRow, err error) string {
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

// PollInbox fetches the inbox now and then every InboxRefresh, handing each result to
// publish, until ctx ends.
func PollInbox(ctx context.Context, client *http.Client, base string, publish func([]InboxRow, error)) {
	tick := time.NewTicker(InboxRefresh)
	defer tick.Stop()

	for {
		fetchCtx, cancel := context.WithTimeout(ctx, inboxFetchLimit)
		r, err := FetchInbox(fetchCtx, client, base)

		cancel()

		if ctx.Err() != nil {
			return
		}

		publish(r, err)

		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
