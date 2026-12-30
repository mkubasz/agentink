package module_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/mission"
	"github.com/mkubasz/agentink/internal/agents/module"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	platformmodule "github.com/mkubasz/agentink/internal/platform/module"
)

const guardCall = "guard"

var _ platformmodule.Module = (*module.Module)(nil)

// calls records which handlers ran and which workers closed, in order.
type calls struct{ log []string }

func (c *calls) note(s string) { c.log = append(c.log, s) }

func (c *calls) handler(name string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		c.note(name)
		w.WriteHeader(http.StatusNoContent)
	}
}

type fakeDispatch struct{ c *calls }

func (f fakeDispatch) HandleList(w http.ResponseWriter, r *http.Request) { f.c.handler("list")(w, r) }

func (f fakeDispatch) HandlePreview(w http.ResponseWriter, r *http.Request) {
	f.c.handler("preview")(w, r)
}

func (f fakeDispatch) HandleLaunch(w http.ResponseWriter, r *http.Request) {
	f.c.handler("launch")(w, r)
}

func (f fakeDispatch) HandleRegister(w http.ResponseWriter, r *http.Request) {
	f.c.handler("register")(w, r)
}

func (f fakeDispatch) HandleFocus(w http.ResponseWriter, r *http.Request) { f.c.handler("focus")(w, r) }

func (f fakeDispatch) HandleSendInput(w http.ResponseWriter, r *http.Request) {
	f.c.handler("input")(w, r)
}

func (f fakeDispatch) HandleStop(w http.ResponseWriter, r *http.Request) { f.c.handler("stop")(w, r) }

func (f fakeDispatch) HandleFinish(w http.ResponseWriter, r *http.Request) {
	f.c.handler("finish")(w, r)
}

func (f fakeDispatch) HandleReopen(w http.ResponseWriter, r *http.Request) {
	f.c.handler("reopen")(w, r)
}

func (f fakeDispatch) HandleRequeue(w http.ResponseWriter, r *http.Request) {
	f.c.handler("requeue")(w, r)
}

func (f fakeDispatch) HandleRelease(w http.ResponseWriter, r *http.Request) {
	f.c.handler("release")(w, r)
}
func (f fakeDispatch) HandleEvent(context.Context, eventlog.Envelope) error { return nil }
func (f fakeDispatch) Close()                                               { f.c.note("close dispatch") }

type fakeWorker struct {
	c    *calls
	name string
}

func (f fakeWorker) Handle(context.Context, eventlog.Envelope) error      { return nil }
func (f fakeWorker) HandleEvent(context.Context, eventlog.Envelope) error { return nil }
func (f fakeWorker) Close()                                               { f.c.note("close " + f.name) }

type fakeBranches struct{ c *calls }

func (f fakeBranches) HandleRelease(w http.ResponseWriter, r *http.Request) {
	f.c.handler("push release")(w, r)
}

func (f fakeBranches) HandleDrop(w http.ResponseWriter, r *http.Request) {
	f.c.handler("push drop")(w, r)
}

func attached(c *calls, withBranches bool) *module.Module {
	m := module.New(module.Deps{
		Guard: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c.note(guardCall)
				next.ServeHTTP(w, r)
			})
		},
		Resume: http.HandlerFunc(c.handler("resume")),
	})

	s := module.Slices{
		Deliver:       fakeWorker{c, "deliver"},
		ReviewChanges: fakeReview{c},
		Watch:         fakeWorker{c, "watch"},
		Dispatch:      fakeDispatch{c},
		RecordChanges: fakeWorker{c, "record"},
	}
	if withBranches {
		s.Branches = fakeBranches{c}
	}

	m.Attach(s)

	return m
}

func serve(mux *http.ServeMux, method, path string) int {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody))

	return rec.Code
}

func TestModule_SharedRoutesAreUnguarded(t *testing.T) {
	t.Parallel()

	c := &calls{}
	mux := http.NewServeMux()
	attached(c, false).RegisterRoutes(mux)

	for _, tc := range []string{"/v1/missions", "/v1/missions/m1/resume"} {
		if got := serve(mux, http.MethodGet, tc); got != http.StatusNoContent {
			t.Errorf("GET %s = %d", tc, got)
		}
	}

	if want := []string{"list", "resume"}; !slices.Equal(c.log, want) {
		t.Errorf("calls = %v, want %v", c.log, want)
	}
}

