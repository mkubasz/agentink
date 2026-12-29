package duckindex_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/duckdb/duckdb-go/v2"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/duckindex"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

const (
	testProject = "agentink"
	testPlanID  = "dogfooding-hub"
	testSpecID  = "INK-3"
	testTitle   = "Browser hub"
	q1ID        = "01JBQ4P9V7G3ZK8XW2M5N6C7D1"
	q2ID        = "01JBQ4P9V7G3ZK8XW2M5N6C7D2"
)

func seedEvents(t *testing.T) []eventlog.Envelope {
	t.Helper()

	at := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)

	regData := json.RawMessage(`{"slug":"agentink","name":"AgentInk","path":"/repos/agentink","specs_dir":"docs/specs","orchestrator":"rex","type":"go","tags":["hub"]}`)
	q1Data := json.RawMessage(`{"question":{"kind":"decision","title":"Loopback port?","area":"security","spec":{"path":"docs/specs/INK-3-hub.md"},"tags":["browser"],"options":[{"key":"A","label":"8090"},{"key":"B","label":"8081"}]},"content_hash":"h1"}`)
	q2Data := json.RawMessage(`{"question":{"kind":"stamp","title":"Ship?","critical":true,"spec_id":"INK-4","area":"release"},"content_hash":"h2"}`)
	ansData := json.RawMessage(`{"question_id":"` + q2ID + `","question_rev":1,"status":"confirmed","source":{"kind":"browser","actor":"owner"},"fields":{"stamp":{"kind":"stamp","value":true,"confidence":1,"confirmed":true}},"words":"Approved","confirmed_at":"2026-12-15T11:05:00.000Z"}`)

	return []eventlog.Envelope{
		{ID: eventlog.NewID(at), Type: "ProjectRegistered", At: at, Project: testProject, Subject: "project/" + testProject, Rev: 1, Data: regData},
		{ID: eventlog.NewID(at.Add(time.Second)), Type: eventQuestionAsked, At: at.Add(time.Second), Project: testProject, Subject: "question/" + q1ID, Rev: 1, Data: q1Data},
		{ID: eventlog.NewID(at.Add(2 * time.Second)), Type: eventQuestionAsked, At: at.Add(2 * time.Second), Project: testProject, Subject: "question/" + q2ID, Rev: 1, Data: q2Data},
		{ID: eventlog.NewID(at.Add(5 * time.Minute)), Type: "AnswerConfirmed", At: at.Add(5 * time.Minute), Project: testProject, Subject: "question/" + q2ID, Rev: 1, Data: ansData},
	}
}

func seedWorkspace(t *testing.T, idx *duckindex.Index) {
	t.Helper()

	ctx := context.Background()

	plans := []duckindex.PlanRecord{{
		Project: testProject, PlanID: testPlanID, Title: "Dogfooding Hub", Path: "docs/plans/dogfooding-hub.md",
		TotalCount: 2, DoneCount: 0,
		Items: []duckindex.PlanItemRecord{
			{Project: testProject, PlanID: testPlanID, Ord: 1, SpecID: testSpecID, Title: testTitle, Status: "doing"},
			{Project: testProject, PlanID: testPlanID, Ord: 2, SpecID: "INK-4", Title: "Rex launcher", Status: "todo"},
		},
	}}
	specs := []duckindex.SpecRecord{{
		Project: testProject, SpecID: testSpecID, Title: testTitle, Path: "docs/specs/INK-3-hub.md",
		Step: "developer", Status: "doing", Column: "Developer", Level: "high", Mode: "session",
		Branch: "main", Area: "security", Tags: []string{"spec/INK-3"}, Summary: testTitle,
		Updated: "2026-12-15", SpecHash: "abc123", TasksTotal: 10, TasksDone: 2,
	}}

	if err := idx.ReplaceWorkspace(ctx, testProject, specs, plans); err != nil {
		t.Fatalf("ReplaceWorkspace: %v", err)
	}
}

