package spool_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/daemon/spool"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

const (
	activity = "activity"
	branch   = "branch"
	question = "question"
	untaken  = "wish" // a kind that no hub takes
	project  = "agentink"
	accepted = "accepted"
)

func openSpool(t *testing.T, dir string) *spool.Spool {
	t.Helper()

	s, err := spool.OpenSpool(dir, nil)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func add(t *testing.T, s *spool.Spool, kind, payload string) *hostpb.Seq {
	t.Helper()

	return addKeyed(t, s, kind, payload, "")
}

func addKeyed(t *testing.T, s *spool.Spool, kind, payload, key string) *hostpb.Seq {
	t.Helper()

	seq, err := s.Add(&hostpb.Item{Kind: kind, Project: "agentink", MissionId: "m1", Payload: []byte(payload)}, key)
	if err != nil {
		t.Fatal(err)
	}

	return seq
}

func batch(t *testing.T, s *spool.Spool) []*hostpb.Item {
	t.Helper()

	items, err := s.Batch()
	if err != nil {
		t.Fatal(err)
	}

	return items
}

func payloads(items []*hostpb.Item) string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, string(it.GetPayload()))
	}

	return strings.Join(out, " ")
}

// answer settles a batch as a hub would that gives these states and then fails.
func answer(t *testing.T, s *spool.Spool, items []*hostpb.Item, states ...string) {
	t.Helper()

	if err := s.Settle(items, results(items, states...)); err != nil {
		t.Fatal(err)
	}
}

func results(items []*hostpb.Item, states ...string) []*hostpb.ItemResult {
	out := make([]*hostpb.ItemResult, 0, len(states))
	for i, state := range states {
		out = append(out, &hostpb.ItemResult{Seq: items[i].GetSeq(), State: state, Reason: "no such question"})
	}

	return out
}

func TestSpool_SurvivesRestartInOrder(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	first := openSpool(t, dir)

	for i := range 12 {
		add(t, first, activity, strconv.Itoa(i))
	}

	second := openSpool(t, dir)
	seq := add(t, second, activity, "12")

	if seq.GetEpoch() <= batch(t, first)[0].GetSeq().GetEpoch() || seq.GetN() != 1 {
		t.Fatalf("the next process numbers its first item %v", seq)
	}

	items := batch(t, second)
	if got := payloads(items); got != "0 1 2 3 4 5 6 7 8 9 10 11 12" {
		t.Fatalf("after a restart: %s", got)
	}

	answer(t, second, items, slices.Repeat([]string{accepted}, 12)...)

	if got := payloads(batch(t, openSpool(t, dir))); got != "12" {
		t.Fatalf("after a settled batch and a restart: %s", got)
	}
}

func TestSpool_BatchLimits(t *testing.T) {
	t.Parallel()

	s := openSpool(t, t.TempDir())

	for range grpcapi.MaxBatchItems + 1 {
		add(t, s, activity, "x")
	}

	if n := len(batch(t, s)); n != grpcapi.MaxBatchItems {
		t.Errorf("a batch has %d items", n)
	}

	s = openSpool(t, t.TempDir())
	big := strings.Repeat("x", grpcapi.MaxPartBytes)

	for range 3 {
		add(t, s, question, big)
	}

	items := batch(t, s)
	if len(items) != 1 {
		t.Errorf("%d items of 1 MiB and more went together", len(items))
	}

	if _, err := s.Add(&hostpb.Item{Kind: question, Payload: []byte(big + "x")}, ""); !errors.Is(err, spool.ErrTooLarge) {
		t.Errorf("an item over the limit: %v", err)
	}

	if _, err := s.Add(&hostpb.Item{Kind: strings.Repeat("k", grpcapi.MaxRestBytes)}, ""); !errors.Is(err, spool.ErrTooLarge) {
		t.Errorf("an item with too much around its payload: %v", err)
	}
}

func TestSpool_NewerItemReplacesUnsent(t *testing.T) {
	t.Parallel()

	s := openSpool(t, t.TempDir())
	addKeyed(t, s, branch, "a1", "branch/a")
	addKeyed(t, s, branch, "b1", "branch/b")
	addKeyed(t, s, branch, "a2", "branch/a")

	if got := payloads(batch(t, s)); got != "b1 a2" {
		t.Fatalf("before anything was sent: %s", got)
	}

	// a2 may be at the hub already, so a3 cannot take its number or its place.
	addKeyed(t, s, branch, "a3", "branch/a")

	if got := payloads(batch(t, s)); got != "b1 a2 a3" {
		t.Fatalf("after a2 was sent: %s", got)
	}
}

