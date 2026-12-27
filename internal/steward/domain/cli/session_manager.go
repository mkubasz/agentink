package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/steward/domain/provider"
	"github.com/mkubasz/agentink/internal/steward/domain/vault"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	// DefaultMaxWarmSessions caps concurrent resident CLI processes (ADR 0023).
	DefaultMaxWarmSessions = 4
	// DefaultIdleTTL expires unused warm sessions after 15 minutes (ADR 0023).
	DefaultIdleTTL = 15 * time.Minute
	// DefaultReapInterval controls how often the idle session reaper ticks.
	DefaultReapInterval = 30 * time.Second

	piErrorDrainTimeout = 2 * time.Second
)

var sessionIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)

// ValidSessionID reports whether id matches the allowed Steward session_id syntax.
func ValidSessionID(id string) bool {
	return sessionIDRe.MatchString(id)
}

// MergeSystemPrompt combines request-level system instructions with optional
// owner profile instructions.
func MergeSystemPrompt(base, ownerExtra string) string {
	b := strings.TrimSpace(base)
	extra := strings.TrimSpace(ownerExtra)

	switch {
	case b != "" && extra != "":
		return b + "\n\nAdditional owner profile instructions:\n" + extra
	case extra != "":
		return extra
	default:
		return b
	}
}

// SessionFingerprint captures every effective input that determines whether an
// existing warm CLI process can serve the next turn without respawning.
type SessionFingerprint struct {
	ProviderID             string
	Kind                   string
	CLIDialect             string
	Binary                 string
	EffectiveModel         string
	EffectiveEffort        string
	ConfigDir              string
	SettingsFile           string
	ExtraArgs              []string
	Env                    []string
	Temperature            float64
	MergedSystemPromptHash string
	ToolsHash              string
}

// Equal reports whether two fingerprints are identical across all 13 fields.
func (f SessionFingerprint) Equal(other SessionFingerprint) bool {
	return f.ProviderID == other.ProviderID &&
		f.Kind == other.Kind &&
		f.CLIDialect == other.CLIDialect &&
		f.Binary == other.Binary &&
		f.EffectiveModel == other.EffectiveModel &&
		f.EffectiveEffort == other.EffectiveEffort &&
		f.ConfigDir == other.ConfigDir &&
		f.SettingsFile == other.SettingsFile &&
		f.Temperature == other.Temperature &&
		f.MergedSystemPromptHash == other.MergedSystemPromptHash &&
		f.ToolsHash == other.ToolsHash &&
		slices.Equal(f.ExtraArgs, other.ExtraArgs) &&
		slices.Equal(f.Env, other.Env)
}

// ComputeSessionFingerprint builds the canonical 13-field fingerprint for a
// resident CLI session.
func ComputeSessionFingerprint(
	cfg provider.Config,
	resolvedBinary string,
	req provider.ChatRequest,
	defaultTemp float64,
) SessionFingerprint {
	return computeFingerprintWithToolsHash(
		cfg,
		resolvedBinary,
		req.Model,
		req.Effort,
		req.SystemPrompt,
		req.Temperature,
		defaultTemp,
		hashTools(req.Tools),
	)
}

func computeFingerprintWithToolsHash(
	cfg provider.Config,
	resolvedBinary string,
	reqModel, reqEffort, mergedSystemPrompt string,
	reqTemp *float64,
	defaultTemp float64,
	toolsHash string,
) SessionFingerprint {
	temp := defaultTemp
	if reqTemp != nil {
		temp = *reqTemp
	}

	envPairs := make([]string, 0, len(cfg.Env))
	for k, v := range cfg.Env {
		if k != "" {
			envPairs = append(envPairs, k+"="+v)
		}
	}

	sort.Strings(envPairs)

	return SessionFingerprint{
		ProviderID:             cfg.ID,
		Kind:                   strings.ToLower(strings.TrimSpace(cfg.Kind)),
		CLIDialect:             resolveProviderDialect(cfg),
		Binary:                 resolvedBinary,
		EffectiveModel:         firstNonEmpty(reqModel, cfg.Model),
		EffectiveEffort:        firstNonEmpty(reqEffort, cfg.Effort),
		ConfigDir:              expandHomeDir(cfg.ConfigDir),
		SettingsFile:           expandHomeDir(cfg.SettingsFile),
		ExtraArgs:              append([]string(nil), cfg.ExtraArgs...),
		Env:                    envPairs,
		Temperature:            temp,
		MergedSystemPromptHash: hashString(strings.TrimSpace(mergedSystemPrompt)),
		ToolsHash:              toolsHash,
	}
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))

	return hex.EncodeToString(sum[:])
}

