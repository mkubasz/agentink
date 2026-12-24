package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The shape is GET /v1/questions/{id} of internal/platform/api/types.go: the asked
// question (body, options) sits under "question".
const decisionJSON = `{"question_id":"01Q","project":"p","rev":3,"kind":"decision","title":"Ship it?","critical":false,"status":"asked",
"question":{"kind":"decision","title":"Ship it?","body":"The **release** is ready.","options":[
{"key":"A","label":"Ship","recommended":true,"why":"tests pass"},{"key":"B","label":"Wait"}]}}`

func TestFetchQuestionReadsBodyAndOptionsUnderQuestion(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/questions/01Q" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, decisionJSON)
	}))
	defer srv.Close()

	d, err := fetchQuestion(context.Background(), srv.Client(), srv.URL+"/", "01Q")
	if err != nil {
		t.Fatal(err)
	}
	if d.Rev != 3 || d.Body != "The **release** is ready." || len(d.Options) != 2 || d.Options[0].Key != "A" || !d.Options[0].Recommended {
		t.Fatalf("detail = %+v", d)
	}
}

func TestFetchQuestionReportsHubStatus(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := fetchQuestion(context.Background(), srv.Client(), srv.URL, "x"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v", err)
	}
}

func TestAnswerableOnlyOpenNonCriticalDecisions(t *testing.T) {
	t.Parallel()
	two := []questionOption{{Key: "A", Label: "a"}, {Key: "B", Label: "b"}}
	cases := []struct {
		name string
		d    questionDetail
		ok   bool
	}{
		{"decision", questionDetail{Kind: "decision", Status: "asked", Options: two}, true},
		{"critical needs the stamp zone", questionDetail{Kind: "decision", Status: "asked", Critical: true, Options: two}, false},
		{"critique has no options", questionDetail{Kind: "critique", Status: "asked"}, false},
		{"published is still open", questionDetail{Kind: "decision", Status: "published", Options: two}, true},
		{"withdrawn", questionDetail{Kind: "decision", Status: "withdrawn", Options: two}, false},
		{"already confirmed", questionDetail{Kind: "decision", Status: "confirmed", Options: two}, false},
		{"one option only", questionDetail{Kind: "decision", Status: "asked", Options: two[:1]}, false},
	}
	for _, c := range cases {
		if got := c.d.answerable(); got != c.ok {
			t.Errorf("%s: answerable = %v, want %v", c.name, got, c.ok)
		}
	}
}

func TestPostAnswerSendsTheChoiceTheBrowserSends(t *testing.T) {
	t.Parallel()
	var got struct {
		QuestionRev int                        `json:"question_rev"`
		Fields      map[string]json.RawMessage `json:"fields"`
		Words       string                     `json:"words"`
		Actor       string                     `json:"actor"`
	}
	var path, method string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, method = r.URL.Path, r.Method
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	d := questionDetail{QuestionID: "01Q", Rev: 3, Kind: "decision", Status: "asked",
		Options: []questionOption{{Key: "A", Label: "Ship"}, {Key: "B", Label: "Wait"}}}
	if err := postAnswer(context.Background(), srv.Client(), srv.URL, d, "B"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/questions/01Q/answer" || got.QuestionRev != 3 || got.Words != "B" || got.Actor != "fluidui" {
		t.Fatalf("%s %s %+v", method, path, got)
	}
	var f map[string]any
	_ = json.Unmarshal(got.Fields["choice"], &f)
	if f["kind"] != "choice" || f["value"] != "B" || f["confidence"] != float64(1) || f["confirmed"] != true {
		t.Fatalf("choice field = %v", f)
	}
}

func TestPostAnswerRefusesWhatThePanelWouldNot(t *testing.T) {
	t.Parallel()
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer srv.Close()

	crit := questionDetail{QuestionID: "q", Rev: 1, Kind: "decision", Status: "asked", Critical: true,
		Options: []questionOption{{Key: "A"}, {Key: "B"}}}
	if err := postAnswer(context.Background(), srv.Client(), srv.URL, crit, "A"); err == nil {
		t.Fatal("a critical question was answered from the native window")
	}
	d := crit
	d.Critical = false
	if err := postAnswer(context.Background(), srv.Client(), srv.URL, d, "Z"); err == nil {
		t.Fatal("an option the question does not have was accepted")
	}
	if called {
		t.Fatal("the hub was called")
	}
}

func TestPostAnswerSurfacesAStaleRevision(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "stale", http.StatusConflict)
	}))
	defer srv.Close()
	d := questionDetail{QuestionID: "q", Rev: 1, Kind: "decision", Status: "asked", Options: []questionOption{{Key: "A"}, {Key: "B"}}}
	if err := postAnswer(context.Background(), srv.Client(), srv.URL, d, "A"); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("err = %v", err)
	}
}
