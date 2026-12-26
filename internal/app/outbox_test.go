package app_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/outbox"
)

// The outbox is the hub's own bookkeeping: delivering an answer writes intent,
// attempt and completion events to the log, and none of them reaches the panel's
// event stream (ADR 0053). The delivery's own events still do.
func TestDelivery_OutboxEventsStayOffTheBrowserStream(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("unix-only fake rex binary test")
	}

	dir := t.TempDir()
	failFlag, _, fakeRex := writeFakeRexFixture(t, dir)
	_ = os.Remove(failFlag) // the fixture fails until the flag is gone

	a, err := app.New(config.Config{DataDir: filepath.Join(dir, "data"), RenderOff: true, RexBin: fakeRex}, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = a.Close() }()

	srv := httptest.NewServer(a.Handler())
	defer srv.Close()

	c := client.NewHTTP(srv.URL, srv.Client())
	ctx := context.Background()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: testProject, Path: testRepoPath}); err != nil {
		t.Fatal(err)
	}

	sse, cancel := subscribeAllSSE(t, srv)
	defer cancel()

	time.Sleep(40 * time.Millisecond)

	q := json.RawMessage(`{"kind":"decision","title":"Outbox?","agent":{"orchestrator":"rex","rex":{"block":"block:b-outbox-1"}},"options":[{"key":"A","label":"yes"},{"key":"B","label":"no"}]}`)

	ask, err := c.Ask(ctx, api.AskRequest{Project: testProject, Question: q})
	if err != nil {
		t.Fatal(err)
	}

	confirmRetryTestQuestion(t, a, ask.QuestionID)
	waitForDeliverySSE(t, sse, agentruntime.EventDelivered, "question/"+ask.QuestionID)

	// An outbox event published now would reach the stream before this marker.
	now := time.Now().UTC()
	for _, typ := range []string{outbox.EventIntent, outbox.EventAttempted, outbox.EventCompleted} {
		env := eventlog.Envelope{
			ID: eventlog.NewID(now), Type: typ, At: now, Project: testProject, Subject: "outbox/answer-delivery", Rev: 1,
			Data: json.RawMessage(`{"kind":"other","key":"k","target":"rex","intent_id":"x","outcome":"done"}`),
		}
		if err := a.Bus().Publish(ctx, env); err != nil {
			t.Fatal(err)
		}
	}

	marker := eventlog.Envelope{
		ID: eventlog.NewID(now), Type: agentruntime.EventDelivered, At: now, Project: testProject,
		Subject: "question/01JBQ4P9V7G3ZK8XW2M5NMARKR", Rev: 1, Data: json.RawMessage(`{"orchestrator":"rex","question_id":"01JBQ4P9V7G3ZK8XW2M5NMARKR"}`),
	}
	if err := a.Bus().Publish(ctx, marker); err != nil {
		t.Fatal(err)
	}

	deadline := time.After(10 * time.Second)

	for {
		select {
		case m := <-sse:
			if strings.HasPrefix(m.Type, outbox.TypePrefix) {
				t.Fatalf("outbox event %s reached the browser stream", m.Type)
			}

			if m.Subject == marker.Subject {
				return
			}
		case <-deadline:
			t.Fatal("marker event never arrived")
		}
	}
}