func hashTools(tools []api.StewardToolSchema) string {
	if len(tools) == 0 {
		return hashString("[]")
	}

	type canonTool struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Parameters  any    `json:"parameters,omitempty"`
	}

	list := make([]canonTool, 0, len(tools))
	for _, t := range tools {
		var params any
		if len(t.Parameters) > 0 {
			_ = json.Unmarshal(t.Parameters, &params)
		}

		list = append(list, canonTool{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  params,
		})
	}

	raw, _ := json.Marshal(list)
	sum := sha256.Sum256(raw)

	return hex.EncodeToString(sum[:])
}

// SessionManagerOptions configures resident Steward CLI session management.
type SessionManagerOptions struct {
	FactoryOpts   provider.FactoryOptions
	MaxSessions   int
	IdleTTL       time.Duration
	ReapInterval  time.Duration
	TeardownGrace time.Duration
	Now           func() time.Time
}

// SessionManager owns long-lived resident CLI subprocesses keyed by browser-tab
// session_id with LRU idle eviction, idle TTL reaping, selective fingerprint
// invalidation, and clean process-group shutdown (ADR 0023).
type SessionManager struct {
	factoryOpts   provider.FactoryOptions
	maxSessions   int
	idleTTL       time.Duration
	reapInterval  time.Duration
	teardownGrace time.Duration
	now           func() time.Time

	mu        sync.Mutex
	closed    bool
	sessions  map[string]*warmSession
	stopReap  chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

// SessionLease holds an acquired slot for a single resident Steward turn.
type SessionLease struct {
	sessionID string
	sess      *warmSession
	warm      bool
	cfg       provider.Config
	binPath   string
}

type scannedLine struct {
	text string
	err  error
}

type residentProc struct {
	cmd      *exec.Cmd
	pid      int
	stdin    io.WriteCloser
	stdoutR  io.Closer
	stderr   *bytes.Buffer
	lines    chan scannedLine
	stopRead chan struct{}
	waitDone chan error
	exited   chan struct{}

	termOnce        sync.Once
	stopOnce        sync.Once
	stdoutCloseOnce sync.Once
}

func (p *residentProc) isDead() bool {
	select {
	case <-p.exited:
		return true
	default:
		return false
	}
}

func (p *residentProc) stopReading() {
	p.stopOnce.Do(func() {
		close(p.stopRead)
	})
}

func (p *residentProc) closeStdout() {
	p.stdoutCloseOnce.Do(func() {
		if p.stdoutR != nil {
			_ = p.stdoutR.Close()
		}
	})
}

func (p *residentProc) terminate(grace time.Duration) {
	p.termOnce.Do(func() {
		p.stopReading()
		terminateProcessGroup(p.pid, p.stdin, p.exited, grace)
		p.closeStdout()
	})
}

type warmSession struct {
	id              string
	dialect         string
	fp              SessionFingerprint
	reqProviderID   string
	reqModel        string
	reqEffort       string
	reqSystemPrompt string
	reqTemp         *float64
	toolsHash       string
	grace           time.Duration

	// Protected by SessionManager.mu.
	streaming  bool
	lastUsedAt time.Time

	// Protected by sess.mu.
	mu       sync.Mutex
	proc     *residentProc
	turnSeq  int64
	killed   bool
	closeCh  chan struct{}
	killOnce sync.Once
}

func (s *warmSession) isDead() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.killed {
		return true
	}

	if s.proc == nil {
		return false
	}

	return s.proc.isDead()
}

func (s *warmSession) kill() {
	s.killOnce.Do(func() {
		close(s.closeCh)

		s.mu.Lock()
		s.killed = true
		proc := s.proc
		s.mu.Unlock()

		if proc != nil {
			proc.terminate(s.grace)
		}
	})
}

