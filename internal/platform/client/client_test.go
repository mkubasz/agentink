package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/client"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

func TestWaitQuestion_UnblocksOnEventAndMapsDeadlineToWaitTimeout(t *testing.T) {
	t.Parallel()

	const qID = "01JBQ4P9V7G3ZK8XW2M5N6C7D8"

	var confirmed atomic.Bool

	broker := httpapi.NewSSEBroker()
	defer broker.Close()

	mux := http.NewServeMux()
	mux.Handle("GET /v1/events", broker)
	mux.HandleFunc("GET /v1/questions/{id}", func(w http.ResponseWriter, r *http.Request) {
		q := api.Question{QuestionID: r.PathValue("id"), Project: "agentink", Kind: "stamp", Title: "Ship?", Status: "asked"}
		if confirmed.Load() {
			q.Status = "confirmed"
			q.Words = "Approved"
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(q)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := client.NewHTTP(srv.URL, srv.Client())

	// 1. Timeout returns ErrWaitTimeout, never ErrUnreachable.
	tCtx, tCancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer tCancel()

	_, err := c.WaitQuestion(tCtx, qID)
	if !errors.Is(err, client.ErrWaitTimeout) || errors.Is(err, client.ErrUnreachable) {
		t.Fatalf("timeout err = %v, want ErrWaitTimeout (not ErrUnreachable)", err)
	}

	// 2. Live AnswerConfirmed event unblocks WaitQuestion and returns confirmed question.
	go func() {
		time.Sleep(40 * time.Millisecond)
		confirmed.Store(true)
		broker.Publish(api.EventStreamMessage{
			ID: "1", Type: "AnswerConfirmed", Project: "agentink", Subject: "question/" + qID, At: time.Now().UTC(),
		})
	}()

	wCtx, wCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer wCancel()

	got, err := c.WaitQuestion(wCtx, qID)
	if err != nil {
		t.Fatalf("WaitQuestion: %v", err)
	}

	if got.Status != "confirmed" || got.Words != "Approved" {
		t.Fatalf("got = %+v, want confirmed/Approved", got)
	}
}
