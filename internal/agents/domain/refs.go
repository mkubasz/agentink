// Package domain is the agents context: tracking which orchestrator session
// asked each question so confirmed answers wake the right agent without
// crossing bounded contexts (ADR 0001, ADR 0012).
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
)

// Event types used by the agents context.
const (
	EventAsked          = "QuestionAsked"
	EventConfirmed      = "AnswerConfirmed"
	EventDelivered      = "AnswerDelivered"
	EventDeliveryFailed = "DeliveryFailed"
)

// Validation errors for orchestrator targets.
var (
	ErrBadTarget = errors.New("agents: orchestrator target must not start with '-' or contain control characters")
	ErrNoTarget  = errors.New("agents: rex target requires block or session")
)

// OrchestratorHost marks a question asked on a registered machine: its answer goes
// back over the link, to the daemon that wakes the agent there (ADR 0022).
const OrchestratorHost = "host"

// AgentRef records the orchestrator binding attached to one question.
type AgentRef struct {
	Orchestrator string
	RexSession   string
	RexBlock     string
	RexServer    string
	Host         string // the machine, for OrchestratorHost
	MissionID    string // the mission on that machine; empty for a question outside one
}

// ValidateTarget checks that an orchestrator argument value cannot be parsed
// as a CLI flag or inject control characters.
func ValidateTarget(val string) error {
	if val == "" {
		return nil
	}

	if strings.HasPrefix(val, "-") {
		return fmt.Errorf("%w: %q", ErrBadTarget, val)
	}

	for _, r := range val {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: %q", ErrBadTarget, val)
		}
	}

	return nil
}

// Refs is the replay-rebuilt projection mapping question_id -> AgentRef.
type Refs struct {
	mu   sync.RWMutex
	byID map[string]AgentRef
}

// NewRefs returns an empty AgentRef projection.
func NewRefs() *Refs { return &Refs{byID: map[string]AgentRef{}} }

// Apply folds QuestionAsked events; other types are ignored.
func (r *Refs) Apply(e eventlog.Envelope) error {
	if e.Type != EventAsked {
		return nil
	}

	var payload struct {
		Host     string `json:"host"`
		Question struct {
			MissionID string `json:"mission_id"`
			Agent     *struct {
				Orchestrator string `json:"orchestrator"`
				Rex          *struct {
					Session string `json:"session"`
					Block   string `json:"block"`
					Server  string `json:"server"`
				} `json:"rex"`
			} `json:"agent"`
		} `json:"question"`
	}

	if err := json.Unmarshal(e.Data, &payload); err != nil {
		return fmt.Errorf("agents: bad %s payload in %s: %w", e.Type, e.ID, err)
	}

	id := questionID(e.Subject)

	// The machine's agent is woken by its daemon; a pane it names is one of its
	// own Rex, never the Mac's.
	if payload.Host != "" {
		r.mu.Lock()
		r.byID[id] = AgentRef{Orchestrator: OrchestratorHost, Host: payload.Host, MissionID: payload.Question.MissionID}
		r.mu.Unlock()

		return nil
	}

	if payload.Question.Agent == nil || payload.Question.Agent.Orchestrator == "" {
		return nil
	}

	ref := AgentRef{Orchestrator: payload.Question.Agent.Orchestrator}
	if payload.Question.Agent.Rex != nil {
		ref.RexSession = payload.Question.Agent.Rex.Session
		ref.RexBlock = payload.Question.Agent.Rex.Block
		ref.RexServer = payload.Question.Agent.Rex.Server
	}

	r.mu.Lock()
	r.byID[id] = ref
	r.mu.Unlock()

	return nil
}

// Get returns the AgentRef for questionID, if any.
func (r *Refs) Get(questionID string) (AgentRef, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	ref, ok := r.byID[questionID]

	return ref, ok
}

func questionID(subject string) string {
	const prefix = "question/"
	if len(subject) > len(prefix) && subject[:len(prefix)] == prefix {
		return subject[len(prefix):]
	}

	return subject
}
