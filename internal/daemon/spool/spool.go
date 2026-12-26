// Package spool keeps what the hub has not confirmed yet, one file an item, in
// the order it was made; it survives a crash of the daemon and of the machine
// (ADR 0022).
package spool

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// What the hub says of an item, and the item that stands in for another.
const (
	stateAccepted  = "accepted"
	stateDuplicate = "duplicate"
	stateRefused   = "refused"

	kindSkipped = "skipped"
	kindUnknown = "unknown"
)

// setAsideAfter is how many replies in a row may end before one item.
const setAsideAfter = 6

// KindActivity is the kind of an item the spool lets go first when it is full.
const KindActivity = "activity"

// KindGap is the record that stands in for activity the full spool let go.
const KindGap = "gap"

// DefaultSpoolLimit is how much the spool holds before the oldest activity goes.
const DefaultSpoolLimit = 256 << 20

// Gap says how many activity entries went, and from when to when (ADR 0022: a
// spool over its size lets the oldest activity go, and nothing else).
type Gap struct {
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	Count int       `json:"count"`
}

const gapKey = "gap"

const (
	itemExt    = ".item"
	noteExt    = ".json"
	asideExt   = ".aside"
	reasonHub  = "hub error"
	seqDigits  = 20 // of the largest uint64, so that names sort as numbers do
	maxRefused = 200
)

// Errors of the spool.
var (
	ErrTooLarge  = errors.New("daemon: the item is over its limit")
	ErrNoRefused = errors.New("daemon: no such refused item")
)

// Spool keeps what the hub has not confirmed yet, one file an item, in the order
// it was made. It survives a crash of the daemon and of the machine (ADR 0022).
type Spool struct {
	dir     string
	refused string
	now     func() time.Time

	mu      sync.Mutex
	epoch   string // of this process, made with its first item
	next    uint64
	entries []*entry
	notes   map[string]refusedRecord // of the refused items, by name
	single  bool                     // the hub found a batch too large: one item at a time until it passes

	blocked *entry // the item the last replies ended before
	ended   int    // how many did, in a row

	limit int64 // bytes on the disk before the oldest activity goes
	size  int64

	wake chan struct{}
	told func(item *hostpb.Item, reason string) // of a refused item, and of one sent again ("")
}

// OnTold is told, under the spool's lock, of each item the hub refused and of
// each refused item sent again.
func (s *Spool) OnTold(fn func(item *hostpb.Item, reason string)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.told = fn
}

// entry is an item on the disk.
type entry struct {
	epoch string
	n     uint64
	key   string // an unsent item with the same key is replaced
	sent  bool   // it left this machine at least once, or may have
	aside bool   // `skipped` goes out in its place
	size  int64
	kind  string // empty until it is read: an item of an earlier process
	at    string
}

func (e *entry) name() string { return fmt.Sprintf("%s-%0*d", e.epoch, seqDigits, e.n) }

func (e *entry) is(seq *hostpb.Seq) bool { return e.epoch == seq.GetEpoch() && e.n == seq.GetN() }

