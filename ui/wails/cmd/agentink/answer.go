package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// questionOption is one option of a decision (contracts/question.schema.json).
type questionOption struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Recommended bool   `json:"recommended"`
	Why         string `json:"why"`
}

// questionDetail is the part of GET /v1/questions/{id} the native window shows. The
// body and options are under "question" (internal/platform/api/types.go), not at the top.
type questionDetail struct {
	QuestionID string
	Rev        int
	Kind       string
	Title      string
	Critical   bool
	Status     string
	Body       string
	Options    []questionOption
}

type questionWire struct {
	QuestionID string `json:"question_id"`
	Rev        int    `json:"rev"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Critical   bool   `json:"critical"`
	Status     string `json:"status"`
	Question   struct {
		Body    string           `json:"body"`
		Options []questionOption `json:"options"`
	} `json:"question"`
}

// closedStatus is a question the owner no longer decides; the panel treats the same
// three statuses as closed (isClosedQuestionStatus in question-dialog.js). Every other
// status (asked, rendered, published, received, confirming) is still open.
func closedStatus(status string) bool {
	return status == "confirmed" || status == "delivered" || status == "withdrawn"
}

// answerable reports whether the native window may answer: an open decision with
// options. A critical question is answered only from a stamp zone, never from a click.
func (d questionDetail) answerable() bool {
	return d.Kind == "decision" && !closedStatus(d.Status) && !d.Critical && len(d.Options) >= 2
}

func (d questionDetail) option(key string) (questionOption, bool) {
	for _, o := range d.Options {
		if o.Key == key {
			return o, true
		}
	}
	return questionOption{}, false
}

func hubPath(base string, parts ...string) string {
	p := strings.TrimRight(base, "/") + "/v1/questions"
	for _, s := range parts {
		p += "/" + url.PathEscape(s)
	}
	return p
}

// fetchQuestion reads one question from the hub at base (the panel URL).
func fetchQuestion(ctx context.Context, client *http.Client, base, id string) (questionDetail, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, hubPath(base, id), nil)
	if err != nil {
		return questionDetail{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return questionDetail{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return questionDetail{}, fmt.Errorf("hub answered %d for the question", resp.StatusCode)
	}
	var w questionWire
	if err := json.NewDecoder(io.LimitReader(resp.Body, inboxBodyLimit)).Decode(&w); err != nil {
		return questionDetail{}, fmt.Errorf("read the question: %w", err)
	}
	return questionDetail{QuestionID: w.QuestionID, Rev: w.Rev, Kind: w.Kind, Title: w.Title,
		Critical: w.Critical, Status: w.Status, Body: w.Question.Body, Options: w.Question.Options}, nil
}

// postAnswer confirms option key of d, as the browser panel does: the same choice
// field (confirmed, confidence 1) and the key as the words. It refuses what the panel
// would not accept from a click, before any request is made.
func postAnswer(ctx context.Context, client *http.Client, base string, d questionDetail, key string) error {
	if !d.answerable() {
		return fmt.Errorf("this question is answered in the panel, not from the native window")
	}
	if _, ok := d.option(key); !ok {
		return fmt.Errorf("the question has no option %q", key)
	}
	body, err := json.Marshal(map[string]any{
		"question_rev": max(d.Rev, 1),
		"fields": map[string]any{
			"choice": map[string]any{"kind": "choice", "value": key, "confidence": 1, "confirmed": true},
		},
		"words": key,
		"actor": "fluidui",
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hubPath(base, d.QuestionID, "answer"), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("hub answered %d to the answer", resp.StatusCode)
	}
	return nil
}