// NewSessionManager starts a SessionManager with a managed idle-reaper loop.
func NewSessionManager(opts SessionManagerOptions) *SessionManager {
	maxSess := opts.MaxSessions
	if maxSess <= 0 {
		maxSess = DefaultMaxWarmSessions
	}

	idleTTL := opts.IdleTTL
	if idleTTL <= 0 {
		idleTTL = DefaultIdleTTL
	}

	reapInterval := opts.ReapInterval
	if reapInterval <= 0 {
		reapInterval = DefaultReapInterval
	}

	grace := opts.TeardownGrace
	if grace <= 0 {
		grace = defaultProcessTeardownGrace
	}

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	m := &SessionManager{
		factoryOpts:   opts.FactoryOpts,
		maxSessions:   maxSess,
		idleTTL:       idleTTL,
		reapInterval:  reapInterval,
		teardownGrace: grace,
		now:           nowFn,
		sessions:      make(map[string]*warmSession),
		stopReap:      make(chan struct{}),
	}

	m.wg.Add(1)

	go m.reapLoop()

	return m
}

func (m *SessionManager) reapLoop() {
	defer m.wg.Done()

	ticker := time.NewTicker(m.reapInterval)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopReap:
			return
		case <-ticker.C:
			m.ReapIdle()
		}
	}
}

// ReapIdle terminates and removes any idle sessions that exceeded IdleTTL.
func (m *SessionManager) ReapIdle() {
	now := m.now()

	m.mu.Lock()

	var expired []*warmSession

	for id, sess := range m.sessions {
		if !sess.streaming && now.Sub(sess.lastUsedAt) >= m.idleTTL {
			delete(m.sessions, id)

			expired = append(expired, sess)
		}
	}

	m.mu.Unlock()

	for _, sess := range expired {
		sess.kill()
	}
}

// Acquire validates sessionID and acquires a resident turn slot before HTTP
// streaming headers are written, enforcing busy (409) and cap (429) limits.
func (m *SessionManager) Acquire(
	sessionID string,
	cfg provider.Config,
	req provider.ChatRequest,
	defaultTemp float64,
	requestedProviderID string,
	requestedSystemPrompt string,
) (*SessionLease, error) {
	if !ValidSessionID(sessionID) {
		return nil, fmt.Errorf("%w: %q", provider.ErrBadSessionID, sessionID)
	}

	binPath, err := NewCLIProvider(cfg, m.factoryOpts).resolveBinary()
	if err != nil {
		return nil, err
	}

	fp := ComputeSessionFingerprint(cfg, binPath, req, defaultTemp)

	lease, toKill, err := m.acquireLocked(sessionID, cfg, binPath, fp, req, requestedProviderID, requestedSystemPrompt)

	for _, victim := range toKill {
		victim.kill()
	}

	return lease, err
}

func (m *SessionManager) acquireLocked(
	sessionID string,
	cfg provider.Config,
	binPath string,
	fp SessionFingerprint,
	req provider.ChatRequest,
	requestedProviderID string,
	requestedSystemPrompt string,
) (*SessionLease, []*warmSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return nil, nil, provider.ErrSessionManagerClosed
	}

	var toKill []*warmSession

	if existing, ok := m.sessions[sessionID]; ok {
		if existing.streaming {
			return nil, nil, provider.ErrSessionBusy
		}

		if !existing.isDead() && existing.fp.Equal(fp) {
			existing.streaming = true
			existing.lastUsedAt = m.now()

			return &SessionLease{
				sessionID: sessionID,
				sess:      existing,
				warm:      true,
				cfg:       provider.CloneProvider(cfg),
				binPath:   binPath,
			}, nil, nil
		}

		delete(m.sessions, sessionID)

		toKill = append(toKill, existing)
	}

	if len(m.sessions) >= m.maxSessions {
		victim := m.findLRUIdleLocked()
		if victim == nil {
			return nil, toKill, provider.ErrSessionLimitReached
		}

		delete(m.sessions, victim.id)
		toKill = append(toKill, victim)
	}

	sess := &warmSession{
		id:              sessionID,
		dialect:         resolveProviderDialect(cfg),
		fp:              fp,
		reqProviderID:   strings.TrimSpace(strings.ToLower(requestedProviderID)),
		reqModel:        req.Model,
		reqEffort:       req.Effort,
		reqSystemPrompt: requestedSystemPrompt,
		reqTemp:         cloneFloat64Ptr(req.Temperature),
		toolsHash:       fp.ToolsHash,
		grace:           m.teardownGrace,
		streaming:       true,
		lastUsedAt:      m.now(),
		closeCh:         make(chan struct{}),
	}

	m.sessions[sessionID] = sess

	return &SessionLease{
		sessionID: sessionID,
		sess:      sess,
		warm:      false,
		cfg:       provider.CloneProvider(cfg),
		binPath:   binPath,
	}, toKill, nil
}

