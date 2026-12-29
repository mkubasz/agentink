package runbackup_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/backups/backuptest"
	"github.com/mkubasz/agentink/internal/backups/configstore"
	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/backups/runbackup"
	"github.com/mkubasz/agentink/internal/platform/ageseal"
	"github.com/mkubasz/agentink/internal/platform/secrets"
)

const passphrase = "LEAK-CANARY-passphrase-4711"

var t0 = time.Date(2026, 12, 29, 10, 15, 0, 0, time.UTC)

// s3Settings is an enabled S3 target made of secret references (never values).
//
//nolint:gosec // references, not credentials
func s3Settings(keep int) domain.S3Settings {
	return domain.S3Settings{Enabled: true, Bucket: "b", Region: "r", AccessKey: "secret:env:A", SecretKey: "secret:env:S", Retention: domain.Retention{Keep: keep}}
}

type recorder struct {
	mu     sync.Mutex
	events []runbackup.Event
}

func (r *recorder) Publish(_ context.Context, e runbackup.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.events = append(r.events, e)

	return nil
}

type rig struct {
	h        *runbackup.Handler
	clock    *backuptest.FixedClock
	targets  map[domain.TargetKind]*backuptest.MemTarget
	events   *recorder
	history  *configstore.History
	logs     *bytes.Buffer
	snap     *backuptest.FakeSnapshotter
	settings domain.Settings
}

func newRig(t *testing.T, mutate func(*domain.Settings)) *rig {
	t.Helper()

	r := &rig{
		clock:   &backuptest.FixedClock{T: t0},
		targets: map[domain.TargetKind]*backuptest.MemTarget{domain.KindLocal: backuptest.NewMemTarget(domain.KindLocal), domain.KindS3: backuptest.NewMemTarget(domain.KindS3)},
		events:  &recorder{},
		history: configstore.NewHistory(filepath.Join(t.TempDir(), "backup-history.jsonl")),
		logs:    &bytes.Buffer{},
		snap: &backuptest.FakeSnapshotter{Files: map[string]string{
			"instance/steward.json":                       "PLAINTEXT-MARKER-steward",
			"users/owner/profiles/a/decision-graph.jsonl": "PLAINTEXT-MARKER-graph-a",
			"users/owner/profiles/b/decision-graph.jsonl": "PLAINTEXT-MARKER-graph-b",
		}, Profiles: []domain.ProfileEntry{{User: "owner", Profile: "a", Index: domain.IndexInfo{Status: domain.IndexMissing}}}},
	}

	r.settings = domain.Settings{
		Targets:    domain.Targets{Local: domain.LocalSettings{Enabled: true, Retention: domain.Retention{Keep: 7}}},
		Encryption: domain.Encryption{Key: "secret:env:BACKUP_KEY", KeyID: "main"},
	}
	if mutate != nil {
		mutate(&r.settings)
	}

	env := secrets.EnvResolver{Lookup: func(k string) (string, bool) { return passphrase, k == "BACKUP_KEY" }}

	r.h = runbackup.New(runbackup.Deps{
		Settings: func() (domain.Settings, error) {
			return r.settings.WithDefaults(), r.settings.WithDefaults().Validate()
		},
		Secrets: secrets.Mux{secrets.SchemeEnv: env},
		NewSealer: func(key []byte) (domain.Sealer, error) {
			return ageseal.NewSealer(key, ageseal.Options{WorkFactor: 10})
		},
		Targets: func(_ context.Context, k domain.TargetKind, _ domain.Settings) (domain.Target, error) {
			tg, ok := r.targets[k]
			if !ok {
				return nil, errors.New("no such target")
			}

			return tg, nil
		},
		Snapshotter: r.snap, History: r.history, Publisher: r.events, Clock: r.clock, IDs: &backuptest.SeqIDs{},
		StageDir: t.TempDir(), HubVersion: "1.2.3", Logger: slog.New(slog.NewTextHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})

	return r
}

func (r *rig) run(t *testing.T) runbackup.Result {
	t.Helper()

	res, err := r.h.Handle(context.Background(), runbackup.Command{})
	if err != nil {
		t.Fatal(err)
	}

	r.clock.Advance(time.Hour)

	return res
}

//nolint:gocyclo // one scenario read top to bottom
func TestRun_LocalOnlyWritesAVerifiableEncryptedSet(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil)
	res := r.run(t)

	if !res.OK() || len(res.Results) != 1 || res.Results[0].Target != domain.KindLocal || res.Results[0].Bytes == 0 {
		t.Fatalf("%+v", res)
	}

	ctx := context.Background()
	tg := r.targets[domain.KindLocal]

	m, err := domain.ReadManifest(ctx, tg, res.SetID)
	if err != nil {
		t.Fatal(err)
	}

	if m.Cipher.Name != "age" || m.Cipher.KeyID != "main" || m.Cipher.WrappedKey == "" || m.HubVersion != "1.2.3" || len(m.Parts) != 3 {
		t.Fatalf("%+v", m)
	}

	if err := domain.VerifyStored(ctx, tg, m.ID, m.Parts); err != nil {
		t.Fatal(err)
	}

	// no object holds the plain text, on the local target too (Q3 = C)
	for _, key := range tg.Keys() {
		rc, _ := tg.Get(ctx, key)
		raw, _ := io.ReadAll(rc)
		_ = rc.Close()

		if bytes.Contains(raw, []byte("PLAINTEXT-MARKER")) && !strings.HasSuffix(key, "manifest.json") {
			t.Errorf("%s holds plain text", key)
		}
	}

	assertOpensWithThePassphrase(t, tg, m)

	if r.snap.Closed != 1 {
		t.Fatalf("snapshot closed %d times", r.snap.Closed)
	}
}

