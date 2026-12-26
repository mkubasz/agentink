package mission

import (
	"context"
	"fmt"
	"sync"
)

// claims lets one caller at a time end or reopen a mission. Both take a moment:
// the pane closes or opens, git says where the folder stands, and only then is the
// event written. Nobody else may act on the status from before it.
type claims struct {
	mu   sync.Mutex
	held map[string]chan struct{} // by mission; closed on release
}

func (c *claims) take(id string) (release func(), other <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if held, ok := c.held[id]; ok {
		return nil, held
	}

	if c.held == nil {
		c.held = map[string]chan struct{}{}
	}

	over := make(chan struct{})
	c.held[id] = over

	return sync.OnceFunc(func() {
		c.mu.Lock()
		defer c.mu.Unlock()

		delete(c.held, id)
		close(over)
	}), nil
}

// TryEnd lets the caller end a mission: it is false for one that has ended, and
// while somebody else ends or reopens it. The caller releases it once its event is
// written.
func (m *Missions) TryEnd(id string) (release func(), ok bool) {
	release, other := m.claims.take(id)
	if other != nil {
		return nil, false
	}

	if view, known := m.Get(id); !known || IsTerminalMissionStatus(view.Status) {
		release()

		return nil, false
	}

	return release, true
}

// Claim lets the caller end or reopen a mission, after whoever does so now: read
// the mission after it, for its status may have changed.
func (m *Missions) Claim(ctx context.Context, id string) (release func(), err error) {
	for {
		release, other := m.claims.take(id)
		if other == nil {
			return release, nil
		}

		select {
		case <-other:
		case <-ctx.Done():
			return nil, fmt.Errorf("agents: the mission is being ended or reopened: %w", ctx.Err())
		}
	}
}