func TestModule_SocketRoutesHaveNoGuardAndRegister(t *testing.T) {
	t.Parallel()

	c := &calls{}
	mux := http.NewServeMux()
	attached(c, true).RegisterSocketRoutes(mux)

	for _, p := range []string{
		"/v1/missions/preview", "/v1/missions", "/v1/missions/register", "/v1/projects/p/missions/preview",
		"/v1/projects/p/missions", "/v1/missions/m/focus", "/v1/missions/m/input", "/v1/missions/m/stop",
		"/v1/missions/m/finish", "/v1/missions/m/reopen", "/v1/missions/m/requeue", "/v1/missions/m/release",
		"/v1/missions/m/push/release", "/v1/missions/m/push/drop",
	} {
		if got := serve(mux, http.MethodPost, p); got != http.StatusNoContent {
			t.Errorf("POST %s = %d", p, got)
		}
	}

	if slices.Contains(c.log, guardCall) {
		t.Errorf("the socket must not pass a guard: %v", c.log)
	}
}

func TestModule_WebRoutesAreGuardedAndOmitRegister(t *testing.T) {
	t.Parallel()

	c := &calls{}
	mux := http.NewServeMux()
	attached(c, true).RegisterWebRoutes(mux)

	guarded := []string{
		"/v1/missions/preview", "/v1/missions", "/v1/projects/p/missions/preview", "/v1/projects/p/missions",
		"/v1/missions/m/focus", "/v1/missions/m/input", "/v1/missions/m/stop", "/v1/missions/m/finish", "/v1/missions/m/reopen",
		"/v1/missions/m/requeue", "/v1/missions/m/release", "/v1/missions/m/push/release", "/v1/missions/m/push/drop",
	}
	for _, p := range guarded {
		c.log = nil

		if got := serve(mux, http.MethodPost, p); got != http.StatusNoContent {
			t.Errorf("POST %s = %d", p, got)
		}

		if len(c.log) != 2 || c.log[0] != guardCall {
			t.Errorf("POST %s: guard must run first, calls = %v", p, c.log)
		}
	}

	if got := serve(mux, http.MethodPost, "/v1/missions/register"); got == http.StatusNoContent {
		t.Error("POST /v1/missions/register must stay on the socket only")
	}
}

func TestModule_NoBranchesNoPushRoutes(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	attached(&calls{}, false).RegisterSocketRoutes(mux)

	if got := serve(mux, http.MethodPost, "/v1/missions/m/push/drop"); got != http.StatusNotFound {
		t.Errorf("push/drop without branches = %d, want 404", got)
	}
}

func TestModule_CloseKeepsTheWorkerOrderAndIsIdempotent(t *testing.T) {
	t.Parallel()

	c := &calls{}
	m := attached(c, false)

	for range 2 {
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}

	// The review courier types into sessions through the dispatcher, so it goes
	// first; the change recorder looks at folders once the dispatcher is done.
	want := []string{"close deliver", "close review", "close watch", "close dispatch", "close record"}
	if !slices.Equal(c.log, want) {
		t.Errorf("close order = %v, want %v", c.log, want)
	}
}

func TestModule_CloseBeforeAttachIsSafe(t *testing.T) {
	t.Parallel()

	if err := module.New(module.Deps{}).Close(); err != nil {
		t.Fatal(err)
	}
}

func TestModule_RoutesWithoutGuardStillServe(t *testing.T) {
	t.Parallel()

	c := &calls{}
	m := module.New(module.Deps{})
	m.Attach(module.Slices{Dispatch: fakeDispatch{c}})

	mux := http.NewServeMux()
	m.RegisterWebRoutes(mux)

	if got := serve(mux, http.MethodPost, "/v1/missions/m/stop"); got != http.StatusNoContent {
		t.Errorf("a nil guard must pass the handler through, got %d (%s)", got, strings.Join(c.log, ","))
	}
}

type fakeRecord struct{ c *calls }

func (f fakeRecord) ServeHTTP(w http.ResponseWriter, r *http.Request) { f.c.handler("record")(w, r) }
func (f fakeRecord) ServeRead(w http.ResponseWriter, r *http.Request) { f.c.handler("read")(w, r) }

func withActivity(c *calls) *module.Module {
	m := module.New(module.Deps{
		Guard: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c.note(guardCall)
				next.ServeHTTP(w, r)
			})
		},
	})
	m.Attach(module.Slices{
		RecordActivity: fakeRecord{c},
		DeleteActivity: http.HandlerFunc(c.handler("delete")),
		ActivityLive:   http.HandlerFunc(c.handler("live")),
	})

	return m
}