func TestRun_OneFailingTargetDoesNotFailTheOthers(t *testing.T) {
	t.Parallel()

	r := newRig(t, func(s *domain.Settings) {
		s.Targets.S3 = s3Settings(0)
	})
	r.targets[domain.KindS3].FailPut = func(key string) error {
		if strings.HasSuffix(key, "decision-graph.jsonl.age") {
			return errors.New("connection reset")
		}

		return nil
	}

	res := r.run(t)

	if res.OK() || len(res.Results) != 2 || !res.Results[0].OK || res.Results[1].OK || !strings.Contains(res.Results[1].Error, "connection reset") {
		t.Fatalf("%+v", res)
	}

	if _, err := domain.ReadManifest(context.Background(), r.targets[domain.KindLocal], res.SetID); err != nil {
		t.Fatalf("the healthy target has no set: %v", err)
	}

	// the failing target holds no committed set: the manifest goes last
	if sets, _ := domain.ListSets(context.Background(), r.targets[domain.KindS3]); len(sets) != 0 {
		t.Fatalf("the failing target lists a set: %v", sets)
	}

	recs, _, _ := r.history.Load()
	if len(recs) != 1 || recs[0].OK() || len(recs[0].Results) != 2 {
		t.Fatalf("history %+v", recs)
	}
}

func TestRun_RetentionIsPerTarget(t *testing.T) {
	t.Parallel()

	r := newRig(t, func(s *domain.Settings) {
		s.Targets.Local.Retention.Keep = 3
		s.Targets.S3 = s3Settings(5)
	})

	var last runbackup.Result

	for range 8 {
		last = r.run(t)
	}

	ctx := context.Background()

	local, _ := domain.ListSets(ctx, r.targets[domain.KindLocal])
	remote, _ := domain.ListSets(ctx, r.targets[domain.KindS3])

	if len(local) != 3 || len(remote) != 5 {
		t.Fatalf("local %d (want 3), s3 %d (want 5)", len(local), len(remote))
	}

	if local[0].ID != last.SetID {
		t.Fatalf("the newest set was pruned: %v vs %s", local[0].ID, last.SetID)
	}

	// nothing of a pruned set is left behind
	for _, k := range r.targets[domain.KindLocal].Keys() {
		if !strings.HasPrefix(k, string(local[0].ID)) && !strings.HasPrefix(k, string(local[1].ID)) && !strings.HasPrefix(k, string(local[2].ID)) {
			t.Errorf("orphan object %s", k)
		}
	}

	if last.Results[0].Pruned != 1 {
		t.Fatalf("pruned %d", last.Results[0].Pruned)
	}
}

