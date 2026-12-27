package hubclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const inboxJSON = `[
 {"question_id":"q-old","project":"alpha","kind":"choice","title":"Old","critical":false,"status":"pending","asked_at":"2026-12-20T10:00:00Z"},
 {"question_id":"q-new","project":"beta","kind":"text","title":"New","critical":false,"status":"pending","asked_at":"2026-12-24T10:00:00Z"},
 {"question_id":"q-crit","project":"alpha","kind":"choice","title":"Critical","critical":true,"status":"pending","asked_at":"2026-12-19T10:00:00Z"}
]`

func TestFetchInboxSortsCriticalThenNewest(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/inbox" {
			http.NotFound(w, r)
			return
		}

		_, _ = w.Write([]byte(inboxJSON))
	}))
	defer srv.Close()

	rows, err := FetchInbox(context.Background(), srv.Client(), srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, r := range rows {
		got = append(got, r.QuestionID)
	}

	if want := "q-crit,q-new,q-old"; strings.Join(got, ",") != want {
		t.Fatalf("order = %v, want %s", got, want)
	}
}

func TestFetchInboxReportsHubErrors(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	if _, err := FetchInbox(context.Background(), srv.Client(), srv.URL); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v, want it to name status 500", err)
	}
}

func TestFetchInboxHonoursCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := FetchInbox(ctx, http.DefaultClient, "http://127.0.0.1:1/"); err == nil {
		t.Fatal("expected an error from a cancelled context")
	}
}

func TestInboxSummaryAndLine(t *testing.T) {
	t.Parallel()

	rows := []InboxRow{
		{QuestionID: "a", Project: "alpha", Title: "Pick one", Kind: "choice", Critical: true, AskedAt: time.Date(2026, 12, 24, 9, 5, 0, 0, time.UTC)},
		{QuestionID: "b", Project: "beta", Title: "Why", Kind: "text"},
	}
	if got, want := InboxSummary(rows, nil), "2 open · 1 critical"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}

	if got := InboxSummary(nil, nil); got != "Inbox is empty" {
		t.Fatalf("empty summary = %q", got)
	}

	if got := InboxSummary(nil, context.DeadlineExceeded); !strings.HasPrefix(got, "Hub unreachable") {
		t.Fatalf("error summary = %q", got)
	}

	if got, want := rows[0].Line(), "● alpha · Pick one"; got != want {
		t.Fatalf("critical line = %q, want %q", got, want)
	}

	if got, want := rows[1].Line(), "beta · Why"; got != want {
		t.Fatalf("line = %q, want %q", got, want)
	}
}

func TestPollInboxPublishesUntilCancelled(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(inboxJSON))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan int, 1)
	done := make(chan struct{})

	go func() {
		PollInbox(ctx, srv.Client(), srv.URL, func(r []InboxRow, err error) {
			if err != nil {
				t.Errorf("publish err: %v", err)
			}

			select {
			case got <- len(r):
			default:
			}
		})
		close(done)
	}()

	if n := <-got; n != 3 {
		t.Fatalf("published %d rows, want 3", n)
	}

	cancel()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("PollInbox did not stop after cancel")
	}
}