func TestModule_ActivityIsWrittenOnTheSocketOnly(t *testing.T) {
	t.Parallel()

	c := &calls{}
	sock, web := http.NewServeMux(), http.NewServeMux()
	m := withActivity(c)
	m.RegisterSocketRoutes(sock)
	m.RegisterWebRoutes(web)

	if got := serve(sock, http.MethodPost, "/v1/missions/m/activity"); got != http.StatusNoContent {
		t.Errorf("socket POST activity = %d", got)
	}

	if got := serve(web, http.MethodPost, "/v1/missions/m/activity"); got == http.StatusNoContent {
		t.Error("TCP must not accept an agent's activity record")
	}
}

func TestModule_ActivityIsReadGuardedOnTCP(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ method, path, want string }{
		{http.MethodGet, "/v1/missions/m/activity", "read"},
		{http.MethodDelete, "/v1/missions/m/activity", "delete"},
	} {
		c := &calls{}
		web := http.NewServeMux()
		withActivity(c).RegisterWebRoutes(web)

		if got := serve(web, tc.method, tc.path); got != http.StatusNoContent {
			t.Errorf("%s %s = %d", tc.method, tc.path, got)
		}

		if want := []string{guardCall, tc.want}; !slices.Equal(c.log, want) {
			t.Errorf("%s %s calls = %v, want %v", tc.method, tc.path, c.log, want)
		}
	}
}

func TestModule_ActivityStreamRejectsABadID(t *testing.T) {
	t.Parallel()

	c := &calls{}
	sock := http.NewServeMux()
	withActivity(c).RegisterSocketRoutes(sock)

	if got := serve(sock, http.MethodGet, "/v1/missions/bad/activity/stream"); got == http.StatusNoContent {
		t.Error("a bad mission id must not reach the broker")
	}

	if got := serve(sock, http.MethodGet, "/v1/missions/01ARZ3NDEKTSV4RRFFQ69G5FAV/activity/stream"); got != http.StatusNoContent {
		t.Errorf("a good id reaches the broker, got %d", got)
	}
}

type fakeReview struct{ c *calls }

func (f fakeReview) HandleEvent(context.Context, eventlog.Envelope) error { return nil }
func (f fakeReview) Close()                                               { f.c.note("close review") }

func (f fakeReview) HandleList(w http.ResponseWriter, r *http.Request) { f.c.handler("reviews")(w, r) }

func (f fakeReview) HandleShow(w http.ResponseWriter, r *http.Request) { f.c.handler("show")(w, r) }

func (f fakeReview) HandlePutComment(w http.ResponseWriter, r *http.Request) {
	f.c.handler("put")(w, r)
}

func (f fakeReview) HandleRemoveComment(w http.ResponseWriter, r *http.Request) {
	f.c.handler("remove")(w, r)
}

func (f fakeReview) HandleFinish(w http.ResponseWriter, r *http.Request) { f.c.handler("finish")(w, r) }

func (f fakeReview) HandleDeliver(w http.ResponseWriter, r *http.Request) {
	f.c.handler("deliver")(w, r)
}

func withReviews(c *calls) *module.Module {
	m := module.New(module.Deps{
		Guard: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c.note(guardCall)
				next.ServeHTTP(w, r)
			})
		},
		Missions:       mission.NewMissions(),
		MissionChanges: http.HandlerFunc(c.handler("changes")),
	})
	m.Attach(module.Slices{ReviewChanges: fakeReview{c}})

	return m
}