func TestRun_AnIncompleteSetFromACrashIsCleanedUp(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil)
	ctx := context.Background()

	_ = r.targets[domain.KindLocal].Put(ctx, "20261201T000000Z-deadbe/instance/x.age", strings.NewReader("half"))

	r.run(t)

	if inc, _ := domain.IncompleteSets(ctx, r.targets[domain.KindLocal]); len(inc) != 0 {
		t.Fatalf("left %v", inc)
	}
}

func TestRun_NoKeyNoSet(t *testing.T) {
	t.Parallel()

	r := newRig(t, func(s *domain.Settings) { s.Encryption.Key = "secret:env:MISSING" })

	_, err := r.h.Handle(context.Background(), runbackup.Command{})
	if !errors.Is(err, secrets.ErrUnavailable) || !strings.Contains(err.Error(), "no set is written") {
		t.Fatalf("%v", err)
	}

	if keys := r.targets[domain.KindLocal].Keys(); len(keys) != 0 {
		t.Fatalf("a set was written without a key: %v", keys)
	}

	recs, _, _ := r.history.Load()
	if len(recs) != 1 || recs[0].Error == "" || recs[0].OK() {
		t.Fatalf("history %+v", recs)
	}

	if len(r.events.events) != 2 || r.events.events[1].EventType() != "BackupFailed" {
		t.Fatalf("events %+v", r.events.events)
	}

	if st := r.h.State(); st.Phase != domain.RunFailed {
		t.Fatalf("state %+v", st)
	}

	// a failed run frees the next one
	if _, err := r.h.Handle(context.Background(), runbackup.Command{}); errors.Is(err, domain.ErrRunInProgress) {
		t.Fatal("a failed run blocked the next")
	}
}

func TestRun_AShortPassphraseIsRefusedLoudly(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil)
	h := runbackup.New(runbackup.Deps{
		Settings: func() (domain.Settings, error) { return r.settings.WithDefaults(), nil },
		Secrets:  secrets.EnvResolver{Lookup: func(string) (string, bool) { return "short", true }},
		NewSealer: func(key []byte) (domain.Sealer, error) {
			return ageseal.NewSealer(key, ageseal.Options{WorkFactor: 10})
		},
		Targets: func(context.Context, domain.TargetKind, domain.Settings) (domain.Target, error) {
			return r.targets[domain.KindLocal], nil
		},
		Snapshotter: r.snap, Clock: r.clock, IDs: &backuptest.SeqIDs{}, StageDir: t.TempDir(),
	})

	_, err := h.Handle(context.Background(), runbackup.Command{})
	if !errors.Is(err, ageseal.ErrWeakPassphrase) || strings.Contains(err.Error(), "short\"") {
		t.Fatalf("%v", err)
	}
}

func TestRun_NoSecretReachesAnyOutput(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil)
	res := r.run(t)

	ctx := context.Background()

	var seen strings.Builder

	for _, k := range r.targets[domain.KindLocal].Keys() {
		rc, _ := r.targets[domain.KindLocal].Get(ctx, k)
		raw, _ := io.ReadAll(rc)
		_ = rc.Close()

		seen.Write(raw)
	}

	for _, e := range r.events.events {
		raw, _ := json.Marshal(e)
		seen.Write(raw)
	}

	hist, _ := json.Marshal(func() []domain.RunRecord { recs, _, _ := r.history.Load(); return recs }())
	seen.Write(hist)
	seen.WriteString(r.logs.String())

	if raw, err := json.Marshal(res); err == nil {
		seen.Write(raw)
	}

	if strings.Contains(seen.String(), passphrase) {
		t.Fatal("the passphrase reached a stored object, an event, the history, the manifest, a log line or a result")
	}

	if !strings.Contains(r.logs.String(), "backup written") {
		t.Fatal("the run logged nothing, so the log check proves nothing")
	}
}

type blockingSnapshotter struct {
	entered chan struct{}
	release chan struct{}
}

func (b blockingSnapshotter) Snapshot(context.Context, domain.SnapshotRequest) (*domain.Snapshot, error) {
	close(b.entered)
	<-b.release

	return &domain.Snapshot{Parts: []domain.StagedPart{{Path: "instance/a.json", Kind: domain.PartFile, Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("a")), nil }}}}, nil
}

