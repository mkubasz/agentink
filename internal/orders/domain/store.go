package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const storeSchemaVersion = 1

type storeFile struct {
	SchemaVersion int         `json:"schema_version"`
	Initialized   bool        `json:"initialized"`
	Orders        []api.Order `json:"orders"`
}

// Store persists Orders durably in <data>/orders.json (0700 dir, 0600 file)
// using atomic temp-sync-rename writes (ADR 0020).
type Store struct {
	mu          sync.RWMutex
	path        string
	initialized bool
	orders      []api.Order
	now         func() time.Time
}

// OpenStore loads <data>/orders.json if present. When absent, the store starts
// uninitialized with an empty order list and does not pre-seed defaults until
// the first write or import.
func OpenStore(path string) (*Store, error) {
	s := &Store{
		path:   path,
		orders: []api.Order{},
		now:    time.Now,
	}

	if err := s.load(); err != nil {
		return nil, err
	}

	return s, nil
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}

		return fmt.Errorf("orders: read store: %w", err)
	}

	var sf storeFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return fmt.Errorf("orders: decode store: %w", err)
	}

	s.initialized = sf.Initialized
	s.orders = make([]api.Order, 0, len(sf.Orders))

	for _, o := range sf.Orders {
		s.orders = append(s.orders, CloneOrder(o))
	}

	return nil
}

// List returns deep copies of all stored Orders and the initialized flag.
func (s *Store) List() ([]api.Order, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]api.Order, len(s.orders))
	for i, o := range s.orders {
		out[i] = CloneOrder(o)
	}

	return out, s.initialized
}

// Get returns a deep copy of the Order with the given id, if present.
func (s *Store) Get(id string) (api.Order, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	idx := s.indexOfLocked(id)
	if idx < 0 {
		return api.Order{}, false
	}

	return CloneOrder(s.orders[idx]), true
}