func (m *SessionManager) findLRUIdleLocked() *warmSession {
	var oldest *warmSession

	for _, s := range m.sessions {
		if s.streaming {
			continue
		}

		if oldest == nil || s.lastUsedAt.Before(oldest.lastUsedAt) {
			oldest = s
		}
	}

	return oldest
}

// RunTurn executes one turn against an acquired resident session lease,
// spawning a fresh CLI process on cold start or sending only delta_messages on
// a warm hit.
func (m *SessionManager) RunTurn(
	ctx context.Context,
	lease *SessionLease,
	req provider.ChatRequest,
	emit func(api.StewardStreamChunk) error,
) error {
	if lease == nil || lease.sess == nil {
		return provider.ErrSessionManagerClosed
	}

	sess := lease.sess

	proc, prompt, err := m.ensureTurnProcess(lease, req)
	if err != nil {
		m.dropAndKill(sess)

		return err
	}

	sess.mu.Lock()
	sess.turnSeq++
	seq := sess.turnSeq
	sess.mu.Unlock()

	frame, err := encodeResidentTurnFrame(sess.dialect, seq, prompt)
	if err != nil {
		m.dropAndKill(sess)

		return err
	}

	if _, err := proc.stdin.Write(frame); err != nil {
		m.dropAndKill(sess)

		return fmt.Errorf("%w: write resident stdin: %w", provider.ErrUpstreamFailed, err)
	}

	return m.streamResidentTurn(ctx, sess, proc, emit)
}

func (m *SessionManager) ensureTurnProcess(lease *SessionLease, req provider.ChatRequest) (*residentProc, string, error) {
	sess := lease.sess

	sess.mu.Lock()
	killed := sess.killed
	proc := sess.proc
	sess.mu.Unlock()

	if killed {
		return nil, "", context.Canceled
	}

	if lease.warm && proc != nil && !proc.isDead() {
		return proc, BuildCLIDeltaPrompt(req.DeltaMessages, req.Messages), nil
	}

	// Cold start or transparent respawn after unexpected idle death.
	if proc != nil {
		proc.terminate(sess.grace)
	}

	fresh, err := m.spawnProcess(lease.cfg, lease.binPath, sess.fp)
	if err != nil {
		return nil, "", err
	}

	sess.mu.Lock()
	if sess.killed {
		sess.mu.Unlock()
		fresh.terminate(sess.grace)

		return nil, "", context.Canceled
	}

	sess.proc = fresh
	sess.mu.Unlock()

	return fresh, BuildCLIPromptEnvelope(req), nil
}

func (m *SessionManager) spawnProcess(cfg provider.Config, binPath string, fp SessionFingerprint) (*residentProc, error) {
	cli := NewCLIProvider(cfg, m.factoryOpts)
	args := cli.buildResidentArgs(fp.EffectiveModel, fp.EffectiveEffort)

	cmd := exec.CommandContext(context.Background(), binPath, args...) //nolint:gosec // operator-configured local CLI binary; lifecycle managed via -pgid teardown
	prepareProcessGroup(cmd)

	if m.factoryOpts.WorkDir != "" {
		cmd.Dir = m.factoryOpts.WorkDir
	}

	cmd.Env = cli.buildEnv()

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("steward: resident stdin pipe: %w", err)
	}

	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()

		return nil, fmt.Errorf("steward: resident stdout pipe: %w", err)
	}

	cmd.Stdout = stdoutW

	var stderr bytes.Buffer

	cmd.Stderr = &limitedWriter{w: &stderr, limit: cliStderrCap}

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()

		return nil, fmt.Errorf("%w: start resident %s: %w", provider.ErrUpstreamFailed, cfg.Binary, err)
	}

	_ = stdoutW.Close()

	proc := &residentProc{
		cmd:      cmd,
		pid:      cmd.Process.Pid,
		stdin:    stdin,
		stdoutR:  stdoutR,
		stderr:   &stderr,
		lines:    make(chan scannedLine, 64),
		stopRead: make(chan struct{}),
		waitDone: make(chan error, 1),
		exited:   make(chan struct{}),
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()

		go func() {
			proc.waitDone <- cmd.Wait()

			close(proc.exited)
		}()

		proc.terminate(m.teardownGrace)

		return nil, provider.ErrSessionManagerClosed
	}

	m.wg.Add(2)
	m.mu.Unlock()

	go func() {
		defer m.wg.Done()

		proc.waitDone <- cmd.Wait()

		close(proc.exited)
	}()

	go m.readProcessStdout(proc, stdoutR)

	return proc, nil
}