func TestModule_ReviewsAreReadOnTheSocketAndWrittenOnlyOnTCP(t *testing.T) {
	t.Parallel()

	c := &calls{}
	sock, web := http.NewServeMux(), http.NewServeMux()
	m := withReviews(c)
	m.RegisterSocketRoutes(sock)
	m.RegisterWebRoutes(web)

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/missions/m/reviews"},
		{http.MethodGet, "/v1/reviews/r"},
	} {
		if got := serve(sock, tc.method, tc.path); got != http.StatusNoContent {
			t.Errorf("socket %s %s = %d", tc.method, tc.path, got)
		}
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodPut, "/v1/missions/m/review/comments/c"},
		{http.MethodDelete, "/v1/missions/m/review/comments/c"},
		{http.MethodPost, "/v1/missions/m/review/finish"},
		{http.MethodPost, "/v1/reviews/r/deliver"},
	} {
		if got := serve(sock, tc.method, tc.path); got == http.StatusNoContent {
			t.Errorf("an agent on the socket must not %s %s", tc.method, tc.path)
		}

		c.log = nil

		if got := serve(web, tc.method, tc.path); got != http.StatusNoContent {
			t.Errorf("web %s %s = %d", tc.method, tc.path, got)
		}

		if len(c.log) != 2 || c.log[0] != guardCall {
			t.Errorf("web %s %s: guard first, calls = %v", tc.method, tc.path, c.log)
		}
	}

	c.log = nil

	if got := serve(web, http.MethodGet, "/v1/missions/m/reviews"); got != http.StatusNoContent || len(c.log) != 2 {
		t.Errorf("web GET reviews = %d, calls %v", got, c.log)
	}
}

func TestModule_MissionChangesAreGuardedOnTCP(t *testing.T) {
	t.Parallel()

	c := &calls{}
	sock, web := http.NewServeMux(), http.NewServeMux()
	m := withReviews(c)
	m.RegisterSocketRoutes(sock)
	m.RegisterWebRoutes(web)

	if got := serve(sock, http.MethodGet, "/v1/missions/m/changes"); got != http.StatusNoContent || len(c.log) != 1 {
		t.Errorf("socket changes = %d, calls %v", got, c.log)
	}

	c.log = nil

	if got := serve(web, http.MethodGet, "/v1/missions/m/changes"); got != http.StatusNoContent || !slices.Equal(c.log, []string{guardCall, "changes"}) {
		t.Errorf("web changes = %d, calls %v", got, c.log)
	}
}

func TestModule_WorktreeRemovalIsOnTCPOnly(t *testing.T) {
	t.Parallel()

	c := &calls{}
	sock, web := http.NewServeMux(), http.NewServeMux()
	m := withReviews(c)
	m.RegisterSocketRoutes(sock)
	m.RegisterWebRoutes(web)

	if got := serve(sock, http.MethodDelete, "/v1/missions/m/worktree"); got == http.StatusNoContent || got == http.StatusOK {
		t.Errorf("the socket must not remove a worktree, got %d", got)
	}

	c.log = nil

	serve(web, http.MethodDelete, "/v1/missions/m/worktree")

	if len(c.log) == 0 || c.log[0] != guardCall {
		t.Errorf("worktree removal must pass the guard first, calls %v", c.log)
	}
}

func withFiles(c *calls) *module.Module {
	h := func(name string) http.Handler { return http.HandlerFunc(c.handler(name)) }

	m := module.New(module.Deps{
		Guard: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c.note(guardCall)
				next.ServeHTTP(w, r)
			})
		},
		Files: module.FileHandlers{
			Upload: h("upload"), Attachment: h("attachment"), Content: h("content"),
			Search: h("search"), PickFolder: h("pick"), InstallProject: h("install"),
		},
	})

	return m
}

func TestModule_WorkspaceFilesAreOnBothMusesGuardedOnTCP(t *testing.T) {
	t.Parallel()

	routes := []struct{ method, path, name string }{
		{http.MethodPost, "/v1/attachments", "upload"},
		{http.MethodGet, "/v1/attachments/i/n.png", "attachment"},
		{http.MethodGet, "/v1/files/content", "content"},
		{http.MethodGet, "/v1/files/search", "search"},
		{http.MethodPost, "/v1/system/pick-folder", "pick"},
		{http.MethodPost, "/v1/projects/p/install", "install"},
	}

	for _, tc := range routes {
		c := &calls{}
		sock, web := http.NewServeMux(), http.NewServeMux()
		m := withFiles(c)
		m.RegisterSocketRoutes(sock)
		m.RegisterWebRoutes(web)

		if got := serve(sock, tc.method, tc.path); got != http.StatusNoContent || !slices.Equal(c.log, []string{tc.name}) {
			t.Errorf("socket %s %s = %d, calls %v", tc.method, tc.path, got, c.log)
		}

		c.log = nil

		if got := serve(web, tc.method, tc.path); got != http.StatusNoContent || !slices.Equal(c.log, []string{guardCall, tc.name}) {
			t.Errorf("web %s %s = %d, calls %v", tc.method, tc.path, got, c.log)
		}
	}
}
