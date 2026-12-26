package daemon

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// ownProject is the project of the questions here.
const ownProject = "agentink"

func questionsIn(t *testing.T, dir string) (*questions, *spool.Spool) {
	t.Helper()

	q, err := openQuestions(dir, time.Now, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	s, err := spool.OpenSpool(dir, time.Now)
	if err != nil {
		t.Fatal(err)
	}

	return q, s
}

func itemOf(t *testing.T, kind, id string) *hostpb.Item {
	t.Helper()

	payload, err := json.Marshal(map[string]string{"question_id": id})
	if err != nil {
		t.Fatal(err)
	}

	return &hostpb.Item{Kind: kind, Project: ownProject, MissionId: "m1", Payload: payload}
}

// TestQuestions_CrashStatesAreSettledAtStart: the daemon stopped between a
// question's record and its items. Started again, it reads what the spool holds:
// an ask that never reached the spool was never answered to the agent and goes; a
// refusal or a withdrawal that the spool took counts; one the owner sent again too.
func TestQuestions_CrashStatesAreSettledAtStart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	q, s := questionsIn(t, dir)

	asked := func(id, status string, spooled bool) {
		t.Helper()

		if err := q.add(&questionRecord{ID: id, Project: ownProject, MissionID: "m1", Status: status, AskedAt: time.Now(), Spooled: spooled}); err != nil {
			t.Fatal(err)
		}
	}

	spool := func(kind, id string) {
		t.Helper()

		if _, err := s.Add(itemOf(t, kind, id), ""); err != nil {
			t.Fatal(err)
		}
	}

	asked("orphan", questionAsked, false) // written down; the crash came before the spool
	asked("taken", questionAsked, true)   // the hub took it: nothing of it is left
	asked("unmarked", questionAsked, false)
	spool(kindQuestion, "unmarked") // in the spool; the crash came before the mark, and the answer
	asked("refused", questionAsked, true)
	spool(kindQuestion, "refused")
	asked("withdrawn", questionAsked, true)
	spool(kindWithdraw, "withdrawn") // the crash came before the record
	asked("again", questionRefused, true)
	spool(kindQuestion, "again") // the owner sent it again; the crash came before it heard

	// The hub refused it: the item moved, and the crash came before the question heard.
	if err := s.Refuse(onlyBatch(t, s)[1].GetSeq(), "the mission is not of this machine"); err != nil {
		t.Fatal(err)
	}

	q, s = questionsIn(t, dir)
	q.reconcile(s)

	wantOrphanGone(t, dir, q, s)

	for id, want := range map[string]string{
		"taken": questionAsked, "refused": questionRefused, "withdrawn": questionWithdrawn, "again": questionAsked,
	} {
		rec, ok := q.get(id)
		if !ok || rec.Status != want || !rec.Spooled {
			t.Errorf("%s: %+v, want %s", id, rec, want)
		}
	}

	if rec, _ := q.get("refused"); rec.Refusal != "the mission is not of this machine" {
		t.Errorf("the refusal: %q", rec.Refusal)
	}

	if rec, _ := q.get("again"); rec.Refusal != "" {
		t.Errorf("sent again: %+v", rec)
	}
}

// wantOrphanGone: the questions nobody got the number of are forgotten, with their
// files; the hub, which may have taken them, takes them back.
func wantOrphanGone(t *testing.T, dir string, q *questions, s *spool.Spool) {
	t.Helper()

	got := withdrawalsIn(s)

	for _, id := range []string{"orphan", "unmarked"} {
		if _, ok := q.get(id); ok {
			t.Errorf("%s: the question nobody got the number of is kept", id)
		}

		if _, err := os.Stat(filepath.Join(dir, "host", "questions", id+".json")); !os.IsNotExist(err) {
			t.Errorf("%s: its file: %v", id, err)
		}

		if !got[id] {
			t.Errorf("%s is not taken back: %v", id, got)
		}
	}

	if len(got) != 3 {
		t.Errorf("withdrawals in the spool: %v", got)
	}
}