func TestSpool_RefusedGoesAsideAndComesBack(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := openSpool(t, dir)
	old := add(t, s, question, "q1")
	add(t, s, activity, "a1")

	items := batch(t, s)
	answer(t, s, items, "refused", accepted)

	list := openSpool(t, dir).Refused()
	if s.Waiting() != 0 || len(list) != 1 || list[0].GetKind() != question || list[0].GetReason() != "no such question" {
		t.Fatalf("waiting %d, refused %v", s.Waiting(), list)
	}

	if err := s.Retry(list[0].GetId()); err != nil {
		t.Fatal(err)
	}

	back := batch(t, s)
	if payloads(back) != "q1" || back[0].GetSeq().GetN() <= old.GetN() || len(s.Refused()) != 0 {
		t.Fatalf("retried item %v, refused %v", back, s.Refused())
	}

	for _, id := range []string{list[0].GetId(), "", "..", "../spool/" + list[0].GetId()} {
		if err := s.Retry(id); !errors.Is(err, spool.ErrNoRefused) {
			t.Errorf("retry of %q: %v", id, err)
		}
	}
}

func TestSpool_RetryOfAProject(t *testing.T) {
	t.Parallel()

	s := openSpool(t, t.TempDir())
	add(t, s, question, "q1")
	answer(t, s, batch(t, s), "refused")

	if n, err := s.RetryProject("other"); n != 0 || err != nil {
		t.Errorf("retry of another project: %d %v", n, err)
	}

	if n, err := s.RetryProject("agentink"); n != 1 || err != nil {
		t.Errorf("retry of the project: %d %v", n, err)
	}
}

func TestHostLink_FailingItemIsSetAside(t *testing.T) {
	t.Parallel()

	// duplicate: the reply to the first `skipped` was lost.
	for _, reply := range []string{accepted, "duplicate"} {
		t.Run(reply, func(t *testing.T) {
			t.Parallel()
			setAside(t, reply)
		})
	}
}

func setAside(t *testing.T, reply string) {
	t.Helper()

	dir := t.TempDir()
	s := openSpool(t, dir)
	add(t, s, activity, "ok")
	bad := add(t, s, question, "bad")
	add(t, s, activity, "next")
	answer(t, s, batch(t, s), accepted)

	for range 5 {
		if items := batch(t, s); items[0].GetKind() != question {
			t.Fatalf("set aside too early: %v", items[0])
		}

		answer(t, s, batch(t, s))
	}

	// The mark is on the disk: the next process goes on with it.
	s = openSpool(t, dir)
	items := batch(t, s)

	if items[0].GetKind() != "skipped" || items[0].GetSeq().GetN() != bad.GetN() || !bytes.Contains(items[0].GetPayload(), []byte(`"kind":"question"`)) {
		t.Fatalf("after six replies: %v", items[0])
	}

	answer(t, s, items, reply, accepted)

	if list := s.Refused(); s.Waiting() != 0 || len(list) != 1 || list[0].GetKind() != question || list[0].GetReason() != "hub error" {
		t.Fatalf("waiting %d, refused %v", s.Waiting(), list)
	}
}

// TestHostLink_LostSkippedReplyKeepsItem: a lost reply to `skipped` changes
// nothing, and a hub that cannot take even `skipped` gets the item again.
func TestHostLink_LostSkippedReplyKeepsItem(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := openSpool(t, dir)
	add(t, s, question, "q1")

	for range 6 {
		answer(t, s, batch(t, s))
	}

	_ = batch(t, s) // sent, and the reply is lost

	s = openSpool(t, dir)
	again := batch(t, s)

	if again[0].GetKind() != "skipped" || len(s.Refused()) != 0 {
		t.Fatalf("after a lost reply: %v", again[0])
	}

	answer(t, s, again)

	if got := batch(t, openSpool(t, dir)); got[0].GetKind() != question || payloads(got) != "q1" {
		t.Fatalf("a hub that is ill cost the item: %v", got[0])
	}
}

func TestSpool_OneByOneAfterTooLarge(t *testing.T) {
	t.Parallel()

	s := openSpool(t, t.TempDir())
	add(t, s, question, "big")
	add(t, s, activity, "small")

	tooLarge := func(items []*hostpb.Item) {
		t.Helper()

		if err := s.TooLarge(items); err != nil {
			t.Fatal(err)
		}
	}

	tooLarge(batch(t, s))

	one := batch(t, s)
	if payloads(one) != "big" {
		t.Fatalf("after a refused batch: %s", payloads(one))
	}

	tooLarge(one)

	if list := s.Refused(); len(list) != 1 || list[0].GetReason() != "too large for the hub" || payloads(batch(t, s)) != "small" {
		t.Fatalf("refused %v", list)
	}

	answer(t, s, batch(t, s), accepted)
	add(t, s, activity, "a")
	add(t, s, activity, "b")

	if got := payloads(batch(t, s)); got != "a b" {
		t.Fatalf("after one that passed: %s", got)
	}
}