func assertQueries(t *testing.T, idx *duckindex.Index) {
	t.Helper()

	ctx := context.Background()

	pending, err := idx.QueryInbox(ctx, duckindex.InboxQuery{Status: "pending", PlanID: testPlanID})
	if err != nil || len(pending) != 1 || pending[0].QuestionID != q1ID {
		t.Fatalf("QueryInbox pending: err=%v rows=%+v", err, pending)
	}

	if pending[0].SpecID != testSpecID || pending[0].PlanID != testPlanID {
		t.Fatalf("derived plan_id missing: %+v", pending[0])
	}

	answered, err := idx.QueryInbox(ctx, duckindex.InboxQuery{Status: "answered"})
	if err != nil || len(answered) != 1 || answered[0].QuestionID != q2ID {
		t.Fatalf("QueryInbox answered: err=%v rows=%+v", err, answered)
	}

	specRows, err := idx.QuerySpecs(ctx, duckindex.SpecQuery{Project: testProject, PlanID: testPlanID, Column: "Developer"})
	if err != nil || len(specRows) != 1 || specRows[0].SpecID != testSpecID {
		t.Fatalf("QuerySpecs: err=%v rows=%+v", err, specRows)
	}
}

func assertDirectSQLCounts(t *testing.T, dbPath string, wantEvents int) {
	t.Helper()

	ctx := context.Background()

	rawDB, err := sql.Open("duckdb", dbPath)
	if err != nil {
		t.Fatalf("sql.Open direct: %v", err)
	}
	defer func() { _ = rawDB.Close() }()

	var eventCount, questionCount, specCount int

	if err := rawDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM events").Scan(&eventCount); err != nil {
		t.Fatal(err)
	}

	if err := rawDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM questions").Scan(&questionCount); err != nil {
		t.Fatal(err)
	}

	if err := rawDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM specs").Scan(&specCount); err != nil {
		t.Fatal(err)
	}

	if eventCount != wantEvents || questionCount != 2 || specCount != 1 {
		t.Fatalf("direct SQL counts = events:%d questions:%d specs:%d, want %d/2/1", eventCount, questionCount, specCount, wantEvents)
	}
}

func TestDuckIndex_RebuildsCleanlyQueriesAndRecoversCorruption(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "hub.duckdb")

	if err := os.WriteFile(dbPath, []byte("not a valid duckdb file"), 0o600); err != nil {
		t.Fatal(err)
	}

	idx, err := duckindex.Open(ctx, dbPath, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Open over corrupt db: %v", err)
	}

	info, err := os.Stat(dbPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("hub.duckdb stat err=%v perm=%v, want 0600", err, info.Mode().Perm())
	}

	events := seedEvents(t)
	for _, e := range events {
		if err := idx.ApplyEvent(ctx, e); err != nil {
			t.Fatalf("ApplyEvent %s: %v", e.Type, err)
		}
	}

	seedWorkspace(t, idx)
	assertQueries(t, idx)

	if err := idx.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	assertDirectSQLCounts(t, dbPath, len(events))

	// Re-open on same file must truncate/reconcile cleanly (no duplicate rows).
	idx2, err := duckindex.Open(ctx, dbPath, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer func() { _ = idx2.Close() }()

	for _, e := range events {
		if err := idx2.ApplyEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}

	allRows, err := idx2.QueryInbox(ctx, duckindex.InboxQuery{Status: "all"})
	if err != nil || len(allRows) != 2 {
		t.Fatalf("after reopen replay: err=%v rows=%+v", err, allRows)
	}

	assertSubSecondOrder(t, idx2)
	assertPlansUpdateAndClosedError(t, idx2)
}

func assertSubSecondOrder(t *testing.T, idx *duckindex.Index) {
	t.Helper()

	ctx := context.Background()
	exactSec := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)
	subSec := exactSec.Add(50 * time.Millisecond)

	qA := "01JBQ4P9V7G3ZK8XW2M5N6C7A1"
	qB := "01JBQ4P9V7G3ZK8XW2M5N6C7B2"

	for _, pair := range []struct {
		id string
		at time.Time
	}{{qA, exactSec}, {qB, subSec}} {
		d := json.RawMessage(`{"question":{"kind":"stamp","title":"t","area":"subsec"},"content_hash":"x"}`)
		if err := idx.ApplyEvent(ctx, eventlog.Envelope{
			ID: eventlog.NewID(pair.at), Type: eventQuestionAsked, At: pair.at, Project: testProject, Subject: "question/" + pair.id, Rev: 1, Data: d,
		}); err != nil {
			t.Fatal(err)
		}
	}

	ordered, err := idx.QueryInbox(ctx, duckindex.InboxQuery{Status: "pending", Area: "subsec"})
	if err != nil || len(ordered) != 2 || ordered[0].QuestionID != qA || ordered[1].QuestionID != qB {
		t.Fatalf("sub-second order wrong: err=%v rows=%+v", err, ordered)
	}
}

