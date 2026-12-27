package provider_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/steward/domain/provider"
)

const (
	testClaudeCLIID      = "claude-cli"
	testRoleUser         = "user"
	testChunkTextDelta   = "text_delta"
	testToolListProjects = "list_projects"
	testOSWindows        = "windows"
)

func TestOpenAICompatProvider_StreamChatAndToolSalvage(t *testing.T) {
	t.Parallel()

	var gotAuth, gotPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning\":\"checking inbox\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Sprawdzam \"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"tc_1\",\"function\":{\"name\":\"list_inbox\",\"arguments\":\"{\\\"status\\\":\\\"pen\"}}]}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"ding\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	prov := provider.NewOpenAICompatProvider(provider.Config{
		ID:        "cloudflare",
		Kind:      api.ProviderKindOpenAI,
		BaseURL:   srv.URL + "/accounts/{account_id}/ai/v1",
		AccountID: "acct-42",
		APIKey:    "cf-token-1234",
		Model:     "@cf/google/gemma-4-26b-a4b-it",
	}, srv.Client())

	var chunks []api.StewardStreamChunk

	err := prov.StreamChat(context.Background(), provider.ChatRequest{
		SystemPrompt: "Be brief.",
		Messages:     []api.StewardMessage{{Role: testRoleUser, Content: "Co w inboxie?"}},
		Tools: []api.StewardToolSchema{{
			Name:        "list_inbox",
			Description: "List inbox",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"status":{"type":"string"}}}`),
		}},
	}, func(ch api.StewardStreamChunk) error {
		chunks = append(chunks, ch)

		return nil
	})
	if err != nil {
		t.Fatalf("StreamChat: %v", err)
	}

	if gotAuth != "Bearer cf-token-1234" || gotPath != "/accounts/acct-42/ai/v1/chat/completions" {
		t.Fatalf("unexpected request: auth=%q path=%q", gotAuth, gotPath)
	}

	assertOpenAIStreamChunks(t, chunks)
}

func assertOpenAIStreamChunks(t *testing.T, chunks []api.StewardStreamChunk) {
	t.Helper()

	seen := map[string]bool{}
	for _, ch := range chunks {
		seen[ch.Type] = true
		if ch.Type == "tool_use_end" && ch.ToolCall != nil &&
			ch.ToolCall.Name == "list_inbox" && string(ch.ToolCall.Arguments) == `{"status":"pending"}` {
			seen["tool_ok"] = true
		}
	}

	for _, key := range []string{"thinking_delta", testChunkTextDelta, "tool_ok", "done"} {
		if !seen[key] {
			t.Fatalf("missing expected stream chunk %q in %+v", key, chunks)
		}
	}
}

func TestOpenAICompatProvider_ReasoningEffortNormalizesAndRetriesOn400(t *testing.T) {
	t.Parallel()

	var attempts []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)

			return
		}

		attempts = append(attempts, body)

		if _, hasEffort := body["reasoning_effort"]; hasEffort {
			http.Error(w, `{"error":{"message":"Unsupported parameter: reasoning_effort"}}`, http.StatusBadRequest)

			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"OK\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	prov := provider.NewOpenAICompatProvider(provider.Config{
		ID:      "openai",
		Kind:    api.ProviderKindOpenAI,
		BaseURL: srv.URL,
		APIKey:  "sk-test-1234",
		Model:   "gpt-4.1-nano",
	}, srv.Client())

	var got strings.Builder

	err := prov.StreamChat(context.Background(), provider.ChatRequest{
		Effort:   "max",
		Messages: []api.StewardMessage{{Role: testRoleUser, Content: "hi"}},
	}, func(ch api.StewardStreamChunk) error {
		if ch.Type == testChunkTextDelta {
			got.WriteString(ch.Text)
		}

		return nil
	})
	if err != nil {
		t.Fatalf("StreamChat retry failed: %v", err)
	}

	if len(attempts) != 2 || attempts[0]["reasoning_effort"] != "high" {
		t.Fatalf("attempts = %+v, want 2 attempts with first reasoning_effort=high", attempts)
	}

	if _, stillHas := attempts[1]["reasoning_effort"]; stillHas {
		t.Fatalf("second attempt should omit reasoning_effort: %+v", attempts[1])
	}

	if got.String() != "OK" {
		t.Fatalf("got = %q, want OK", got.String())
	}
}
