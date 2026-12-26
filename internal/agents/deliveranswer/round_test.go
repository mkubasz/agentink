package deliveranswer_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/agents/deliveranswer"
	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

func TestDeliverAnswer_RoundGroupsByAgentRefSkipsNonRexAndHidesOwnerWords(t *testing.T) {
	t.Parallel()

	store, err := eventlog.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	b := bus.New(store, slog.New(slog.DiscardHandler))
	refs := runtime.NewRefs()

	b.Subscribe("agents.refs", func(_ context.Context, e eventlog.Envelope) error { return refs.Apply(e) })

	var (
		mu        sync.Mutex
		delivered []string
		rexCalls  [][]string
	)

	b.Subscribe("capture", func(_ context.Context, e eventlog.Envelope) error {
		if e.Type == runtime.EventDelivered {
			mu.Lock()

			delivered = append(delivered, e.Subject)

			mu.Unlock()
		}

		return nil
	})

	registerRef := func(qid, orch, block string) {
		t.Helper()

		agent := map[string]any{"orchestrator": orch}
		if orch == "rex" {
			agent["rex"] = map[string]string{"session": "s1", "block": block}
		}

		raw, _ := json.Marshal(map[string]any{"question": map[string]any{"agent": agent}})
		_ = refs.Apply(eventlog.Envelope{
			ID: eventlog.NewID(time.Now()), Type: runtime.EventAsked, At: time.Now(),
			Project: "agentink", Subject: "question/" + qid, Rev: 1, Data: raw,
		})
	}

	const (
		q1 = "01JBQ4P9V7G3ZK8XW2M5N6C7D1"
		q2 = "01JBQ4P9V7G3ZK8XW2M5N6C7D2"
		q3 = "01JBQ4P9V7G3ZK8XW2M5N6C7D3"
		q4 = "01JBQ4P9V7G3ZK8XW2M5N6C7D4"
	)

	registerRef(q1, "rex", "B1")
	registerRef(q2, "rex", "B1")
	registerRef(q3, "rex", "B2")
	registerRef(q4, "none", "")

	w := deliveranswer.New(deliveranswer.Options{
		Bus:  b,
		Refs: refs,
		Runner: func(_ context.Context, args ...string) error {
			mu.Lock()

			rexCalls = append(rexCalls, append([]string(nil), args...))

			mu.Unlock()

			return nil
		},
	})
	b.React("agents.deliveranswer", w.Handle, runtime.EventConfirmed, mission.EventBatchConfirmed)

	now := time.Now().UTC()

	// Individual batch-mode AnswerConfirmed events with SECRET_NOTE must NOT trigger wake-ups.
	for _, qid := range []string{q1, q2, q3, q4} {
		_ = b.Publish(context.Background(), eventlog.Envelope{
			ID: eventlog.NewID(now), Type: runtime.EventConfirmed, At: now, Project: "agentink",
			Subject: "question/" + qid, Rev: 1,
			Data: json.RawMessage(`{"words":"SECRET_NOTE","delivery_mode":"batch"}`),
		})
	}

	// Single AnswerBatchConfirmed must wake B1 once (q1+q2), B2 once (q3), skip q4 (non-rex),
	// carry zero SECRET_NOTE, and emit per-question AnswerDelivered for q1, q2, q3.
	batchData, _ := json.Marshal(map[string]any{
		"batch_id":     "01JBQ4PB2D6G0J3K4M5N6P7Q8R",
		"round_id":     "r1",
		"question_ids": []string{q1, q2, q3, q4},
	})
	_ = b.Publish(context.Background(), eventlog.Envelope{
		ID: eventlog.NewID(now), Type: mission.EventBatchConfirmed, At: now, Project: "agentink",
		Subject: "round/01JBQ4PB2D6G0J3K4M5N6P7Q8R", Rev: 1, Data: batchData,
	})

	w.Close()

	mu.Lock()
	defer mu.Unlock()

	// 2 distinct Rex AgentRefs -> 2 send + 2 send-key = 4 rex calls total.
	sendCount := 0

	for _, call := range rexCalls {
		joined := strings.Join(call, " ")
		if strings.Contains(joined, "SECRET_NOTE") {
			t.Fatalf("owner words leaked into rex prompt: %s", joined)
		}

		if len(call) > 0 && call[0] == "send" {
			sendCount++
		}
	}

	if sendCount != 2 {
		t.Fatalf("rex send count = %d, want 2 (1 for B1, 1 for B2); calls=%v", sendCount, rexCalls)
	}

	if len(delivered) != 3 {
		t.Fatalf("AnswerDelivered count = %d (%v), want 3 (q1, q2, q3; skipping non-rex q4)", len(delivered), delivered)
	}
}