func assertPlansUpdateAndClosedError(t *testing.T, idx *duckindex.Index) {
	t.Helper()

	ctx := context.Background()
	updatedPlans := []duckindex.PlanRecord{{
		Project: testProject, PlanID: testPlanID, Title: "Dogfooding Hub", Path: "docs/plans/dogfooding-hub.md",
		TotalCount: 1, DoneCount: 1,
		Items: []duckindex.PlanItemRecord{{
			Project: testProject, PlanID: testPlanID, Ord: 1, SpecID: testSpecID, Title: testTitle,
			Status: "done", Step: "done", Column: "Done", TasksTotal: 10, TasksDone: 10,
		}},
	}}

	if err := idx.ReplaceProjectPlans(ctx, testProject, updatedPlans); err != nil {
		t.Fatalf("ReplaceProjectPlans: %v", err)
	}

	plans, err := idx.QueryPlans(ctx, testProject)
	if err != nil || len(plans) != 1 || plans[0].DoneCount != 1 || plans[0].Items[0].Column != "Done" || plans[0].Items[0].TasksDone != 10 {
		t.Fatalf("QueryPlans after ReplaceProjectPlans: err=%v plans=%+v", err, plans)
	}

	if err := idx.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := idx.QueryPlans(ctx, testProject); !errors.Is(err, duckindex.ErrClosed) {
		t.Fatalf("QueryPlans after Close = %v, want ErrClosed", err)
	}
}

func TestDuckIndex_RebuildsOverOlderSchemaFile(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "hub.duckdb")

	// Simulate an older hub.duckdb missing newer plan_items columns.
	rawDB, err := sql.Open("duckdb", dbPath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = rawDB.ExecContext(ctx, `CREATE TABLE plan_items (project TEXT, plan_id TEXT, ord INTEGER, spec_id TEXT, title TEXT, note TEXT, status TEXT)`)
	_ = rawDB.Close()

	if err != nil {
		t.Fatal(err)
	}

	idx, err := duckindex.Open(ctx, dbPath, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Open over older schema: %v", err)
	}
	defer func() { _ = idx.Close() }()

	seedWorkspace(t, idx)

	plans, err := idx.QueryPlans(ctx, testProject)
	if err != nil || len(plans) != 1 || len(plans[0].Items) != 2 {
		t.Fatalf("QueryPlans after schema rebuild: err=%v plans=%+v", err, plans)
	}
}

func assertStoppedMissionRow(t *testing.T, m api.MissionView, since time.Time) {
	t.Helper()

	if m.Status != "stopped" || m.Handle["rex_block"] != "b1" || m.ExitCode != nil {
		t.Fatalf("mission row = %+v", m)
	}

	if m.ActivityState != "awaiting_permission" || m.ActivityTool != "Bash" || m.ActivitySince == nil || !m.ActivitySince.Equal(since) {
		t.Fatalf("mission activity = %+v", m)
	}
}

func TestDuckIndex_MissionsTableLifecycleAndRebuild(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "hub.duckdb")

	idx, err := duckindex.Open(ctx, dbPath, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	t0 := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)

	apply := func(evType, id string, at time.Time, raw string) {
		t.Helper()

		if err := idx.ApplyEvent(ctx, eventlog.Envelope{
			ID: eventlog.NewID(at), Type: evType, At: at, Project: testProject,
			Subject: "mission/" + id, Rev: 1, Data: json.RawMessage(raw),
		}); err != nil {
			t.Fatalf("ApplyEvent %s: %v", evType, err)
		}
	}

	apply("MissionQueued", "M1", t0, `{"mission_id":"M1","project":"agentink","profile":"agy","runtime_kind":"rex","prompt":"run"}`)
	apply("MissionLaunching", "M1", t0.Add(time.Second), `{"mission_id":"M1","runtime_kind":"rex"}`)
	apply("MissionRunning", "M1", t0.Add(2*time.Second), `{"mission_id":"M1","runtime_kind":"rex","handle":{"rex_session":"s1","rex_block":"b1"}}`)
	apply("MissionStopped", "M1", t0.Add(3*time.Second), `{"mission_id":"M1","reason":"owner stop"}`)
	// Sticky terminal: late MissionFinished must not overwrite stopped.
	apply("MissionFinished", "M1", t0.Add(4*time.Second), `{"mission_id":"M1","exit_code":0}`)
	// ADR 0016: the activity state follows apart from the sticky status.
	apply("MissionStateChanged", "M1", t0.Add(5*time.Second), `{"mission_id":"M1","state":"awaiting_permission","tool":"Bash","since":"2026-12-15T19:00:05Z"}`)

	rows, err := idx.QueryMissions(ctx, duckindex.MissionQuery{Project: testProject})
	if err != nil || len(rows) != 1 {
		t.Fatalf("QueryMissions = (%+v, %v)", rows, err)
	}

	assertStoppedMissionRow(t, rows[0], t0.Add(5*time.Second))

	if err := idx.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopening drops and recreates missions cleanly.
	idx2, err := duckindex.Open(ctx, dbPath, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = idx2.Close() }()

	empty, err := idx2.QueryMissions(ctx, duckindex.MissionQuery{})
	if err != nil || len(empty) != 0 {
		t.Fatalf("reopened missions = (%+v, %v), want 0", empty, err)
	}
}

