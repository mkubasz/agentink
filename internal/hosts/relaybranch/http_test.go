package relaybranch_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// The panel's buttons: 202 with the branch, 409 when what it showed changed, 404
// for a mission without a branch here.
func TestBranch_ReleaseAndDropOverHTTP(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("key", map[string]string{fileK: "const k = \"" + awsKey + "\"\n"})

	held := w.push()
	wantState(t, held, api.BranchHeld)

	serve := func(h http.HandlerFunc, id string, body any) *httptest.ResponseRecorder { return post(t, h, id, body) }

	for name, c := range map[string]struct {
		h    http.HandlerFunc
		id   string
		body any
		want int
	}{
		"another list":   {w.h.HandleRelease, mission, api.PushReleaseRequest{Findings: []string{"f-other"}}, http.StatusConflict},
		"another commit": {w.h.HandleDrop, mission, api.PushDropRequest{Commit: strings.Repeat("0", 40)}, http.StatusConflict},
		"no branch":      {w.h.HandleRelease, "01NOBRANCHAAAAAAAAAAAAAAAA", api.PushReleaseRequest{}, http.StatusNotFound},
		"not JSON":       {w.h.HandleDrop, mission, "[", http.StatusBadRequest},
	} {
		if rec := serve(c.h, c.id, c.body); rec.Code != c.want {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	rec := serve(w.h.HandleRelease, mission, api.PushReleaseRequest{Findings: ids(held)})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("release: %d %s", rec.Code, rec.Body)
	}

	var got api.MissionBranch
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.State != api.BranchWaiting {
		t.Fatalf("release answered %s, %v", rec.Body, err)
	}

	wantState(t, w.drain(), api.BranchPushed)
}

// post is one press of a panel's button.
func post(t *testing.T, h http.HandlerFunc, id string, body any) *httptest.ResponseRecorder {
	t.Helper()

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/missions/"+id+"/push", strings.NewReader(string(raw)))
	req.SetPathValue("id", id)

	rec := httptest.NewRecorder()
	h(rec, req)

	return rec
}

// TestBranch_ReleaseUncheckedOverHTTP: the owner may push commits the hub did
// not check (DQ8), but only with the list the panel showed.
func TestBranch_ReleaseUncheckedOverHTTP(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.git.MaxCommits = 1
	w.commit("one", map[string]string{fileA: goSource})
	head := w.commit("two", map[string]string{fileB: goSource})

	held := w.push()
	if !slices.Equal(kinds(held), []string{api.FindingUnchecked}) {
		t.Fatalf("held: %+v", held)
	}

	if rec := post(t, w.h.HandleRelease, mission, api.PushReleaseRequest{Findings: []string{"f-other"}}); rec.Code != http.StatusConflict {
		t.Fatalf("another list: %d %s", rec.Code, rec.Body)
	}

	if rec := post(t, w.h.HandleRelease, mission, api.PushReleaseRequest{Findings: ids(held)}); rec.Code != http.StatusAccepted {
		t.Fatalf("release: %d %s", rec.Code, rec.Body)
	}

	wantState(t, w.drain(), api.BranchPushed)

	if w.onGitHub("refs/heads/"+branch) != head {
		t.Fatal("the released branch did not go out")
	}
}

// TestBranch_ReleaseSpecFileOverHTTP: no release lets a spec file out.
func TestBranch_ReleaseSpecFileOverHTTP(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.commit("spec", map[string]string{"docs/specs/INK-30-shop.md": "# INK-30\n"})

	held := w.push()
	if rec := post(t, w.h.HandleRelease, mission, api.PushReleaseRequest{Findings: ids(held)}); rec.Code != http.StatusConflict {
		t.Fatalf("release: %d %s", rec.Code, rec.Body)
	}

	if len(w.calls("push")) != 0 {
		t.Fatal("a spec file went out")
	}
}

// The panel's examples of a branch are what the hub sends: every field, none
// more, every state and every kind of finding.
func TestBranch_MatchesPanelFixtures(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob(filepath.Join("..", "..", "..", "desktop", "ui", "tests", "fixtures", "hosts", "branch", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("fixtures: %v, %v", files, err)
	}

	seen := map[string]bool{}

	for _, path := range files {
		raw, err := os.ReadFile(path) //nolint:gosec // a fixture of this repository
		if err != nil {
			t.Fatal(err)
		}

		var b api.MissionBranch

		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()

		if err := dec.Decode(&b); err != nil {
			t.Fatalf("%s: %v", path, err)
		}

		var want, got any
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}

		sent, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}

		if err := json.Unmarshal(sent, &got); err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s differs from what the hub sends:\n%s", path, sent)
		}

		seen[b.State] = true
		for _, f := range b.Held {
			seen[f.Kind] = true
		}
	}

	for _, want := range []string{
		api.BranchNone, api.BranchWaiting, api.BranchHeld, api.BranchFailed, api.BranchPushed, api.BranchDropped,
		api.FindingSecret, api.FindingSpecFile, api.FindingCIFile, api.FindingTerminal, api.FindingRemote, api.FindingNotLaunched,
		api.FindingUnchecked,
	} {
		if !seen[want] {
			t.Errorf("no fixture shows %s", want)
		}
	}
}
