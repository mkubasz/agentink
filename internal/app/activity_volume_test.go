package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	agentsdomain "github.com/mkubasz/agentink/internal/agents/domain"
	"github.com/mkubasz/agentink/internal/app"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/config"
)

const missionProject = "g13"

// eventTypes lists the type of every envelope in every events.jsonl under dir.
func eventTypes(t *testing.T, dir string) []string {
	t.Helper()

	var types []string

	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "events.jsonl" {
			return err //nolint:wrapcheck // walking the test's own dir
		}

		b, _ := os.ReadFile(p) //nolint:gosec // the test's own data dir
		for line := range bytes.Lines(b) {
			var e struct{ Type string }
			if json.Unmarshal(line, &e) == nil {
				types = append(types, e.Type)
			}
		}

		return nil
	})

	return types
}

// sseTypes reads the main stream's event types until stop is closed.
type sseTypes struct {
	mu    sync.Mutex
	types []string
}

func (s *sseTypes) read(ctx context.Context, t *testing.T, url string, ready chan<- struct{}) {
	t.Helper()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url+"/v1/events", nil)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Errorf("sse: %v", err)
		close(ready)

		return
	}
	defer func() { _ = resp.Body.Close() }()

	close(ready)

	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if typ, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
			s.mu.Lock()
			s.types = append(s.types, typ)
			s.mu.Unlock()
		}
	}
}

func (s *sseTypes) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.types...)
}

// G13 (Must not 6): a thousand records grow the event log by their state
// changes alone, and the main stream carries those and a question as before.
func TestActivityStaysOutOfEventLogAndMainSSE(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	cfg := config.Config{DataDir: dataDir, RenderOff: true, RexBin: writeFakeRexAPI(t, t.TempDir()), EnableAgentLaunch: true, InkBin: "/opt/agentink-cli/bin/agentink-cli"}

	a, err := app.New(cfg, "test", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(a.Handler())

	t.Cleanup(func() { srv.Close(); _ = a.Close() })

	c := client.NewHTTP(srv.URL, srv.Client())
	ctx := t.Context()

	if _, err := c.RegisterProject(ctx, api.RegisterProjectRequest{Slug: missionProject, Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}

	m, err := c.LaunchMission(ctx, missionProject, api.LaunchMissionRequest{Prompt: "work", IdempotencyKey: "g13"})
	if err != nil {
		t.Fatal(err)
	}

	sse := &sseTypes{}
	ready := make(chan struct{})

	sseCtx, stop := context.WithCancel(ctx)
	defer stop()

	go sse.read(sseCtx, t, srv.URL, ready)

	<-ready

	before := len(eventTypes(t, dataDir))
	changes := postThousand(t, c, m.MissionID)

	added := eventTypes(t, dataDir)[before:]
	for _, typ := range added {
		if typ != agentsdomain.EventMissionStateChanged {
			t.Fatalf("an activity record put %s into the event log", typ)
		}
	}

	t.Logf("state changes: %d", changes)

	if len(added) != changes || changes == 0 {
		t.Fatalf("event log grew by %d, state changed %d times", len(added), changes)
	}

	if _, err := c.Ask(ctx, api.AskRequest{Project: missionProject, Question: json.RawMessage(`{"kind":"decision","title":"Ship?","options":[{"key":"A","label":"Yes"},{"key":"B","label":"No"}]}`)}); err != nil {
		t.Fatal(err)
	}

	assertMainStream(t, sse, changes)
}

// postThousand posts 250 turns of four records and returns how many times
// the decider says the mission's state changed.
func postThousand(t *testing.T, c *client.Client, missionID string) int {
	t.Helper()

	base := time.Now().UTC()
	kinds := []string{api.ActivityPrompt, api.ActivityToolStart, api.ActivityToolEnd, api.ActivityTurnEnd}
	state := agentsdomain.ActivityState{}
	changes := 0

	for i := range 1000 {
		rec := api.MissionActivity{MissionID: missionID, Agent: agentsdomain.AgentClaude, Kind: kinds[i%4], At: base.Add(time.Duration(i) * time.Millisecond), Text: &api.ClippedText{Text: strconv.Itoa(i)}}
		if rec.Kind == api.ActivityToolStart || rec.Kind == api.ActivityToolEnd {
			rec.Tool = "Bash"
		}

		if next, changed := agentsdomain.DecideActivityState(state, rec); changed {
			state, changes = next, changes+1
		}

		if err := c.PostActivity(t.Context(), rec); err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
	}

	return changes
}

func assertMainStream(t *testing.T, sse *sseTypes, changes int) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(strings.Join(sse.snapshot(), ","), "QuestionAsked") {
		time.Sleep(20 * time.Millisecond)
	}

	got := map[string]int{}
	for _, typ := range sse.snapshot() {
		got[typ]++
	}

	if got["QuestionAsked"] != 1 || got[agentsdomain.EventMissionStateChanged] != changes {
		t.Fatalf("main stream: %v, want QuestionAsked once and %d state changes", got, changes)
	}

	for typ := range got {
		if strings.Contains(strings.ToLower(typ), "activity") {
			t.Fatalf("activity on the main stream: %v", got)
		}
	}
}
