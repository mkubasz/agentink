package session_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/session"
)

func TestProject_GoldenTable(t *testing.T) {
	t.Parallel()

	q := qid("golden")
	env := func(typ, subject string, rev int) eventlog.Envelope {
		return eventlog.Envelope{
			ID: eventlog.NewID(time.Now()), Type: typ, At: time.Now(), Project: "shop", Subject: subject, Rev: rev,
			Data: json.RawMessage(`{"words":"secret","body":"secret"}`),
		}
	}

	tests := []struct {
		name     string
		kind     string
		env      eventlog.Envelope
		wantName string
		wantKey  string
	}{
		{"asked for a client", kindClient, env("QuestionAsked", "question/"+q, 2), "question_asked", "question_asked/" + q + "/2"},
		{"confirmed for a client", kindClient, env("AnswerConfirmed", "question/"+q, 1), "answer_recorded", "answer_recorded/" + q + "/1"},
		{"asked for a reader", "reader", env("QuestionAsked", "question/"+q, 1), "", ""},
		{"a mission event", kindClient, env("MissionStarted", "mission/x", 1), "", ""},
		{"a batch", kindClient, env("AnswerBatchConfirmed", "question/"+q, 1), "", ""},
		{"an unknown type", kindClient, env("Whatever", "question/"+q, 1), "", ""},
		{"a subject that is not a question", kindClient, env("QuestionAsked", "mission/"+q, 1), "", ""},
		{"a bad question id", kindClient, env("QuestionAsked", "question/not-a-ulid", 1), "", ""},
		{"revision zero", kindClient, env("QuestionAsked", "question/"+q, 0), "", ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			p, ok := session.Project(tc.kind, tc.env)
			if (tc.wantName != "") != ok {
				t.Fatalf("ok = %v, projection = %+v", ok, p)
			}

			if ok && (p.Name != tc.wantName || p.Key != tc.wantKey || p.QuestionID != q || !slices.Equal(p.Audience, []string{kindClient})) {
				t.Fatalf("projection = %+v", p)
			}
		})
	}
}

func TestFeedTypes_AreExactlyTheAllowList(t *testing.T) {
	t.Parallel()

	if got := session.FeedTypes(); !slices.Equal(got, []string{"AnswerConfirmed", "QuestionAsked"}) {
		t.Fatalf("FeedTypes = %v: adding a type is an owner decision (Clarify), update the spec table with it", got)
	}
}
