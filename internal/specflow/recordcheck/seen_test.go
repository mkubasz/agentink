package recordcheck_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

// outside is a file next to the checkout, and a link to it from inside.
func (b *bench) outside() (file, link string) {
	b.t.Helper()

	file = filepath.Join(b.t.TempDir(), "sign.png")
	if err := os.WriteFile(file, []byte("a picture"), 0o600); err != nil {
		b.t.Fatal(err)
	}

	link = filepath.Join(b.repo, ".data/qa/INK-7/link.png")
	if err := os.Symlink(file, link); err != nil {
		b.t.Fatal(err)
	}

	return file, link
}

// What somebody saw counts with a line about it and a file that shows it.
func TestSeen_NeedsEvidence(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	shot := b.write(".data/qa/INK-7/sign.png", "a picture")
	empty := b.write(".data/qa/INK-7/empty.png", "")
	outside, link := b.outside()
	large := b.write(".data/qa/INK-7/large.png", strings.Repeat("x", 10<<20+1))

	base := map[string]api.RecordCheckRequest{}
	for _, id := range []string{"gate", "G1", "G2", "G3"} {
		base[id] = b.result(id, api.BasisSeen, api.CheckConfirmed)
	}

	seen := func(row, saw string, files ...string) error {
		req := base[row]
		req.Tail, req.Evidence = saw, files

		_, err := b.record.Handle(t.Context(), shop, shopID, row, req)

		return err
	}

	keep := "Fix: keep it under " + filepath.Join(b.repo, ".data/qa/INK-7") + "/"

	for name, c := range map[string]struct {
		err  error
		says string
	}{
		"no file":        {seen("G2", "it is lit"), "1 to 20 files"},
		"too many":       {seen("G2", "it is lit", strings.Split(strings.Repeat(shot+",", 21), ",")[:21]...), "1 to 20 files"},
		"no words":       {seen("G2", " ", shot), "say in a line"},
		"missing":        {seen("G2", "it is lit", shot+".gone"), "no such file"},
		"relative":       {seen("G2", "it is lit", "sign.png"), "absolute"},
		"empty":          {seen("G2", "it is lit", empty), "is empty"},
		"large":          {seen("G2", "it is lit", large), "10 MB"},
		"a folder":       {seen("G2", "it is lit", filepath.Dir(shot)), "not a file"},
		"outside":        {seen("G2", "it is lit", outside), keep},
		"a link outside": {seen("G2", "it is lit", link), keep},
		"code":           {seen("G2", "it is lit", filepath.Join(b.repo, shopCode)), keep},
		"runnable":       {seen("G1", "it is open", shot), "ink check run INK-7 G1"},
		"the owner's":    {seen("G3", "it is paid", shot), "the owner starts G3"},
		"the gate":       {seen("gate", "all green", shot), "ink check run INK-7 gate"},
	} {
		if c.err == nil || !strings.Contains(c.err.Error(), c.says) {
			t.Errorf("%s: got %v, want %q", name, c.err, c.says)
		}
	}

	b.wantRow("G2", api.CheckNotRun, "")

	if err := seen("G2", "it is\nlit", shot); err != nil {
		t.Fatal(err)
	}

	want := []api.CheckEvidence{{Path: ".data/qa/INK-7/sign.png", Size: 9, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("a picture")))}}
	if row := b.row("G2"); row.State != api.CheckConfirmed || row.Basis != api.BasisSeen || strings.Contains(row.Tail, "\n") || !slices.Equal(row.Evidence, want) {
		t.Fatalf("row: %+v", row)
	}
}

// What was seen is about the code of that moment, and a command's result has no files.
func TestSeen_OnTheCodeAsItIs(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	shot := b.write(".data/qa/INK-7/sign.png", "a picture")

	req := b.result("G2", api.BasisSeen, api.CheckConfirmed)
	req.Tail, req.Evidence = "it is lit", []string{shot}

	b.write(shopCode, "open late\n")

	_, err := b.record.Handle(t.Context(), shop, shopID, "G2", req)
	wantError(t, err, "look again")

	ran := b.result("G1", api.BasisRan, api.CheckConfirmed)
	ran.Evidence = []string{shot}

	_, err = b.record.Handle(t.Context(), shop, shopID, "G1", ran)
	wantError(t, err, "a result needs")

	// No command shows what only somebody can see or start.
	for _, id := range []string{"G2", "G3"} {
		_, err = b.record.Handle(t.Context(), shop, shopID, id, b.result(id, api.BasisRan, api.CheckConfirmed))
		wantError(t, err, "only a local row")
	}

	// The owner's word does not come this way.
	_, err = b.record.Handle(t.Context(), shop, shopID, "G3", b.result("G3", api.BasisOwner, api.CheckConfirmed))
	wantError(t, err, "a result needs")
}

