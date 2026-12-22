package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// folderHub answers the mission routes for a folder that mission M1 works in, and
// starts another one there only when it is asked to share the folder.
func folderHub(t *testing.T) string {
	t.Helper()

	socket := filepath.Join(shortSocketDir(t), "d.sock")

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}

	type asked struct {
		ShareFolder bool `json:"share_folder"`
		Worktree    bool `json:"worktree"`
	}

	read := func(r *http.Request) (body asked) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}

		return body
	}

	const waiting = `{"mission_id":"M2","project":"shop","profile":"claude","status":"queued","waits_for":{"reason":"folder","mission_id":"M1"}}`

	const running = `{"mission_id":"M2","project":"shop","profile":"claude","status":"running"}`

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/projects/shop/missions", func(w http.ResponseWriter, r *http.Request) {
		switch read(r) {
		case asked{ShareFolder: true}:
			_, _ = fmt.Fprint(w, running)
		case asked{Worktree: true}:
			_, _ = fmt.Fprint(w, `{"mission_id":"M2","project":"shop","profile":"claude","status":"queued","worktree":{"dir":"/shop/.agentink/worktrees/M2","branch":"agentink/M2"}}`)
		default:
			_, _ = fmt.Fprint(w, waiting)
		}
	})
	mux.HandleFunc("POST /v1/missions/M2/reopen", func(w http.ResponseWriter, r *http.Request) {
		if read(r).ShareFolder {
			_, _ = fmt.Fprint(w, running)

			return
		}

		w.WriteHeader(http.StatusConflict)

		_, _ = fmt.Fprint(w, `{"error":"mission M1 works in this folder","mission_id":"M1"}`)
	})
	mux.HandleFunc("POST /v1/missions/M1/stop", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"mission_id":"M1","project":"shop","status":"stopped"}`)
	})
	mux.HandleFunc("POST /v1/missions/M4/stop", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"mission_id":"M4","project":"shop","status":"stopped","end_unconfirmed":true}`)
	})
	mux.HandleFunc("GET /v1/missions", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `[%s,{"mission_id":"M3","project":"shop","status":"queued","waits_for":{"reason":"slots"}},{"mission_id":"M1","project":"shop","status":"running"},{"mission_id":"M4","project":"shop","status":"stopped","end_unconfirmed":true}]`, waiting)
	})

	srv := httptest.NewUnstartedServer(mux)
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)

	return socket
}

func TestInk_MissionSaysWhatItWaitsFor(t *testing.T) {
	t.Parallel()

	r := ink(folderHub(t), nil, "/", "", "mission", "ls")
	if r.code != 0 {
		t.Fatalf("mission ls: %+v", r)
	}

	lines := map[string]string{}
	for line := range strings.Lines(r.stdout) {
		lines[line[:2]] = line
	}

	for id, want := range map[string]string{"M2": "[waits=folder:M1]", "M3": "[waits=slots]", "M1": ""} {
		if line := lines[id]; line == "" || !strings.Contains(line, want) || want == "" && strings.Contains(line, "waits") {
			t.Errorf("%s: %q, want %q", id, line, want)
		}
	}
}

func TestInk_StopSaysThatTheAgentMayStillRun(t *testing.T) {
	t.Parallel()

	hub := folderHub(t)

	for id, want := range map[string]string{"M1": "stopped M1 (stopped)\n", "M4": "stopped M4 (stopped) · end=unconfirmed: its agent may still run\n"} {
		if r := ink(hub, nil, "/", "", "mission", "stop", id); r.code != 0 || r.stdout != want {
			t.Errorf("stop %s: %+v, want %q", id, r, want)
		}
	}
}

func TestInk_MissionSaysThatItsAgentMayStillRun(t *testing.T) {
	t.Parallel()

	r := ink(folderHub(t), nil, "/", "", "mission", "ls")
	if r.code != 0 || strings.Count(r.stdout, "[end=unconfirmed]") != 1 {
		t.Fatalf("mission ls: %+v", r)
	}
}

func TestInk_ShareFolderStartsBesideAnotherMission(t *testing.T) {
	t.Parallel()

	hub := folderHub(t)

	r := ink(hub, nil, "/", "", "mission", "launch", "--project", "shop", "do it")
	if r.code != 0 || !strings.Contains(r.stdout, "queued · waits=folder:M1") {
		t.Fatalf("launch: %+v", r)
	}

	r = ink(hub, nil, "/", "", "mission", "launch", "--project", "shop", "--share-folder", "do it")
	if r.code != 0 || !strings.Contains(r.stdout, "running") {
		t.Fatalf("launch --share-folder: %+v", r)
	}

	r = ink(hub, nil, "/", "", "mission", "reopen", "M2")
	if r.code == 0 || !strings.Contains(r.stderr, "mission M1 works in this folder") {
		t.Fatalf("reopen: %+v", r)
	}

	r = ink(hub, nil, "/", "", "mission", "reopen", "M2", "--share-folder")
	if r.code != 0 || !strings.Contains(r.stdout, "reopened M2") {
		t.Fatalf("reopen --share-folder: %+v", r)
	}
}

func TestInk_WorktreeGivesAMissionItsOwnDirectory(t *testing.T) {
	t.Parallel()

	r := ink(folderHub(t), nil, "/", "", "mission", "launch", "--project", "shop", "--worktree", "do it")
	if r.code != 0 || !strings.Contains(r.stdout, "queued · worktree=agentink/M2") {
		t.Fatalf("launch --worktree: %+v", r)
	}
}
