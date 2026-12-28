package migrate_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/migrate"
)

const (
	eventWorldSelected = "WorldSelected"
	worldEdo           = "edo"
	worldForest        = "forest"
	worldRome          = "rome"
)

var rules = migrate.WorldRules{
	EventType: eventWorldSelected,
	Normalize: func(raw string) (string, bool) {
		switch strings.ToLower(raw) {
		case worldForest, worldEdo, worldRome:
			return strings.ToLower(raw), true
		case "japan":
			return worldEdo, true
		}

		return "", false
	},
}

func sel(id, world string, at time.Time) eventlog.Envelope {
	return eventlog.Envelope{ID: id, Type: eventWorldSelected, At: at, Project: "hub", Data: []byte(`{"world":"` + world + `"}`)}
}

func TestDeriveWorld(t *testing.T) {
	t.Parallel()

	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	other := eventlog.Envelope{ID: "d1", Type: "DeviceRegistered", At: t0.Add(time.Hour), Data: []byte(`{"world":"forest"}`)}

	cases := []struct {
		name   string
		events []eventlog.Envelope
		want   string
		fromIn bool
		skip   int
	}{
		{"no events uses the fallback", nil, worldRome, false, 0},
		{"only other events", []eventlog.Envelope{other}, worldRome, false, 0},
		{"last selection wins", []eventlog.Envelope{sel("a", worldForest, t0), other, sel("b", worldEdo, t0.Add(time.Minute))}, worldEdo, true, 0},
		{"older event later in the file does not win", []eventlog.Envelope{sel("a", worldForest, t0.Add(time.Minute)), sel("b", worldEdo, t0)}, worldForest, true, 0},
		{"tie goes to the later line", []eventlog.Envelope{sel("a", worldForest, t0), sel("b", worldEdo, t0)}, worldEdo, true, 0},
		{"alias is normalized", []eventlog.Envelope{sel("a", "japan", t0)}, worldEdo, true, 0},
		{"unknown world is skipped, earlier one stands", []eventlog.Envelope{sel("a", worldForest, t0), sel("b", "mars", t0.Add(time.Minute))}, worldForest, true, 1},
		{"only invalid events give the fallback", []eventlog.Envelope{sel("a", "mars", t0), {Type: eventWorldSelected, Data: []byte(`nope`)}, {Type: eventWorldSelected}}, worldRome, false, 3},
	}

	for _, c := range cases {
		got := migrate.DeriveWorld(c.events, rules, worldRome)
		if got.ID != c.want || got.FromLog != c.fromIn || got.Skipped != c.skip {
			t.Errorf("%s: %+v, want %s fromLog=%v skipped=%d", c.name, got, c.want, c.fromIn, c.skip)
		}
	}
}

func writeLog(t *testing.T, path string, lines ...string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

const (
	lineForest = `{"id":"01A","type":"WorldSelected","at":"2026-01-01T00:00:00Z","project":"hub","subject":"world","rev":1,"data":{"world":"forest"}}`
	lineEdo    = `{"id":"01B","type":"WorldSelected","at":"2026-01-02T00:00:00Z","project":"hub","subject":"world","rev":2,"data":{"world":"edo"}}`
	lineDevice = `{"id":"01C","type":"DeviceRegistered","at":"2026-01-03T00:00:00Z","project":"hub","subject":"d","rev":1,"data":{}}`
)

func TestWorldFromLog(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	with := filepath.Join(dir, "with", "events.jsonl")
	writeLog(t, with, lineForest, lineDevice, lineEdo)

	if w, err := migrate.WorldFromLog(with, rules, worldRome); err != nil || w.ID != worldEdo || !w.FromLog || w.EventID != "01B" {
		t.Errorf("with selection: %+v %v", w, err)
	}

	without := filepath.Join(dir, "without", "events.jsonl")
	writeLog(t, without, lineDevice)

	if w, err := migrate.WorldFromLog(without, rules, worldRome); err != nil || w.ID != worldRome || w.FromLog {
		t.Errorf("without selection: %+v %v", w, err)
	}

	if w, err := migrate.WorldFromLog(filepath.Join(dir, "absent.jsonl"), rules, worldRome); err != nil || w.ID != worldRome {
		t.Errorf("missing log: %+v %v", w, err)
	}

	before, _ := os.ReadFile(with) //nolint:gosec // a test path
	_, _ = migrate.WorldFromLog(with, rules, worldRome)

	after, _ := os.ReadFile(with) //nolint:gosec // a test path
	if string(before) != string(after) {
		t.Error("reading the log changed it")
	}
}

func TestWorldFromLogRefusesALinkAndACorruptLog(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "real.jsonl")
	writeLog(t, target, lineEdo)

	link := filepath.Join(dir, "link.jsonl")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if _, err := migrate.WorldFromLog(link, rules, worldRome); !errors.Is(err, migrate.ErrHubLogNotFile) {
		t.Errorf("link: err = %v, want ErrHubLogNotFile", err)
	}

	bad := filepath.Join(dir, "bad.jsonl")
	writeLog(t, bad, lineForest, "not json", lineEdo)

	if _, err := migrate.WorldFromLog(bad, rules, worldRome); !errors.Is(err, eventlog.ErrCorrupt) {
		t.Errorf("corrupt: err = %v, want ErrCorrupt", err)
	}

	torn := filepath.Join(dir, "torn.jsonl")
	if err := os.WriteFile(torn, []byte(lineForest+"\n"+lineEdo[:30]), 0o600); err != nil {
		t.Fatal(err)
	}

	if w, err := migrate.WorldFromLog(torn, rules, worldRome); err != nil || w.ID != "forest" {
		t.Errorf("torn tail: %+v %v (a torn last line is skipped as the event store does)", w, err)
	}
}