func TestPass_OnWhatThePanelShowed(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	req := api.PassCheckRequest{
		Folder: b.repo, Fingerprint: b.read().Fingerprint, Identity: b.row("G3").Identity, Outcome: api.CheckConfirmed, Reason: "bought it",
	}

	for says, change := range map[string]func(*api.PassCheckRequest){
		"say why":        func(r *api.PassCheckRequest) { r.Reason = " " },
		"a result needs": func(r *api.PassCheckRequest) { r.Outcome = api.CheckWaived },
		"was edited":     func(r *api.PassCheckRequest) { r.Identity = "other" },
		"look again":     func(r *api.PassCheckRequest) { r.Fingerprint = strings.Repeat("0", 40) },
	} {
		wrong := req
		change(&wrong)

		_, err := b.record.Pass(t.Context(), shop, shopID, "G3", wrong)
		wantError(t, err, says)
	}

	row, err := b.record.Pass(t.Context(), shop, shopID, "G3", req)
	if err != nil || row.State != api.CheckConfirmed || row.Basis != api.BasisOwner || row.Tail != "bought it" {
		t.Fatalf("pass: %+v, %v", row, err)
	}
}

// The states of a closed spec are the ones it was closed with, so a result given
// to them would be lost without a word.
func TestPass_NotOnAClosedSpec(t *testing.T) {
	t.Parallel()

	b := openBench(t)
	req := api.PassCheckRequest{
		Folder: b.repo, Fingerprint: b.read().Fingerprint, Identity: b.row("G3").Identity, Outcome: api.CheckFailed, Reason: "it is shut",
	}

	b.event(domain.EventSpecDoneAccepted, "", domain.SpecDoneAcceptedData{SpecID: shopID, Folder: b.repo, Closed: true, InDone: true})
	b.reword("step: developer\nstatus: doing", "step: done\nstatus: done")

	_, err := b.record.Pass(t.Context(), shop, shopID, "G3", req)
	wantError(t, err, "the spec is closed")
}

// The log keeps everything for good, so nobody's words bring a secret into it.
func TestRecord_KeepsNoSecret(t *testing.T) {
	t.Parallel()

	const secret = "9f8e7d6c5b4a3928" //nolint:gosec // made up, to be looked for

	b := openBench(t)
	words := "Authorization: Bearer " + secret

	ran := b.result("G1", api.BasisRan, api.CheckFailed)
	ran.Tail = words

	seen := b.result("G2", api.BasisSeen, api.CheckConfirmed)
	seen.Tail, seen.Evidence = words, []string{b.write(".data/qa/INK-7/sign.png", "a picture")}

	for id, req := range map[string]api.RecordCheckRequest{"G1": ran, "G2": seen} {
		if row, err := b.record.Handle(t.Context(), shop, shopID, id, req); err != nil || row.Tail == "" || strings.Contains(row.Tail, secret) {
			t.Errorf("%s: %q, %v", id, row.Tail, err)
		}
	}

	row, err := b.record.Pass(t.Context(), shop, shopID, "G3", api.PassCheckRequest{
		Folder: b.repo, Fingerprint: b.read().Fingerprint, Identity: b.row("G3").Identity, Outcome: api.CheckConfirmed, Reason: words,
	})
	if err != nil || row.Tail == "" || strings.Contains(row.Tail, secret) {
		t.Errorf("the owner's reason: %q, %v", row.Tail, err)
	}

	asked, err := b.record.Waive(t.Context(), shop, shopID, "gate", api.WaiveCheckRequest{Folder: b.repo, Why: words})
	if err != nil || asked.Why == "" || strings.Contains(asked.Why, secret) || strings.Contains(fmt.Sprint(b.inbox.asked), secret) {
		t.Errorf("why to waive: %q, %v", asked.Why, err)
	}
}