// Create validates and appends a new Order, marks the store initialized, and
// persists atomically.
func (s *Store) Create(req api.CreateOrderRequest) (api.Order, error) {
	now := s.now().UTC()
	ts := now.Format(time.RFC3339)

	id := strings.TrimSpace(req.ID)
	if id == "" {
		id = GenerateID()
	}

	ord := api.Order{
		ID:          id,
		Name:        req.Name,
		Role:        req.Role,
		Tags:        req.Tags,
		Version:     "v1",
		Score:       80,
		PassRate:    computePassRate(req.GoldenTests, false),
		Model:       req.Model,
		Prompt:      req.Prompt,
		Rubric:      req.Rubric,
		History:     []api.OrderHistoryEntry{{Ver: "v1", Score: 80, Note: "Created order", At: ts}},
		GoldenTests: req.GoldenTests,
		Pipeline: api.OrderPipeline{
			Stage:             1,
			CandidateVer:      "v2-rc1",
			CandidateScore:    85,
			CandidatePassRate: computePassRate(req.GoldenTests, false),
			CandidatePrompt:   req.Prompt,
			FeedbackLog:       []api.OrderFeedbackEntry{},
		},
		CreatedAt: ts,
		UpdatedAt: ts,
	}

	if err := ValidateOrder(&ord, false); err != nil {
		return api.Order{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.indexOfLocked(ord.ID) >= 0 {
		return api.Order{}, fmt.Errorf("%w: order %q already exists", ErrConflict, ord.ID)
	}

	if len(s.orders) >= MaxOrders {
		return api.Order{}, fmt.Errorf("%w: maximum of %d orders reached", ErrValidation, MaxOrders)
	}

	s.orders = append(s.orders, CloneOrder(ord))
	s.initialized = true

	if err := s.persistLocked(); err != nil {
		s.orders = s.orders[:len(s.orders)-1]

		return api.Order{}, err
	}

	return CloneOrder(ord), nil
}

// Update applies explicit pointer-field partial updates to an existing Order.
func (s *Store) Update(id string, req api.UpdateOrderRequest) (api.Order, error) {
	if err := ValidateID(id); err != nil {
		return api.Order{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.indexOfLocked(id)
	if idx < 0 {
		return api.Order{}, ErrNotFound
	}

	updated := applyUpdateFields(CloneOrder(s.orders[idx]), req, s.now().UTC())
	if err := ValidateOrder(&updated, false); err != nil {
		return api.Order{}, err
	}

	prev := s.orders[idx]
	s.orders[idx] = CloneOrder(updated)
	s.initialized = true

	if err := s.persistLocked(); err != nil {
		s.orders[idx] = prev

		return api.Order{}, err
	}

	return CloneOrder(updated), nil
}

func applyUpdateFields(o api.Order, req api.UpdateOrderRequest, now time.Time) api.Order {
	if req.Name != nil {
		o.Name = *req.Name
	}

	if req.Role != nil {
		o.Role = *req.Role
	}

	if req.Model != nil {
		o.Model = *req.Model
	}

	if req.Version != nil {
		o.Version = *req.Version
	}

	if req.Score != nil {
		o.Score = *req.Score
	}

	if req.PassRate != nil {
		o.PassRate = *req.PassRate
	}

	if req.Prompt != nil {
		o.Prompt = *req.Prompt
	}

	applyUpdateCollections(&o, req)
	o.UpdatedAt = now.Format(time.RFC3339)

	return o
}

func applyUpdateCollections(o *api.Order, req api.UpdateOrderRequest) {
	if req.Tags != nil {
		o.Tags = append([]string{}, (*req.Tags)...)
	}

	if req.Rubric != nil {
		o.Rubric = append([]api.OrderRubricItem{}, (*req.Rubric)...)
	}

	if req.GoldenTests != nil {
		o.GoldenTests = append([]api.OrderGoldenTest{}, (*req.GoldenTests)...)
	}

	if req.Pipeline != nil {
		cp := *req.Pipeline
		cp.FeedbackLog = append([]api.OrderFeedbackEntry{}, req.Pipeline.FeedbackLog...)
		o.Pipeline = cp
	}

	if req.History != nil {
		o.History = append([]api.OrderHistoryEntry{}, (*req.History)...)
	}
}

// Delete removes the Order with id and persists atomically with initialized
// remaining true so deleted orders never resurrect.
func (s *Store) Delete(id string) error {
	if err := ValidateID(id); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.indexOfLocked(id)
	if idx < 0 {
		return ErrNotFound
	}

	removed := s.orders[idx]
	s.orders = slices.Delete(s.orders, idx, idx+1)
	s.initialized = true

	if err := s.persistLocked(); err != nil {
		s.orders = slices.Insert(s.orders, idx, removed)

		return err
	}

	return nil
}

// Import performs idempotent migration of raw JSON orders (tolerating legacy
// camelCase keys and skipping malformed entries without aborting valid ones) or
// seeds the canonical starter orders once when the store is uninitialized.
func (s *Store) Import(rawOrders []json.RawMessage, seedDefaults bool) (api.ImportOrdersResponse, error) {
	now := s.now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()

	if len(rawOrders) == 0 {
		return s.importEmptyLocked(seedDefaults, now)
	}

	return s.importRawLocked(rawOrders, now)
}

func (s *Store) importEmptyLocked(seedDefaults bool, now time.Time) (api.ImportOrdersResponse, error) {
	seeded := false
	changed := !s.initialized

	prevOrders := s.orders
	prevInit := s.initialized

	if seedDefaults && !s.initialized && len(s.orders) == 0 {
		s.orders = DefaultOrders(now)
		seeded = true
		changed = true
	}

	s.initialized = true

	if changed {
		if err := s.persistLocked(); err != nil {
			s.orders = prevOrders
			s.initialized = prevInit

			return api.ImportOrdersResponse{}, err
		}
	}

	return api.ImportOrdersResponse{
		Imported:    0,
		Skipped:     []api.ImportSkippedEntry{},
		Seeded:      seeded,
		Initialized: s.initialized,
		Orders:      s.cloneAllLocked(),
	}, nil
}

func (s *Store) importRawLocked(rawOrders []json.RawMessage, now time.Time) (api.ImportOrdersResponse, error) {
	existing := make(map[string]struct{}, len(s.orders))
	for _, o := range s.orders {
		existing[o.ID] = struct{}{}
	}

	skipped := make([]api.ImportSkippedEntry, 0)
	toAdd := make([]api.Order, 0, len(rawOrders))

	for i, raw := range rawOrders {
		ord, extractedID, err := ParseImportOrder(raw, now)
		if err != nil {
			skipped = append(skipped, api.ImportSkippedEntry{
				Index:  i,
				ID:     extractedID,
				Reason: strings.TrimPrefix(err.Error(), ErrValidation.Error()+": "),
			})

			continue
		}

		if _, dup := existing[ord.ID]; dup {
			skipped = append(skipped, api.ImportSkippedEntry{
				Index:  i,
				ID:     ord.ID,
				Reason: "already exists",
			})

			continue
		}

		existing[ord.ID] = struct{}{}
		toAdd = append(toAdd, ord)
	}

	if len(s.orders)+len(toAdd) > MaxOrders {
		return api.ImportOrdersResponse{}, fmt.Errorf("%w: import exceeds maximum of %d orders", ErrValidation, MaxOrders)
	}

	prevOrders := s.orders
	prevInit := s.initialized

	s.orders = append(s.orders, toAdd...)
	s.initialized = true

	if err := s.persistLocked(); err != nil {
		s.orders = prevOrders
		s.initialized = prevInit

		return api.ImportOrdersResponse{}, err
	}

	return api.ImportOrdersResponse{
		Imported:    len(toAdd),
		Skipped:     skipped,
		Seeded:      false,
		Initialized: s.initialized,
		Orders:      s.cloneAllLocked(),
	}, nil
}

// ApplyRunResult re-reads the latest stored Order under write lock and updates
// ONLY pipeline fields and matching golden_tests[].cand_status by id, so
// concurrent PUT edits to metadata, prompt, rubric, or tags are preserved.
func (s *Store) ApplyRunResult(id string, res RunResult) (api.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.indexOfLocked(id)
	if idx < 0 {
		return api.Order{}, ErrNotFound
	}

	prev := s.orders[idx]
	next := CloneOrder(prev)

	next.Pipeline.Stage = res.Stage
	next.Pipeline.CandidateVer = res.CandidateVer
	next.Pipeline.CandidateScore = res.CandidateScore
	next.Pipeline.CandidatePassRate = res.CandidatePassRate
	next.Pipeline.Rationale = res.Rationale
	next.Pipeline.CandidatePrompt = res.CandidatePrompt
	next.Pipeline.LastRunMode = res.LastRunMode
	next.Pipeline.LastRunProvider = res.LastRunProvider
	next.Pipeline.LastRunModel = res.LastRunModel
	next.Pipeline.LastRunAt = res.LastRunAt
	next.Pipeline.FallbackReason = res.FallbackReason

	if fb := strings.TrimSpace(res.Feedback); fb != "" {
		next.Pipeline.FeedbackLog = prependFeedback(next.Pipeline.FeedbackLog, api.OrderFeedbackEntry{
			Text: truncateBytes(fb, MaxFeedbackEntryBytes),
			At:   res.LastRunAt,
		})
	}

	for i := range next.GoldenTests {
		if st, ok := res.CandStatuses[next.GoldenTests[i].ID]; ok {
			next.GoldenTests[i].CandStatus = st
		}
	}

	next.UpdatedAt = res.LastRunAt
	s.orders[idx] = CloneOrder(next)
	s.initialized = true

	if err := s.persistLocked(); err != nil {
		s.orders[idx] = prev

		return api.Order{}, err
	}

	return CloneOrder(next), nil
}

// ApplyDecision runs a pure promote or reject decision under write lock and
// persists the updated Order atomically.
func (s *Store) ApplyDecision(id string, req api.OrderDecisionRequest) (api.Order, error) {
	if err := ValidateID(id); err != nil {
		return api.Order{}, err
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != ActionPromote && action != ActionReject {
		return api.Order{}, fmt.Errorf("%w: action must be %q or %q", ErrValidation, ActionPromote, ActionReject)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.indexOfLocked(id)
	if idx < 0 {
		return api.Order{}, ErrNotFound
	}

	now := s.now().UTC()

	var (
		next api.Order
		err  error
	)

	if action == ActionPromote {
		next, err = DecidePromote(s.orders[idx], now)
	} else {
		next, err = DecideReject(s.orders[idx], req.Feedback, now)
	}

	if err != nil {
		return api.Order{}, err
	}

	prev := s.orders[idx]
	s.orders[idx] = CloneOrder(next)
	s.initialized = true

	if err := s.persistLocked(); err != nil {
		s.orders[idx] = prev

		return api.Order{}, err
	}

	return CloneOrder(next), nil
}

func (s *Store) indexOfLocked(id string) int {
	for i := range s.orders {
		if s.orders[i].ID == id {
			return i
		}
	}

	return -1
}

func (s *Store) cloneAllLocked() []api.Order {
	out := make([]api.Order, len(s.orders))
	for i, o := range s.orders {
		out[i] = CloneOrder(o)
	}

	return out
}

func (s *Store) persistLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("orders: mkdir: %w", err)
	}

	payload, err := json.MarshalIndent(storeFile{
		SchemaVersion: storeSchemaVersion,
		Initialized:   s.initialized,
		Orders:        s.orders,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("orders: marshal store: %w", err)
	}

	payload = append(payload, '\n')

	return atomicWritePrivate(s.path, payload)
}

func atomicWritePrivate(path string, data []byte) error {
	dir := filepath.Dir(path)

	tmp, err := os.CreateTemp(dir, ".orders-*.tmp")
	if err != nil {
		return fmt.Errorf("orders: create temp: %w", err)
	}

	tmpPath := tmp.Name()
	ok := false

	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("orders: write temp: %w", err)
	}

	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("orders: sync temp: %w", err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("orders: close temp: %w", err)
	}

	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return fmt.Errorf("orders: chmod temp: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("orders: rename store: %w", err)
	}

	ok = true

	return nil
}