func (m *SessionManager) readProcessStdout(proc *residentProc, stdoutR io.Reader) {
	defer m.wg.Done()
	defer close(proc.lines)
	defer proc.closeStdout()

	scanner := bufio.NewScanner(stdoutR)
	scanner.Buffer(make([]byte, 0, 64*1024), cliMaxScannerBytes)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		select {
		case proc.lines <- scannedLine{text: line}:
		case <-proc.stopRead:
			return
		}
	}

	if err := scanner.Err(); err != nil && !errors.Is(err, context.Canceled) {
		select {
		case <-proc.stopRead:
			return
		default:
		}

		select {
		case proc.lines <- scannedLine{err: err}:
		case <-proc.stopRead:
			return
		}
	}
}

func (m *SessionManager) streamResidentTurn(
	ctx context.Context,
	sess *warmSession,
	proc *residentProc,
	emit func(api.StewardStreamChunk) error,
) error {
	turnTimer := time.NewTimer(provider.DefaultRequestTimeout)
	defer turnTimer.Stop()

	st := &cliStreamState{emit: emit}

	for {
		select {
		case <-ctx.Done():
			m.dropAndKill(sess)

			return ctx.Err()
		case <-sess.closeCh:
			m.dropAndKill(sess)

			return context.Canceled
		case <-turnTimer.C:
			m.dropAndKill(sess)

			return context.DeadlineExceeded
		case line, ok := <-proc.lines:
			if !ok {
				m.dropAndKill(sess)

				return m.unexpectedEOFError(proc)
			}

			if line.err != nil {
				m.dropAndKill(sess)

				return fmt.Errorf("steward: read resident output: %w", line.err)
			}

			done, err := m.handleResidentLine(ctx, sess, proc, st, line.text, emit)
			if err != nil {
				return err
			}

			if done {
				return nil
			}
		}
	}
}

func (m *SessionManager) handleResidentLine(
	ctx context.Context,
	sess *warmSession,
	proc *residentProc,
	st *cliStreamState,
	text string,
	emit func(api.StewardStreamChunk) error,
) (bool, error) {
	turnEnd, err := st.handleLine(text)
	if err != nil {
		if sess.dialect == provider.DialectPi && !turnEnd && m.drainPiTurnEnd(ctx, sess, proc) {
			m.releaseIdle(sess)

			return true, err
		}

		m.dropAndKill(sess)

		return true, err
	}

	if !turnEnd {
		return false, nil
	}

	if err := st.finish(); err != nil {
		m.dropAndKill(sess)

		return true, err
	}

	if err := emit(api.StewardStreamChunk{Type: provider.ChunkDone, SessionMode: provider.SessionModeWarm}); err != nil {
		m.dropAndKill(sess)

		return true, err
	}

	m.releaseIdle(sess)

	return true, nil
}

func (m *SessionManager) drainPiTurnEnd(ctx context.Context, sess *warmSession, proc *residentProc) bool {
	timer := time.NewTimer(piErrorDrainTimeout)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return false
		case <-sess.closeCh:
			return false
		case <-timer.C:
			return false
		case line, ok := <-proc.lines:
			if !ok || line.err != nil {
				return false
			}

			if parseCLINDJSONLine(line.text).turnEnd {
				return true
			}
		}
	}
}

func (m *SessionManager) unexpectedEOFError(proc *residentProc) error {
	errText := strings.TrimSpace(proc.stderr.String())
	if errText == "" {
		errText = "resident CLI exited unexpectedly"
	}

	return fmt.Errorf("%w: %s", provider.ErrUpstreamFailed, errText)
}

func (m *SessionManager) releaseIdle(sess *warmSession) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.sessions[sess.id] == sess {
		sess.streaming = false
		sess.lastUsedAt = m.now()
	}
}

func (m *SessionManager) dropAndKill(sess *warmSession) {
	m.mu.Lock()
	if m.sessions[sess.id] == sess {
		delete(m.sessions, sess.id)
	}
	m.mu.Unlock()

	sess.kill()
}