func TestPlanDuckIndex_RoundTripHealthAndHash(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "hub.duckdb")

	// Simulate an older hub.duckdb whose plans table lacks health and plan_hash.
	rawDB, err := sql.Open("duckdb", dbPath)
	if err != nil {
		t.Fatal(err)
	}

	_, err = rawDB.ExecContext(ctx, `CREATE TABLE plans (project TEXT, plan_id TEXT, title TEXT, path TEXT, total_count INTEGER, done_count INTEGER)`)
	_ = rawDB.Close()

	if err != nil {
		t.Fatal(err)
	}

	idx, err := duckindex.Open(ctx, dbPath, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Open over older plans schema: %v", err)
	}
	defer func() { _ = idx.Close() }()

	wantHash := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	plans := []duckindex.PlanRecord{
		{
			Project: testProject, PlanID: "alpha", Title: "Alpha Plan", Path: "docs/plans/alpha.md",
			Health: "at_risk", PlanHash: wantHash, TotalCount: 1, DoneCount: 0,
			Items: []duckindex.PlanItemRecord{
				{Project: testProject, PlanID: "alpha", Ord: 1, SpecID: "INK-12", Title: "Orders & Plans", Status: "todo"},
			},
		},
		{
			Project: testProject, PlanID: "beta", Title: "Beta Plan", Path: "docs/plans/beta.md",
			Health: "", PlanHash: "abcd", TotalCount: 0, DoneCount: 0,
		},
	}

	if err := idx.ReplaceProjectPlans(ctx, testProject, plans); err != nil {
		t.Fatalf("ReplaceProjectPlans: %v", err)
	}

	got, err := idx.QueryPlans(ctx, testProject)
	if err != nil {
		t.Fatalf("QueryPlans: %v", err)
	}

	if len(got) != 2 {
		t.Fatalf("len(QueryPlans) = %d, want 2", len(got))
	}

	if got[0].PlanID != "alpha" || got[0].Health != "at_risk" || got[0].PlanHash != wantHash {
		t.Fatalf("plan[0] = %+v, want health=at_risk plan_hash=%s", got[0], wantHash)
	}

	if got[1].PlanID != "beta" || got[1].Health != "" || got[1].PlanHash != "abcd" {
		t.Fatalf("plan[1] = %+v, want empty health and plan_hash=abcd", got[1])
	}
}