func TestRun_OnlyOneRunAtATime(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil)
	block := blockingSnapshotter{entered: make(chan struct{}), release: make(chan struct{})}

	h := runbackup.New(runbackup.Deps{
		Settings: func() (domain.Settings, error) { return r.settings.WithDefaults(), nil },
		Secrets:  secrets.EnvResolver{Lookup: func(string) (string, bool) { return passphrase, true }},
		NewSealer: func(key []byte) (domain.Sealer, error) {
			return ageseal.NewSealer(key, ageseal.Options{WorkFactor: 10})
		},
		Targets: func(context.Context, domain.TargetKind, domain.Settings) (domain.Target, error) {
			return r.targets[domain.KindLocal], nil
		},
		Snapshotter: block, Clock: r.clock, IDs: &backuptest.SeqIDs{}, StageDir: t.TempDir(),
	})

	done := make(chan error, 1)

	go func() {
		_, err := h.Handle(context.Background(), runbackup.Command{})
		done <- err
	}()

	<-block.entered

	if _, err := h.Handle(context.Background(), runbackup.Command{}); !errors.Is(err, domain.ErrRunInProgress) {
		t.Fatalf("second run: %v", err)
	}

	close(block.release)

	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRun_NamedTargetMustBeEnabled(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil)

	if _, err := r.h.Handle(context.Background(), runbackup.Command{Targets: []domain.TargetKind{domain.KindS3}}); !errors.Is(err, domain.ErrUnknownTarget) {
		t.Fatalf("%v", err)
	}
}

func TestEvents_MatchTheirContracts(t *testing.T) {
	t.Parallel()

	r := newRig(t, func(s *domain.Settings) {
		s.Targets.S3 = s3Settings(0)
	})
	r.targets[domain.KindS3].FailCheck = errors.New("unreachable")
	r.run(t)

	r2 := newRig(t, func(s *domain.Settings) { s.Encryption.Key = "secret:env:MISSING" })
	_, _ = r2.h.Handle(context.Background(), runbackup.Command{})

	contract := map[string]string{
		"BackupStarted": "backups/events/v1/backup-started", "BackupFinished": "backups/events/v1/backup-finished", "BackupFailed": "backups/events/v1/backup-failed",
	}

	n := 0

	for _, e := range append(append([]runbackup.Event{}, r.events.events...), r2.events.events...) {
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}

		if err := contracts.Validate(contract[e.EventType()], raw); err != nil {
			t.Errorf("%s does not match its contract: %v\n%s", e.EventType(), err, raw)
		}

		n++
	}

	if n != 4 {
		t.Fatalf("validated %d events", n)
	}
}

func TestManifestOfARunMatchesItsContract(t *testing.T) {
	t.Parallel()

	r := newRig(t, nil)
	res := r.run(t)

	rc, err := r.targets[domain.KindLocal].Get(context.Background(), domain.ManifestKey(res.SetID))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rc.Close() }()

	raw, _ := io.ReadAll(rc)
	if err := contracts.Validate("backups/manifest/v1/manifest", raw); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
}

// assertOpensWithThePassphrase: the owner can open every part with the passphrase and the manifest alone, and the hashes match.
func assertOpensWithThePassphrase(t *testing.T, tg *backuptest.MemTarget, m domain.Manifest) {
	t.Helper()

	ctx := context.Background()

	opener, err := ageseal.OpenSet([]byte(passphrase), m.Cipher.WrappedKey)
	if err != nil {
		t.Fatal(err)
	}

	for _, p := range m.Parts {
		rc, _ := tg.Get(ctx, domain.ObjectKey(m.ID, p))

		plain, err := opener.Open(rc)
		if err != nil {
			t.Fatal(err)
		}

		body, _ := io.ReadAll(plain)
		_ = rc.Close()

		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != p.PlainSHA256 || int64(len(body)) != p.PlainSize || !strings.HasPrefix(string(body), "PLAINTEXT-MARKER") {
			t.Errorf("%s: plain mismatch %q", p.Path, body)
		}
	}

	if _, err := ageseal.OpenSet([]byte("some other passphrase"), m.Cipher.WrappedKey); !errors.Is(err, ageseal.ErrWrongKey) {
		t.Fatalf("a wrong passphrase opened the set: %v", err)
	}
}