// refusedRecord is the note beside a refused item.
type refusedRecord struct {
	Kind    string    `json:"kind"`
	Project string    `json:"project,omitempty"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

// OpenSpool reads the spool under dataDir.
func OpenSpool(dataDir string, now func() time.Time) (*Spool, error) {
	if now == nil {
		now = time.Now
	}

	s := &Spool{
		dir: filepath.Join(dataDir, "host", "spool"), refused: filepath.Join(dataDir, "host", "refused"),
		now: now, next: 1, wake: make(chan struct{}, 1), notes: map[string]refusedRecord{}, limit: DefaultSpoolLimit,
	}

	for _, dir := range []string{s.dir, s.refused} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("daemon: spool: %w", err)
		}
	}

	files, err := os.ReadDir(s.dir) // sorted by name, which is by epoch and number
	if err != nil {
		return nil, fmt.Errorf("daemon: spool: %w", err)
	}

	aside := map[string]bool{}

	for _, f := range files {
		if name, ok := strings.CutSuffix(f.Name(), asideExt); ok {
			aside[name] = true
		}
	}

	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), itemExt)
		if !ok {
			continue
		}

		epoch, n, ok := parseName(name)
		if !ok {
			return nil, fmt.Errorf("daemon: spool: %s is not an item", f.Name())
		}

		var size int64
		if info, err := f.Info(); err == nil {
			size = info.Size()
		}

		// Nobody knows whether the process before this one sent it.
		s.entries = append(s.entries, &entry{epoch: epoch, n: n, sent: true, aside: aside[name], size: size})
		s.size += size
	}

	s.signal()

	return s, s.loadNotes()
}

// loadNotes reads the notes of the refused items. One without its item is what a
// crash left in the middle of a move: the item is in the spool, and the note says
// nothing any more.
func (s *Spool) loadNotes() error {
	files, err := filepath.Glob(filepath.Join(s.refused, "*"+noteExt))
	if err != nil {
		return fmt.Errorf("daemon: refused: %w", err)
	}

	for _, path := range files {
		name := strings.TrimSuffix(filepath.Base(path), noteExt)

		if _, err := os.Stat(filepath.Join(s.refused, name+itemExt)); errors.Is(err, fs.ErrNotExist) {
			if err := s.drop(path); err != nil {
				return err
			}

			continue
		}

		raw, err := os.ReadFile(path) //nolint:gosec // a file of the daemon's own directory
		if err != nil {
			return fmt.Errorf("daemon: refused: %w", err)
		}

		var r refusedRecord
		if err := json.Unmarshal(raw, &r); err != nil {
			r = refusedRecord{Kind: kindUnknown, Reason: "the note of the item is damaged", At: s.now().UTC()}
		}

		s.notes[name] = r
	}

	return nil
}

func parseName(name string) (epoch string, n uint64, ok bool) {
	epoch, digits, found := strings.Cut(name, "-")
	n, err := strconv.ParseUint(digits, 10, 64)

	return epoch, n, found && err == nil
}

// Add stores an item and returns its number. An item with the same key that was
// never sent goes: the newer one says all it said. An empty key replaces nothing.
func (s *Spool) Add(item *hostpb.Item, key string) (*hostpb.Seq, error) {
	if err := checkSize(item); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.add(item, key)
}

func (s *Spool) add(item *hostpb.Item, key string) (*hostpb.Seq, error) {
	if s.epoch == "" {
		// Behind what waits, whatever the clock says: the next start sorts by epoch.
		last := ""
		if len(s.entries) > 0 {
			last = s.entries[len(s.entries)-1].epoch
		}

		s.epoch = eventlog.NewIDAfter(last, s.now())
	}

	// Taken at once: a sweep below adds its gap record in between. Numbers may have holes.
	e := &entry{epoch: s.epoch, n: s.next, key: key, kind: item.GetKind()}
	s.next++

	stored, _ := proto.Clone(item).(*hostpb.Item)
	stored.Seq = &hostpb.Seq{Epoch: e.epoch, N: e.n}

	if stored.GetAt() == "" {
		stored.At = s.now().UTC().Format(api.HostTime)
	}

	raw, err := proto.Marshal(stored)
	if err != nil {
		return nil, fmt.Errorf("daemon: spool: %w", err)
	}

	e.size, e.at = int64(len(raw)), stored.GetAt()

	if dropped, err := s.makeRoom(e); dropped || err != nil {
		return nil, err
	}

	if err := atomicfile.Write(s.path(e, itemExt), raw); err != nil {
		return nil, fmt.Errorf("daemon: spool: %w", err)
	}

	replaced := s.replace(key)

	s.entries = append(s.entries, e)
	s.size += e.size
	s.signal()

	if e.kind != KindGap && s.over(0) {
		replaced = errors.Join(replaced, s.sweep(0))
	}

	return stored.GetSeq(), replaced
}

// replace takes away the unsent items of a key: a new one stands in their place.
func (s *Spool) replace(key string) error {
	if key == "" {
		return nil
	}

	var err error

	for _, old := range slices.Clone(s.entries) {
		if old.key == key && !old.sent {
			err = errors.Join(err, s.remove(old))
		}
	}

	return err
}

// makeRoom sweeps old activity for a new activity item over the limit. When no room
// is left the item is dropped, and only counted in the gap.
func (s *Spool) makeRoom(e *entry) (dropped bool, err error) {
	if e.kind != KindActivity || !s.over(e.size) {
		return false, nil
	}

	if err := s.sweep(e.size); err != nil {
		return true, err
	}

	if !s.over(e.size) {
		return false, nil
	}

	return true, s.widenGap(Gap{From: parseAt(e.at), To: parseAt(e.at), Count: 1})
}

// SetLimit changes how many bytes the spool holds before the oldest activity goes.
func (s *Spool) SetLimit(bytes int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.limit = bytes
}

// Size is how many bytes the items take on the disk.
func (s *Spool) Size() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.size
}

func (s *Spool) over(more int64) bool { return s.limit > 0 && s.size+more > s.limit }

// sweep lets the oldest activity go until there is room for more and an eighth of
// the limit besides, so that it does not run at every item. One gap record stands
// in for what went. Every other kind stays.
func (s *Spool) sweep(more int64) error {
	var (
		gap  Gap
		errs error
	)

	for _, e := range slices.Clone(s.entries) {
		if s.size+more <= s.limit-s.limit/8 {
			break
		}

		if s.kindOf(e) != KindActivity || e.aside {
			continue
		}

		at := parseAt(e.at)
		if gap.Count == 0 || at.Before(gap.From) {
			gap.From = at
		}

		if at.After(gap.To) {
			gap.To = at
		}

		gap.Count++

		errs = errors.Join(errs, s.remove(e))
	}

	if gap.Count == 0 {
		return errs
	}

	return errors.Join(errs, s.widenGap(gap))
}

// kindOf reads the kind of an item that an earlier process stored.
func (s *Spool) kindOf(e *entry) string {
	if e.kind != "" {
		return e.kind
	}

	raw, err := os.ReadFile(s.path(e, itemExt))
	if err != nil {
		return ""
	}

	item := &hostpb.Item{}
	if proto.Unmarshal(raw, item) != nil {
		return ""
	}

	e.kind, e.at = item.GetKind(), item.GetAt()

	return e.kind
}

// widenGap adds to the gap record that was not sent yet, or starts a new one.
func (s *Spool) widenGap(more Gap) error {
	gap := more

	for _, e := range s.entries {
		if e.key != gapKey || e.sent {
			continue
		}

		if old, ok := s.readGap(e); ok {
			gap.Count += old.Count

			if old.From.Before(gap.From) {
				gap.From = old.From
			}

			if old.To.After(gap.To) {
				gap.To = old.To
			}
		}
	}

	payload, err := json.Marshal(gap)
	if err != nil {
		return fmt.Errorf("daemon: spool: %w", err)
	}

	_, err = s.add(&hostpb.Item{Kind: KindGap, Payload: payload}, gapKey)

	return err
}

func (s *Spool) readGap(e *entry) (Gap, bool) {
	raw, err := os.ReadFile(s.path(e, itemExt))
	if err != nil {
		return Gap{}, false
	}

	item := &hostpb.Item{}
	if proto.Unmarshal(raw, item) != nil {
		return Gap{}, false
	}

	var g Gap

	return g, json.Unmarshal(item.GetPayload(), &g) == nil
}

func parseAt(at string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return time.Time{}
	}

	return t.UTC()
}

func checkSize(item *hostpb.Item) error {
	parts := len(item.GetPayload()) + len(item.GetText()) + len(item.GetBase())
	if max(len(item.GetPayload()), len(item.GetText()), len(item.GetBase())) > grpcapi.MaxPartBytes ||
		proto.Size(item)-parts > grpcapi.MaxRestBytes-maxSeqBytes {
		return fmt.Errorf("%w: %s", ErrTooLarge, item.GetKind())
	}

	return nil
}

// maxSeqBytes is room for the number and the time, which Add fills in.
const maxSeqBytes = 128

// Batch returns the items to send next, in order: at most 200 and 2 MiB, or one.
// An item that was set aside goes as `skipped` under its own number.
func (s *Spool) Batch() ([]*hostpb.Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var (
		out   []*hostpb.Item
		total int
	)

	for _, e := range slices.Clone(s.entries) {
		item, err := s.load(e)
		if err != nil {
			return nil, err
		}

		if item == nil {
			continue
		}

		size := proto.Size(item)
		if len(out) > 0 && (s.single || len(out) == grpcapi.MaxBatchItems || total+size > grpcapi.MaxBatchBytes) {
			break
		}

		e.sent = true
		total += size

		out = append(out, item)
	}

	return out, nil
}

// load reads an item; one whose file is damaged leaves the queue, since nothing
// can be sent in its place and the numbers may have holes.
func (s *Spool) load(e *entry) (*hostpb.Item, error) {
	raw, err := os.ReadFile(s.path(e, itemExt))
	if err != nil {
		return nil, fmt.Errorf("daemon: spool: %w", err)
	}

	item := &hostpb.Item{}
	if err := proto.Unmarshal(raw, item); err != nil || !e.is(item.GetSeq()) {
		return nil, s.refuse(e, &hostpb.Item{Kind: kindUnknown}, "the file of the item is damaged")
	}

	if !e.aside {
		return item, nil
	}

	payload, err := json.Marshal(map[string]string{"kind": item.GetKind(), "mission_id": item.GetMissionId(), "reason": reasonHub})
	if err != nil {
		return nil, fmt.Errorf("daemon: spool: %w", err)
	}

	return &hostpb.Item{Seq: item.GetSeq(), Kind: kindSkipped, At: item.GetAt(), Payload: payload}, nil
}

// Settle takes the hub's reply to a batch: a result for each item up to the one
// that failed. Only a reply counts; a call that failed says nothing of an item. An
// item whose result cannot be stored stays, and does not keep the others.
func (s *Spool) Settle(batch []*hostpb.Item, results []*hostpb.ItemResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	settled := min(len(results), len(batch))

	var failed error

	for i := range settled {
		e := s.find(batch[i].GetSeq())
		if e == nil {
			continue
		}

		if !e.is(results[i].GetSeq()) {
			return errors.Join(failed, fmt.Errorf("daemon: the hub answered about %v, not %s", results[i].GetSeq(), e.name()))
		}

		failed = errors.Join(failed, s.settle(e, results[i]))
	}

	if settled == len(batch) {
		s.blocked, s.ended, s.single = nil, 0, false

		return failed
	}

	return errors.Join(failed, s.stuck(s.find(batch[settled].GetSeq())))
}

func (s *Spool) settle(e *entry, r *hostpb.ItemResult) error {
	switch r.GetState() {
	case stateAccepted, stateDuplicate:
		if !e.aside {
			return s.remove(e)
		}

		return s.refuseStored(e, reasonHub)
	case stateRefused:
		return s.refuseStored(e, r.GetReason())
	default:
		return fmt.Errorf("daemon: the hub answered %q, which this version does not know", r.GetState())
	}
}

// stuck counts the replies that ended before an item. After six the item is set
// aside, on the disk, so that a lost reply or a restart does not forget it. When
// the hub cannot take even `skipped`, the hub is ill and the item stays.
func (s *Spool) stuck(e *entry) error {
	if e == nil {
		return nil
	}

	if s.blocked != e {
		s.blocked, s.ended = e, 0
	}

	s.ended++

	if e.aside {
		s.ended = 0
		e.aside = false

		return s.drop(s.path(e, asideExt))
	}

	if s.ended < setAsideAfter {
		return nil
	}

	if err := atomicfile.Write(s.path(e, asideExt), nil); err != nil {
		return fmt.Errorf("daemon: spool: %w", err)
	}

	s.ended, e.aside = 0, true

	return nil
}

// TooLarge takes the hub's refusal of a whole batch. From then on the items go
// one by one; a single one that is too large is refused here.
func (s *Spool) TooLarge(batch []*hostpb.Item) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(batch) > 1 {
		s.single = true

		return nil
	}

	for _, item := range batch {
		if e := s.find(item.GetSeq()); e != nil {
			return s.refuseStored(e, "too large for the hub")
		}
	}

	return nil
}

// Refuse moves one stored item to the refused ones with the hub's reason, as the
// hub's own refusal of it does. An item that is not there is no error.
func (s *Spool) Refuse(seq *hostpb.Seq, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	e := s.find(seq)
	if e == nil {
		return nil
	}

	return s.refuseStored(e, reason)
}

func (s *Spool) refuseStored(e *entry, reason string) error {
	raw, err := os.ReadFile(s.path(e, itemExt))
	if err != nil {
		return fmt.Errorf("daemon: spool: %w", err)
	}

	item := &hostpb.Item{}
	if err := proto.Unmarshal(raw, item); err != nil {
		return fmt.Errorf("daemon: spool: %w", err)
	}

	return s.refuse(e, item, reason)
}

// refuse moves an item to the refused ones. The note is written first: an item
// without one would be invisible.
func (s *Spool) refuse(e *entry, item *hostpb.Item, reason string) error {
	note := refusedRecord{Kind: item.GetKind(), Project: item.GetProject(), Reason: reason, At: s.now().UTC()}

	raw, err := json.Marshal(note)
	if err != nil {
		return fmt.Errorf("daemon: spool: %w", err)
	}

	if err := atomicfile.Write(filepath.Join(s.refused, e.name()+noteExt), raw); err != nil {
		return fmt.Errorf("daemon: spool: %w", err)
	}

	if err := os.Rename(s.path(e, itemExt), filepath.Join(s.refused, e.name()+itemExt)); err != nil {
		return fmt.Errorf("daemon: spool: %w", err)
	}

	s.notes[e.name()] = note

	if s.told != nil {
		s.told(item, reason)
	}

	return s.forget(e)
}

func (s *Spool) remove(e *entry) error {
	if err := s.drop(s.path(e, itemExt)); err != nil {
		return err
	}

	return s.forget(e)
}

func (s *Spool) forget(e *entry) error {
	if slices.Contains(s.entries, e) {
		s.size -= e.size
	}

	s.entries = slices.DeleteFunc(s.entries, func(x *entry) bool { return x == e })

	if e.aside {
		return s.drop(s.path(e, asideExt))
	}

	return nil
}

func (s *Spool) drop(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("daemon: spool: %w", err)
	}

	return nil
}

func (s *Spool) path(e *entry, ext string) string { return filepath.Join(s.dir, e.name()+ext) }

func (s *Spool) find(seq *hostpb.Seq) *entry {
	for _, e := range s.entries {
		if e.is(seq) {
			return e
		}
	}

	return nil
}

func (s *Spool) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Wake gets a value when an item was added.
func (s *Spool) Wake() <-chan struct{} { return s.wake }

// Waiting counts the items the hub has not confirmed.
func (s *Spool) Waiting() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.entries)
}

// Each calls fn for every item of the kinds the spool holds, then for every refused
// one with the hub's reason. Only those items are read, and a kind once read is
// kept. An item whose file cannot be read is left out. fn runs under the spool's
// lock.
func (s *Spool) Each(kinds []string, fn func(item *hostpb.Item, refusal string)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	read := func(path string) (*hostpb.Item, bool) {
		raw, err := os.ReadFile(path) //nolint:gosec // in the daemon's own data directory
		item := &hostpb.Item{}

		return item, err == nil && proto.Unmarshal(raw, item) == nil
	}

	for _, e := range s.entries {
		if !slices.Contains(kinds, s.kindOf(e)) {
			continue
		}

		if item, ok := read(s.path(e, itemExt)); ok {
			fn(item, "")
		}
	}

	for name, note := range s.notes {
		if !slices.Contains(kinds, note.Kind) {
			continue
		}

		if item, ok := read(filepath.Join(s.refused, name+itemExt)); ok {
			fn(item, cmp.Or(note.Reason, stateRefused))
		}
	}
}

// DropRefused takes away the refused items of a kind that match: none of them can
// be sent again. The item goes first: a note without its item is taken away at
// the next start.
func (s *Spool) DropRefused(kind string, match func(item *hostpb.Item) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var failed error

	for _, name := range slices.Sorted(maps.Keys(s.notes)) {
		if s.notes[name].Kind != kind {
			continue
		}

		path := filepath.Join(s.refused, name)

		raw, err := os.ReadFile(path + itemExt) //nolint:gosec // in the daemon's own data directory
		item := &hostpb.Item{}

		if err != nil || proto.Unmarshal(raw, item) != nil || !match(item) {
			continue
		}

		if err := s.drop(path + itemExt); err != nil {
			failed = errors.Join(failed, err)

			continue
		}

		delete(s.notes, name)
		failed = errors.Join(failed, s.drop(path+noteExt))
	}

	return failed
}

// Refused lists the refused items, the newest 200, oldest first.
func (s *Spool) Refused() []*hostpb.Refused {
	s.mu.Lock()
	defer s.mu.Unlock()

	ids := slices.Sorted(maps.Keys(s.notes))
	ids = ids[max(0, len(ids)-maxRefused):]
	out := make([]*hostpb.Refused, 0, len(ids))

	for _, id := range ids {
		r := s.notes[id]
		out = append(out, &hostpb.Refused{Id: id, Kind: r.Kind, Reason: r.Reason, At: r.At.Format(api.HostTime)})
	}

	return out
}

// Retry puts a refused item back as a new one, with a new number.
func (s *Spool) Retry(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.notes[id]; !ok {
		return fmt.Errorf("%w: %q", ErrNoRefused, id)
	}

	path := filepath.Join(s.refused, id)

	raw, err := os.ReadFile(path + itemExt) //nolint:gosec // the id is one of the daemon's own
	if errors.Is(err, fs.ErrNotExist) {
		// The owner took it away by hand. The hub hears of it with the next push.
		delete(s.notes, id)
		s.signal()

		return errors.Join(fmt.Errorf("%w: %q", ErrNoRefused, id), s.drop(path+noteExt))
	}

	if err != nil {
		return fmt.Errorf("daemon: refused: %w", err)
	}

	item := &hostpb.Item{}
	if err := proto.Unmarshal(raw, item); err != nil {
		return fmt.Errorf("daemon: %s cannot be sent again, its file is damaged: %w", id, err)
	}

	if _, err := s.add(item, ""); err != nil {
		return err
	}

	if s.told != nil {
		s.told(item, "")
	}

	// The note goes last: without the item it says nothing, and the next start
	// takes it away.
	if err := s.drop(path + itemExt); err != nil {
		return err
	}

	delete(s.notes, id)

	return s.drop(path + noteExt)
}

// RetryProject puts every refused item of a project back and counts them. One that
// cannot go does not keep the others here.
func (s *Spool) RetryProject(project string) (int, error) {
	s.mu.Lock()

	var ids []string

	for _, id := range slices.Sorted(maps.Keys(s.notes)) {
		if s.notes[id].Project == project {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()

	var (
		n      int
		failed error
	)

	for _, id := range ids {
		err := s.Retry(id)

		switch {
		case err == nil:
			n++
		case !errors.Is(err, ErrNoRefused): // else it is gone
			failed = errors.Join(failed, err)
		}
	}

	if failed != nil {
		return n, fmt.Errorf("daemon: %d sent again, others not: %w", n, failed)
	}

	return n, nil
}

// Holds is true while the item with this number waits for the hub.
func (s *Spool) Holds(seq *hostpb.Seq) bool {
	if seq == nil {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.find(seq) != nil
}