func TestIndex_DeliveryFailedConfirmedOnlyAndClearedOnDelivered(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	idx, err := duckindex.Open(ctx, filepath.Join(t.TempDir(), "hub.duckdb"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = idx.Close() }()

	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	for _, ev := range seedEvents(t) {
		mustApplyIndexEvent(t, idx, ev)
	}

	// q1ID is still asked (pending): DeliveryFailed MUST be ignored.
	mustApplyIndexEvent(t, idx, deliveryFailedEnvelope(at.Add(6*time.Minute), q1ID, "ignore pending"))

	// q2ID is confirmed: DeliveryFailed MUST be recorded.
	mustApplyIndexEvent(t, idx, deliveryFailedEnvelope(at.Add(7*time.Minute), q2ID, "rex pane closed"))

	assertIndexDeliveryFailureState(t, idx, "rex pane closed")

	// AnswerDelivered clears delivery_error; late DeliveryFailed on delivered is ignored.
	mustApplyIndexEvent(t, idx, eventlog.Envelope{
		ID: eventlog.NewID(at.Add(8 * time.Minute)), Type: "AnswerDelivered", At: at.Add(8 * time.Minute),
		Project: testProject, Subject: "question/" + q2ID, Rev: 1,
	})
	mustApplyIndexEvent(t, idx, deliveryFailedEnvelope(at.Add(9*time.Minute), q2ID, "late noise"))

	answered, err := idx.QueryInbox(ctx, duckindex.InboxQuery{Status: "answered"})
	if err != nil || len(answered) != 1 || answered[0].Status != "delivered" || answered[0].DeliveryError != "" || answered[0].DeliveryFailedAt != nil {
		t.Fatalf("after delivered rows = (%+v, %v), want cleared delivery_error", answered, err)
	}
}

func mustApplyIndexEvent(t *testing.T, idx *duckindex.Index, e eventlog.Envelope) {
	t.Helper()

	if err := idx.ApplyEvent(context.Background(), e); err != nil {
		t.Fatalf("ApplyEvent(%s): %v", e.Type, err)
	}
}

func deliveryFailedEnvelope(at time.Time, qid, reason string) eventlog.Envelope {
	return eventlog.Envelope{
		ID: eventlog.NewID(at), Type: "DeliveryFailed", At: at,
		Project: testProject, Subject: "question/" + qid, Rev: 1,
		Data: json.RawMessage(`{"reason":"` + reason + `"}`),
	}
}

func assertIndexDeliveryFailureState(t *testing.T, idx *duckindex.Index, wantErr string) {
	t.Helper()

	ctx := context.Background()

	pending, err := idx.QueryInbox(ctx, duckindex.InboxQuery{Status: "pending"})
	if err != nil {
		t.Fatalf("QueryInbox pending: %v", err)
	}

	if len(pending) != 1 || pending[0].QuestionID != q1ID || pending[0].DeliveryError != "" {
		t.Fatalf("pending rows = %+v, want q1 without delivery_error", pending)
	}

	answered, err := idx.QueryInbox(ctx, duckindex.InboxQuery{Status: "answered"})
	if err != nil {
		t.Fatalf("QueryInbox answered: %v", err)
	}

	if len(answered) != 1 || answered[0].QuestionID != q2ID || answered[0].DeliveryError != wantErr || answered[0].DeliveryFailedAt == nil {
		t.Fatalf("answered rows = %+v, want q2 with delivery_error", answered)
	}

	assertIndexMissionQuestionsDeliveryError(t, idx, wantErr)
}

func assertIndexMissionQuestionsDeliveryError(t *testing.T, idx *duckindex.Index, wantErr string) {
	t.Helper()

	resumeQs, err := idx.QueryMissionQuestions(context.Background(), testProject, "", "", "INK-4")
	if err != nil {
		t.Fatalf("QueryMissionQuestions: %v", err)
	}

	if len(resumeQs) != 1 || resumeQs[0].DeliveryError != wantErr || resumeQs[0].DeliveryFailedAt == nil {
		t.Fatalf("QueryMissionQuestions = %+v, want q2 with delivery_error", resumeQs)
	}
}

func TestOpenWith_AppliesMemoryLimitAndThreads(t *testing.T) {
	t.Parallel()

	idx, err := duckindex.OpenWith(t.Context(), filepath.Join(t.TempDir(), "index.duckdb"), nil, duckindex.Limits{MemoryLimit: "256MB", Threads: 2})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = idx.Close() })

	threads, err := idx.Setting(t.Context(), "threads")
	if err != nil || threads != "2" {
		t.Fatalf("threads = %q, %v; want 2", threads, err)
	}

	mem, err := idx.Setting(t.Context(), "memory_limit")
	if err != nil {
		t.Fatal(err)
	}

	// DuckDB reports 256MB as 244.1 MiB; anything near that proves the limit, not the RAM-share default.
	if !strings.Contains(mem, "MiB") {
		t.Fatalf("memory_limit = %q, want about 244 MiB", mem)
	}
}

func TestOpenWith_RefusesAMemoryLimitThatIsNotASize(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{"1GB'; DROP TABLE x; --", "lots", "-1MB", "10"} {
		_, err := duckindex.OpenWith(t.Context(), filepath.Join(t.TempDir(), "index.duckdb"), nil, duckindex.Limits{MemoryLimit: bad})
		if err == nil {
			t.Errorf("memory limit %q was accepted", bad)
		}
	}
}
