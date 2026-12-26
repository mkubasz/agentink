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

	"github.com/mkubasz/agentink/internal/daemon/questions"
	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// ownProject is the project of the questions here.
const ownProject = "agentink"

func questionsIn(t *testing.T, dir string) (*questions.Store, *spool.Spool) {
	t.Helper()

	q, err := questions.Open(dir, time.Now, slog.New(slog.DiscardHandler))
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

// withdrawalsIn is the questions the spool takes back.
func withdrawalsIn(s *spool.Spool) map[string]bool {
	out := map[string]bool{}

	s.Each([]string{questions.KindWithdraw}, func(item *hostpb.Item, _ string) { out[questions.OfItem(item)] = true })

	return out
}

// TestQuestions_UnmarkedAskIsTakenBack: the question went into the spool, and its
// mark did not reach the disk. That is a crash to the agent, which gets no number;
// the hub, which may take the question, takes it back too.
func TestQuestions_UnmarkedAskIsTakenBack(t *testing.T) {
	t.Parallel()

	q, s := questionsIn(t, t.TempDir())
	q.WriteFile = func(path string, raw []byte) error {
		if strings.Contains(string(raw), `"spooled":true`) {
			return errors.New("the disk is full")
		}

		return atomicfile.Write(path, raw)
	}

	d := &Daemon{questions: q, spool: s, logger: slog.New(slog.DiscardHandler), now: time.Now}
	rec := &questions.Record{ID: "q1", Project: ownProject, MissionID: "m1", Status: questions.StatusAsked, AskedAt: time.Now()}

	if err := d.ask(rec, itemOf(t, questions.KindQuestion, "q1").GetPayload()); err == nil {
		t.Fatal("an ask whose mark is lost is answered")
	}

	if got, ok := q.Get("q1"); ok {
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
	q.WriteFile = func(path string, raw []byte) error {
		if strings.Contains(string(raw), `"spooled":true`) {
			_ = os.Chmod(spoolDir, 0o500) //nolint:gosec // a directory: the spool takes nothing more

			return errors.New("the disk is full")
		}

		return atomicfile.Write(path, raw)
	}

	d := &Daemon{questions: q, spool: s, logger: slog.New(slog.DiscardHandler), now: time.Now}
	rec := &questions.Record{ID: "q1", Project: ownProject, MissionID: "m1", Status: questions.StatusAsked, AskedAt: time.Now()}

	if err := d.ask(rec, itemOf(t, questions.KindQuestion, "q1").GetPayload()); err == nil {
		t.Fatal("an ask whose mark is lost is answered")
	}

	if got, ok := q.Get("q1"); ok {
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
	q.Reconcile(s)

	if got := withdrawalsIn(s); !got["q1"] {
		t.Errorf("withdrawals in the spool: %v", got)
	}

	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("its file after the withdrawal: %v", err)
	}
}