func TestSpool_DamagedFileDoesNotStopTheRest(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := openSpool(t, dir)
	add(t, s, activity, "a")
	add(t, s, activity, "b")

	files, err := filepath.Glob(filepath.Join(dir, "host", "spool", "*.item"))
	if err != nil || len(files) != 2 {
		t.Fatalf("spool files %v %v", files, err)
	}

	if err := os.WriteFile(files[0], []byte("torn"), 0o600); err != nil {
		t.Fatal(err)
	}

	s = openSpool(t, dir)
	if got := payloads(batch(t, s)); got != "b" || len(s.Refused()) != 1 {
		t.Fatalf("sent %q, refused %v", got, s.Refused())
	}

	if err := s.Retry(s.Refused()[0].GetId()); err == nil {
		t.Fatal("a damaged item was sent again")
	}
}

func TestSpool_RepliesAboutOtherItemsAreErrors(t *testing.T) {
	t.Parallel()

	s := openSpool(t, t.TempDir())
	add(t, s, activity, "a")
	items := batch(t, s)

	for _, r := range []*hostpb.ItemResult{
		{Seq: &hostpb.Seq{Epoch: "other", N: 1}, State: accepted},
		{Seq: items[0].GetSeq(), State: "later"},
	} {
		if err := s.Settle(items, []*hostpb.ItemResult{r}); err == nil || s.Waiting() != 1 {
			t.Errorf("%v: err %v, waiting %d", r, err, s.Waiting())
		}
	}
}

// TestSpool_OrderSurvivesAClockSetBack: the spool is read again by epoch.
func TestSpool_OrderSurvivesAClockSetBack(t *testing.T) {
	t.Parallel()

	dir, now := t.TempDir(), time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	for _, payload := range []string{"1", "2", "3"} {
		s, err := spool.OpenSpool(dir, func() time.Time { return now })
		must(t, err)
		add(t, s, activity, payload)

		now = now.Add(-time.Hour)
	}

	if got := payloads(batch(t, openSpool(t, dir))); got != "1 2 3" {
		t.Fatalf("sent %s", got)
	}
}

// TestSpool_HalfMovedItemStopsNothing: a crash can leave a note without its item,
// and a file can be damaged; the other items of the project still go back.
func TestSpool_HalfMovedItemStopsNothing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := openSpool(t, dir)

	for _, payload := range []string{"1", "2", "3"} {
		add(t, s, question, payload)
	}

	answer(t, s, batch(t, s), "refused", "refused", "refused")

	list := s.Refused()
	path := func(i int, ext string) string { return filepath.Join(dir, "host", "refused", list[i].GetId()+ext) }

	must(t, os.Remove(path(0, ".item")))
	must(t, os.WriteFile(path(1, ".item"), []byte("torn"), 0o600))

	s = openSpool(t, dir)
	if got := s.Refused(); len(got) != 2 {
		t.Fatalf("refused %v", got)
	}

	if _, err := os.Stat(path(0, ".json")); !os.IsNotExist(err) {
		t.Fatalf("the note without an item is still there: %v", err)
	}

	if n, err := s.RetryProject("agentink"); n != 1 || err == nil || payloads(batch(t, s)) != "3" {
		t.Fatalf("%d went back, %v", n, err)
	}

	// Its note says nothing, and the item is still there.
	must(t, os.WriteFile(path(1, ".json"), []byte("{"), 0o600))

	if got := openSpool(t, dir).Refused(); len(got) != 1 || got[0].GetKind() != "unknown" {
		t.Fatalf("with a damaged note: %v", got)
	}
}

// TestSpool_RefusalWithoutSpaceKeepsNothingElse: the accepted items leave, and the
// space they give back lets the refused one go too.
func TestSpool_RefusalWithoutSpaceKeepsNothingElse(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := openSpool(t, dir)

	for _, payload := range []string{"1", "2", "3"} {
		add(t, s, question, payload)
	}

	refused := filepath.Join(dir, "host", "refused")
	must(t, os.Chmod(refused, 0o500)) //nolint:gosec // a directory has to be entered

	items := batch(t, s)
	if err := s.Settle(items, results(items, "refused", accepted, accepted)); err == nil || s.Waiting() != 1 {
		t.Fatalf("%d wait, %v", s.Waiting(), err)
	}

	must(t, os.Chmod(refused, 0o700)) //nolint:gosec // as above
	answer(t, s, batch(t, s), "refused")

	if got := s.Refused(); len(got) != 1 || s.Waiting() != 0 {
		t.Fatalf("refused %v, %d wait", got, s.Waiting())
	}
}

