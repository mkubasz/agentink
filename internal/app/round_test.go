package app_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
)

func TestApp_RoundBatchConfirmTriggersSingleWakeUpAndNeverLeaksWords(t *testing.T) {
	t.Parallel()

	logFile := filepath.Join(t.TempDir(), "rex-calls.log")
	fakeRex := filepath.Join(t.TempDir(), "fake-rex")
	script := "#!/bin/sh\necho \"$*\" >> " + logFile + "\nexit 0\n"

	if err := os.WriteFile(fakeRex, []byte(script), 0o700); err != nil { //nolint:gosec // test executable stub
		t.Fatal(err)
	}

	a, err := app.New(config.Config{
		DataDir:   t.TempDir(),
		RenderOff: true,
		RexBin:    fakeRex,
	}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}

	srv := httptest.NewServer(a.Handler())
	defer srv.Close()

	c := client.NewHTTP(srv.URL, srv.Client())
	ctx := context.Background()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: "roundproj", Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}

	ask := func(title string) string {
		t.Helper()

		q := json.RawMessage(`{"kind":"decision","title":"` + title + `","round_id":"ink4-r1","options":[{"key":"A","label":"Yes"},{"key":"B","label":"No"}],"agent":{"orchestrator":"rex","rex":{"session":"s1","block":"b1"}}}`)

		res, err := c.Ask(ctx, api.AskRequest{Project: "roundproj", Question: q})
		if err != nil {
			t.Fatalf("Ask %s: %v", title, err)
		}

		return res.QuestionID
	}

	q1 := ask("First round Q")
	q2 := ask("Second round Q")

	resp, err := c.ConfirmBatch(ctx, api.ConfirmBatchRequest{
		RoundID: "ink4-r1",
		Answers: []api.ConfirmBatchItem{
			{QuestionID: q1, QuestionRev: 1, Words: "TOP_SECRET_ALPHA"},
			{QuestionID: q2, QuestionRev: 1, Words: "TOP_SECRET_BETA"},
		},
	})
	if err != nil || len(resp.Confirmed) != 2 {
		t.Fatalf("ConfirmBatch = (%+v, %v)", resp, err)
	}

	// Wait briefly for async deliveranswer worker, then close cleanly so all deliveries flush.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got1, _ := c.Question(ctx, q1)
		got2, _ := c.Question(ctx, q2)

		if got1.Status == "delivered" && got2.Status == "delivered" {
			break
		}

		time.Sleep(15 * time.Millisecond)
	}

	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	assertSingleRexWakeUpWithoutLeak(t, logFile)
}

func assertSingleRexWakeUpWithoutLeak(t *testing.T, logFile string) {
	t.Helper()

	raw, err := os.ReadFile(logFile) //nolint:gosec // test temp log file
	if err != nil {
		t.Fatalf("read rex log: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	sendLines := 0

	for _, ln := range lines {
		if strings.Contains(ln, "TOP_SECRET") {
			t.Fatalf("owner words leaked into rex call: %s", ln)
		}

		if strings.HasPrefix(ln, "send ") {
			sendLines++
		}
	}

	if sendLines != 1 {
		t.Fatalf("expected exactly 1 rex send wake-up for 2 questions in same block, got %d:\n%s", sendLines, string(raw))
	}
}