// TestQuestions_RefusedOrphanCannotBeSentAgain: the hub refused a question whose
// agent never got its number. At start the question is taken back and forgotten,
// and its refused item goes with it: sent again by `agentink-cli host retry`, it would ask
// the owner a question nobody waits for.
func TestQuestions_RefusedOrphanCannotBeSentAgain(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	q, s := questionsIn(t, dir)

	if err := q.add(&questionRecord{ID: "lost", Project: ownProject, MissionID: "m1", Status: questionAsked, AskedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Add(itemOf(t, kindQuestion, "lost"), ""); err != nil {
		t.Fatal(err)
	}

	if err := s.Refuse(onlyBatch(t, s)[0].GetSeq(), "the mission is not of this machine"); err != nil {
		t.Fatal(err)
	}

	q, s = questionsIn(t, dir)
	q.reconcile(s)

	if _, ok := q.get("lost"); ok {
		t.Error("the question nobody got the number of is kept")
	}

	if got := withdrawalsIn(s); !got["lost"] {
		t.Errorf("withdrawals in the spool: %v", got)
	}

	if got := s.Refused(); len(got) != 0 {
		t.Errorf("refused items left to send again: %v", got)
	}

	if n, err := s.RetryProject(ownProject); n != 0 || err != nil {
		t.Errorf("sent again: %d, %v", n, err)
	}
}

// onlyBatch is what the spool holds, in the order it was made.
func onlyBatch(t *testing.T, s *spool.Spool) []*hostpb.Item {
	t.Helper()

	batch, err := s.Batch()
	if err != nil {
		t.Fatal(err)
	}

	return batch
}

// withdrawalsIn is the questions the spool takes back.
func withdrawalsIn(s *spool.Spool) map[string]bool {
	out := map[string]bool{}

	s.Each([]string{kindWithdraw}, func(item *hostpb.Item, _ string) { out[questionOfItem(item)] = true })

	return out
}

// TestQuestions_UnmarkedAskIsTakenBack: the question went into the spool, and its
// mark did not reach the disk. That is a crash to the agent, which gets no number;
// the hub, which may take the question, takes it back too.
func TestQuestions_UnmarkedAskIsTakenBack(t *testing.T) {
	t.Parallel()

	q, s := questionsIn(t, t.TempDir())
	q.writeFile = func(path string, raw []byte) error {
		if strings.Contains(string(raw), `"spooled":true`) {
			return errors.New("the disk is full")
		}

		return atomicfile.Write(path, raw)
	}

	d := &Daemon{questions: q, spool: s, logger: slog.New(slog.DiscardHandler), now: time.Now}
	rec := &questionRecord{ID: "q1", Project: ownProject, MissionID: "m1", Status: questionAsked, AskedAt: time.Now()}

	if err := d.ask(rec, itemOf(t, kindQuestion, "q1").GetPayload()); err == nil {
		t.Fatal("an ask whose mark is lost is answered")
	}

	if got, ok := q.get("q1"); ok {
		t.Errorf("the question is kept: %+v", got)
	}

	if got := withdrawalsIn(s); !got["q1"] {
		t.Errorf("withdrawals in the spool: %v", got)
	}
}

// TestQuestions_LostTakeBackIsTriedAgain: the mark did not reach the disk, and the
// withdrawal did not reach the spool either. The question's file stays, unmarked,
// and the next start puts the withdrawal into the spool.
func TestQuestions_LostTakeBackIsTriedAgain(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	spoolDir := filepath.Join(dir, "host", "spool")
	q, s := questionsIn(t, dir)
	q.writeFile = func(path string, raw []byte) error {
		if strings.Contains(string(raw), `"spooled":true`) {
			_ = os.Chmod(spoolDir, 0o500) //nolint:gosec // a directory: the spool takes nothing more

			return errors.New("the disk is full")
		}

		return atomicfile.Write(path, raw)
	}

	d := &Daemon{questions: q, spool: s, logger: slog.New(slog.DiscardHandler), now: time.Now}
	rec := &questionRecord{ID: "q1", Project: ownProject, MissionID: "m1", Status: questionAsked, AskedAt: time.Now()}

	if err := d.ask(rec, itemOf(t, kindQuestion, "q1").GetPayload()); err == nil {
		t.Fatal("an ask whose mark is lost is answered")
	}

	if got, ok := q.get("q1"); ok {
		t.Errorf("the question is still asked: %+v", got)
	}

	file := filepath.Join(dir, "host", "questions", "q1.json")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("its file is gone, and with it the withdrawal: %v", err)
	}

	if err := os.Chmod(spoolDir, 0o700); err != nil { //nolint:gosec // a directory needs x to be entered
		t.Fatal(err)
	}

	q, s = questionsIn(t, dir)
	q.reconcile(s)

	if got := withdrawalsIn(s); !got["q1"] {
		t.Errorf("withdrawals in the spool: %v", got)
	}

	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("its file after the withdrawal: %v", err)
	}
}