// TestSpool_RefusedItemTakenAwayByHand: it is gone, and no error on the disk.
func TestSpool_RefusedItemTakenAwayByHand(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := openSpool(t, dir)
	add(t, s, question, "1")
	add(t, s, question, "2")
	answer(t, s, batch(t, s), "refused", "refused")

	for _, r := range s.Refused() {
		must(t, os.Remove(filepath.Join(dir, "host", "refused", r.GetId()+".item")))
	}

	if err := s.Retry(s.Refused()[0].GetId()); !errors.Is(err, spool.ErrNoRefused) {
		t.Fatal(err)
	}

	if n, err := s.RetryProject("agentink"); n != 0 || err != nil || len(s.Refused()) != 0 {
		t.Fatalf("%d, %v, left %v", n, err, s.Refused())
	}
}

// gapOf reads the one gap record among items; ok is false when there is none.
func gapOf(t *testing.T, items []*hostpb.Item) (g spool.Gap, ok bool) {
	t.Helper()

	for _, it := range items {
		if it.GetKind() != spool.KindGap {
			continue
		}

		if ok {
			t.Fatal("two gap records")
		}

		if err := json.Unmarshal(it.GetPayload(), &g); err != nil {
			t.Fatal(err)
		}

		ok = true
	}

	return g, ok
}

func kinds(items []*hostpb.Item) map[string]int {
	out := map[string]int{}
	for _, it := range items {
		out[it.GetKind()]++
	}

	return out
}

// TestSpool_OverflowLeavesGapAndKeepsQuestions: over its size the spool lets the oldest
// activity go and keeps one gap record with how many went and when. A question stays.
func TestSpool_OverflowLeavesGapAndKeepsQuestions(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	s := openSpool(t, dir)
	s.SetLimit(10_000)

	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	body := strings.Repeat("a", 900)

	for i := range 30 {
		at := base.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano)
		if _, err := s.Add(&hostpb.Item{Kind: activity, Project: project, MissionId: "m1", At: at, Payload: []byte(body)}, ""); err != nil {
			t.Fatal(err)
		}

		if i%10 == 0 {
			add(t, s, question, strconv.Itoa(i)+strings.Repeat("q", 900))
		}
	}

	for _, sp := range []*spool.Spool{s, openSpool(t, dir)} {
		items := batch(t, sp)
		count := kinds(items)

		g, ok := gapOf(t, items)
		if !ok || count[question] != 3 || count[activity]+g.Count != 30 || g.Count == 0 {
			t.Fatalf("after the sweep: %v, gap %+v", count, g)
		}

		if !g.From.Equal(base) || !g.To.Equal(base.Add(time.Duration(g.Count-1)*time.Minute)) {
			t.Fatalf("the gap is from %s to %s, %d entries", g.From, g.To, g.Count)
		}

		if sp.Size() > 10_000 {
			t.Fatalf("the spool holds %d bytes", sp.Size())
		}
	}
}

// TestSpool_FullWithoutActivityStillTakesQuestions: with no activity left to let go,
// new activity is only counted in the gap, and every other kind still goes in.
func TestSpool_FullWithoutActivityStillTakesQuestions(t *testing.T) {
	t.Parallel()

	s := openSpool(t, t.TempDir())
	s.SetLimit(3_000)

	for i := range 5 {
		add(t, s, question, strconv.Itoa(i)+strings.Repeat("q", 900))
	}

	for range 3 {
		if seq, err := s.Add(&hostpb.Item{Kind: activity, Project: project, MissionId: "m1", Payload: []byte("x")}, ""); err != nil || seq != nil {
			t.Fatalf("activity in a full spool: %v, %v", seq, err)
		}
	}

	add(t, s, question, "last")

	items := batch(t, s)
	count := kinds(items)

	if g, ok := gapOf(t, items); !ok || g.Count != 3 || count[question] != 6 || count[activity] != 0 {
		t.Fatalf("a full spool holds %v, gap %+v", count, g)
	}

	answer(t, s, items, slices.Repeat([]string{accepted}, len(items))...)

	if _, err := s.Add(&hostpb.Item{Kind: activity, Project: project, MissionId: "m1", Payload: []byte("x")}, ""); err != nil {
		t.Fatal(err)
	}

	if got := kinds(batch(t, s)); got[activity] != 1 || got[spool.KindGap] != 0 {
		t.Fatalf("with room again: %v", got)
	}
}

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}