// CloseSession terminates and removes a single warm session by id.
// Returns true if an active session existed and was closed.
func (m *SessionManager) CloseSession(sessionID string) bool {
	m.mu.Lock()

	sess, ok := m.sessions[sessionID]
	if ok {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()

	if ok {
		sess.kill()
	}

	return ok
}

// InvalidateVault selectively terminates ONLY warm sessions whose effective
// 13-field SessionFingerprint changed or whose provider/Steward became
// disabled or deleted (ADR 0023).
func (m *SessionManager) InvalidateVault(vault *vault.Vault) {
	if vault == nil {
		return
	}

	m.mu.Lock()

	snapshot := make([]*warmSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		snapshot = append(snapshot, s)
	}
	m.mu.Unlock()

	ownerPrompt := vault.SystemPrompt()
	defaultTemp := vault.Temperature()

	var affected []*warmSession

	for _, sess := range snapshot {
		if m.sessionAffectedByVault(sess, vault, ownerPrompt, defaultTemp) {
			affected = append(affected, sess)
		}
	}

	if len(affected) == 0 {
		return
	}

	m.mu.Lock()

	var toKill []*warmSession

	for _, sess := range affected {
		if m.sessions[sess.id] == sess {
			delete(m.sessions, sess.id)
			toKill = append(toKill, sess)
		}
	}
	m.mu.Unlock()

	for _, sess := range toKill {
		sess.kill()
	}
}

func (m *SessionManager) sessionAffectedByVault(
	sess *warmSession,
	vault *vault.Vault,
	ownerPrompt string,
	defaultTemp float64,
) bool {
	cfg, enabled, err := vault.ResolveProvider(sess.reqProviderID)
	if !enabled || err != nil || !cfg.Enabled || !SupportsResidentDialect(cfg) {
		return true
	}

	binPath, err := NewCLIProvider(cfg, m.factoryOpts).resolveBinary()
	if err != nil {
		return true
	}

	mergedPrompt := MergeSystemPrompt(sess.reqSystemPrompt, ownerPrompt)
	nextFP := computeFingerprintWithToolsHash(
		cfg,
		binPath,
		sess.reqModel,
		sess.reqEffort,
		mergedPrompt,
		sess.reqTemp,
		defaultTemp,
		sess.toolsHash,
	)

	return !nextFP.Equal(sess.fp)
}

// ActiveCount returns the number of currently tracked warm sessions.
func (m *SessionManager) ActiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()

	return len(m.sessions)
}

// Close idempotently stops the reaper, kills every resident CLI process group,
// and waits for all goroutines and child processes to exit.
func (m *SessionManager) Close() error {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true

		sessions := make([]*warmSession, 0, len(m.sessions))
		for id, s := range m.sessions {
			delete(m.sessions, id)
			sessions = append(sessions, s)
		}
		m.mu.Unlock()

		close(m.stopReap)

		for _, s := range sessions {
			s.kill()
		}

		m.wg.Wait()
	})

	return nil
}

func encodeResidentTurnFrame(dialect string, turnSeq int64, prompt string) ([]byte, error) {
	var payload any

	switch dialect {
	case provider.DialectClaude:
		payload = map[string]any{
			provider.JSONKeyType: provider.RoleUser,
			provider.JSONKeyMessage: map[string]any{
				"role":    provider.RoleUser,
				"content": prompt,
			},
		}
	case provider.DialectAgy:
		payload = map[string]any{
			"event": provider.RoleUser,
			provider.JSONKeyMessage: map[string]any{
				"role":    provider.RoleUser,
				"content": prompt,
			},
		}
	case provider.DialectPi:
		payload = map[string]any{
			"id":                    fmt.Sprintf("req-%d", turnSeq),
			provider.JSONKeyType:    "prompt",
			provider.JSONKeyMessage: prompt,
		}
	default:
		return nil, fmt.Errorf("%w: unsupported resident dialect %q", provider.ErrUnsupportedKind, dialect)
	}

	var buf bytes.Buffer

	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(payload); err != nil {
		return nil, fmt.Errorf("steward: marshal resident turn frame: %w", err)
	}

	return buf.Bytes(), nil
}

func cloneFloat64Ptr(v *float64) *float64 {
	if v == nil {
		return nil
	}

	c := *v

	return &c
}
