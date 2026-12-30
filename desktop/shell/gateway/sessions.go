package gateway

import (
	"context"
	"crypto/rand"
	"sync"
	"time"
)

const (
	sessionLifetime = 30 * 24 * time.Hour
	maxSessions     = 256
)

type session struct {
	token   string
	expires time.Time
	timer   func() bool                   // stops the expiry timer
	open    map[uint64]context.CancelFunc // the requests in flight, event streams included
}

// sessions keeps the client tokens in memory, each behind the random id the browser holds. However
// a session ends, its requests in flight end with it (ADR 0079, point 3).
type sessions struct {
	now   func() time.Time
	after func(time.Duration, func()) (stop func() bool)

	mu   sync.Mutex
	next uint64
	byID map[string]*session
}

func newSessions(now func() time.Time) *sessions {
	return &sessions{
		now:   now,
		after: func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop },
		byID:  map[string]*session{},
	}
}

// add stores token and returns its new session id. Over the limit, the session that ends first goes.
func (s *sessions) add(token string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().Round(0) // the wall clock: the monotonic one stands still while a Mac sleeps
	oldest := ""

	for id, old := range s.byID {
		if !old.expires.After(now) {
			s.end(id)

			continue
		}

		if oldest == "" || old.expires.Before(s.byID[oldest].expires) {
			oldest = id
		}
	}

	if len(s.byID) >= maxSessions {
		s.end(oldest)
	}

	id := rand.Text() + rand.Text()
	s.byID[id] = &session{
		token:   token,
		expires: now.Add(sessionLifetime),
		// Nobody asks for the id while only an event stream is open, so expiry needs its own timer.
		timer: s.after(sessionLifetime, func() { s.drop(id) }),
		open:  map[uint64]context.CancelFunc{},
	}

	return id
}

// live reports whether id names a session that has not ended.
func (s *sessions) live(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.find(id) != nil
}

// enter returns the client token of a live session and registers cancel, which runs when the
// session ends. The caller calls leave when its request is over; more than once is safe.
func (s *sessions) enter(id string, cancel context.CancelFunc) (token string, leave func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	found := s.find(id)
	if found == nil {
		return "", nil, false
	}

	s.next++
	request := s.next
	found.open[request] = cancel

	return found.token, func() {
		s.mu.Lock()
		defer s.mu.Unlock()

		delete(found.open, request)
	}, true
}

func (s *sessions) drop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.end(id)
}

// find returns a live session or nil, and ends one that has expired. s.mu is held.
func (s *sessions) find(id string) *session {
	found, ok := s.byID[id]
	if !ok {
		return nil
	}

	if !found.expires.After(s.now()) {
		s.end(id)

		return nil
	}

	return found
}

// end is the one way out of byID. s.mu is held.
func (s *sessions) end(id string) {
	found, ok := s.byID[id]
	if !ok {
		return
	}

	delete(s.byID, id)
	found.timer()

	for _, cancel := range found.open {
		cancel()
	}
}
