// Package obsidianbackup mirrors live SpecChanged events to the owner's
// Obsidian Manager vault via the obsidian CLI on a non-blocking, best-effort
// background worker with flow.sh corruption safeguards (ADR 0012).
package obsidianbackup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/specflow/domain"
)

const (
	defaultVault      = "Manager"
	defaultBoardPath  = "Boards/Pipeline.md"
	defaultQueueSize  = 32
	defaultCmdTimeout = 10 * time.Second
	warnCooldown      = 60 * time.Second
	macObsidianPath   = "/Applications/Obsidian.app/Contents/MacOS/obsidian"
)

var (
	indexMarkerRe = regexp.MustCompile(`(?m)^(id|ticket): `)
	stepBadgeRe   = regexp.MustCompile("`#spec/([^`]+)` · `#step/[a-z0-9_-]*`")
)

// Runner executes one obsidian CLI invocation with args and returns stdout.
type Runner func(ctx context.Context, args ...string) (string, error)

// Options configures the backup worker.
type Options struct {
	Vault      string
	BoardPath  string
	Obsidian   string
	CmdTimeout time.Duration
	QueueSize  int
	Runner     Runner
	Logger     *slog.Logger
}

// Worker processes SpecChanged backups asynchronously.
type Worker struct {
	vault      string
	boardPath  string
	cmdTimeout time.Duration
	runner     Runner
	logger     *slog.Logger

	mu       sync.Mutex
	closed   bool
	warnMu   sync.Mutex
	lastWarn time.Time

	jobs   chan domain.SpecChangedData
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// ResolveBinary returns the obsidian CLI path if available, or "".
func ResolveBinary(explicit string) string {
	if explicit != "" {
		if explicit == "off" {
			return ""
		}

		if p, err := exec.LookPath(explicit); err == nil {
			return p
		}

		if st, err := os.Stat(explicit); err == nil && !st.IsDir() {
			return explicit
		}

		return ""
	}

	if p, err := exec.LookPath("obsidian"); err == nil {
		return p
	}

	if st, err := os.Stat(macObsidianPath); err == nil && !st.IsDir() {
		return macObsidianPath
	}

	return ""
}

// New starts a background backup worker. If Runner is nil, ResolveBinary locates
// the obsidian CLI; if unavailable, the worker stays a no-op and logs once.
func New(opts Options) *Worker {
	vault := opts.Vault
	if vault == "" {
		vault = defaultVault
	}

	boardPath := opts.BoardPath
	if boardPath == "" {
		boardPath = defaultBoardPath
	}

	timeout := opts.CmdTimeout
	if timeout <= 0 {
		timeout = defaultCmdTimeout
	}

	qsize := opts.QueueSize
	if qsize <= 0 {
		qsize = defaultQueueSize
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}

	runner := opts.Runner
	if runner == nil {
		bin := ResolveBinary(opts.Obsidian)
		if bin != "" {
			runner = execRunner(bin)
		} else {
			logger.Warn("obsidianbackup: obsidian CLI not found, backup disabled")
		}
	}

	ctx, cancel := context.WithCancel(context.Background())

	w := &Worker{
		vault:      vault,
		boardPath:  boardPath,
		cmdTimeout: timeout,
		runner:     runner,
		logger:     logger,
		jobs:       make(chan domain.SpecChangedData, qsize),
		cancel:     cancel,
	}

	w.wg.Add(1)

	go w.loop(ctx)

	return w
}

func execRunner(bin string) Runner {
	return func(ctx context.Context, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // operator-configured obsidian binary

		var stdout, stderr bytes.Buffer

		cmd.Stdout = &stdout
		cmd.Stderr = &stderr

		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("obsidian %s: %w (%s)", strings.Join(args[:min(2, len(args))], " "), err, strings.TrimSpace(stderr.String()))
		}

		return stdout.String(), nil
	}
}

// Handle enqueues a live SpecChanged card event without blocking. Non-card
// SpecChanged envelopes are ignored silently.
func (w *Worker) Handle(_ context.Context, e eventlog.Envelope) error {
	if e.Type != domain.EventSpecChanged || w.runner == nil {
		return nil
	}

	var data domain.SpecChangedData
	if err := json.Unmarshal(e.Data, &data); err != nil || data.SpecID == "" || data.Column == "" {
		return nil //nolint:nilerr // ignore non-card SpecChanged envelopes
	}

	if data.Origin == domain.OriginFlow {
		return nil // flow.sh wrote the vault itself (INK-8 AQ2 A)
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()

		return nil
	}

	full := false

	select {
	case w.jobs <- data:
	default:
		full = true
	}

	w.mu.Unlock()

	if full {
		w.warnRateLimited("obsidianbackup: queue full, dropping backup", "spec", data.SpecID)
	}

	return nil
}

// Close closes the job queue, waits for queued backups to drain (bounded by
// command timeouts), and stops the worker goroutine.
func (w *Worker) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()

		return
	}

	w.closed = true
	close(w.jobs)
	w.mu.Unlock()

	done := make(chan struct{})

	go func() {
		w.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(w.cmdTimeout + 2*time.Second):
		w.cancel()
		<-done
	}

	w.cancel()
}

func (w *Worker) loop(ctx context.Context) {
	defer w.wg.Done()

	for job := range w.jobs {
		if err := w.process(ctx, job); err != nil {
			w.warnRateLimited("obsidianbackup: backup failed (non-fatal)", "spec", job.SpecID, "err", err)
		}
	}
}

func (w *Worker) process(ctx context.Context, d domain.SpecChangedData) error {
	ticketDir := resolveVaultDir(d)

	if err := w.updateBoard(ctx, d, ticketDir); err != nil {
		return err
	}

	if err := w.updateIndex(ctx, d, ticketDir); err != nil {
		// Ticket index may not exist in Obsidian yet; board backup already succeeded.
		w.logger.Debug("obsidianbackup: index update skipped", "spec", d.SpecID, "err", err)
	}

	return nil
}

func (w *Worker) updateBoard(ctx context.Context, d domain.SpecChangedData, ticketDir string) error {
	if d.WorkflowID != "" && d.WorkflowID != domain.DefaultWorkflowID {
		return nil
	}

	cur, err := w.vaultRead(ctx, w.boardPath, func(s string) bool {
		return hasLine(s, "## Backlog") && hasLine(s, "## Done")
	})
	if err != nil {
		return fmt.Errorf("read board: %w", err)
	}

	if !hasLine(cur, "## "+d.Column) {
		return nil
	}

	box := " "
	if d.Terminal || d.Status == domain.StatusDone || d.Column == domain.ColDone {
		box = "x"
	}

	card := fmt.Sprintf("- [%s] [[%s/_index|%s · %s]]", box, ticketDir, d.SpecID, d.Title)
	next := moveCardInBoard(cur, ticketDir, d.Column, card)

	return w.vaultWrite(ctx, w.boardPath, next, func(s string) bool {
		return hasLine(s, "## Backlog") && hasLine(s, "## Done")
	})
}

func (w *Worker) updateIndex(ctx context.Context, d domain.SpecChangedData, ticketDir string) error {
	idxPath := ticketDir + "/_index.md"

	cur, err := w.vaultRead(ctx, idxPath, func(s string) bool {
		return indexMarkerRe.MatchString(s)
	})
	if err != nil {
		return err
	}

	next := cur
	if d.Action == "move" && d.Step != "" && d.Status != "" {
		rewritten, err := domain.RewriteFrontmatter([]byte(next), d.SpecID, d.Step, d.Status, d.Updated)
		if err == nil {
			next = string(rewritten)
			next = stepBadgeRe.ReplaceAllString(next, "`#spec/$1` · `#step/"+d.Step+"`")
		}
	}

	if d.Note != "" {
		next = string(domain.AppendLogLine([]byte(next), d.Note))
	}

	if next == cur {
		return nil
	}

	return w.vaultWrite(ctx, idxPath, next, func(s string) bool {
		return indexMarkerRe.MatchString(s)
	})
}

func (w *Worker) vaultRead(ctx context.Context, notePath string, valid func(string) bool) (string, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, w.cmdTimeout)
	defer cancel()

	raw, err := w.runner(cmdCtx, "vault="+w.vault, "read", "path="+notePath)
	if err != nil {
		return "", err
	}

	clean := stripBanners(raw)
	if strings.TrimSpace(clean) == "" || !valid(clean) {
		return "", fmt.Errorf("obsidianbackup: read of %s failed marker check", notePath)
	}

	return clean, nil
}

func (w *Worker) vaultWrite(ctx context.Context, notePath, content string, valid func(string) bool) error {
	if strings.TrimSpace(content) == "" || !valid(content) {
		return fmt.Errorf("obsidianbackup: refusing write to %s lacking required marker", notePath)
	}

	// Mirror flow.sh:85-103: retry with 1..3 trailing spaces on the first line
	// after frontmatter if Obsidian CLI corrupts UTF-8 byte boundaries (U+FFFD).
	for attempt := range 4 {
		candidate := content
		if attempt > 0 {
			candidate = padAfterFrontmatter(content, attempt)
		}

		cmdCtx, cancel := context.WithTimeout(ctx, w.cmdTimeout)
		_, err := w.runner(cmdCtx, "vault="+w.vault, "create", "path="+notePath, "content="+candidate, "overwrite")

		cancel()

		if err != nil {
			return err
		}

		got, readErr := w.vaultRead(ctx, notePath, valid)
		if readErr == nil && strings.TrimRight(got, "\n") == strings.TrimRight(candidate, "\n") {
			return nil
		}
	}

	return errors.New("obsidianbackup: read-back verification failed after 4 offset attempts")
}

func (w *Worker) warnRateLimited(msg string, args ...any) {
	w.warnMu.Lock()
	defer w.warnMu.Unlock()

	now := time.Now()
	if now.Sub(w.lastWarn) < warnCooldown {
		return
	}

	w.lastWarn = now
	w.logger.Warn(msg, args...)
}

func stripBanners(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))

	for _, line := range lines {
		if strings.HasPrefix(line, "Loading updated app package") ||
			strings.HasPrefix(line, "Your Obsidian installer is out of date") {
			continue
		}

		out = append(out, line)
	}

	return strings.Join(out, "\n")
}

func hasLine(text, want string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}

	return false
}

func resolveVaultDir(d domain.SpecChangedData) string {
	if strings.TrimSpace(d.Vault) != "" {
		return strings.TrimSuffix(strings.TrimSpace(d.Vault), "/")
	}

	base := strings.TrimSuffix(path.Base(d.Path), ".md")
	if base == "" || base == "." {
		base = d.SpecID
	}

	return "Tickets/" + base
}

func moveCardInBoard(board, ticketDir, column, card string) string {
	needle := "[[" + ticketDir + "/_index"
	heading := "## " + column
	lines := strings.Split(board, "\n")
	out := make([]string, 0, len(lines)+2)

	for _, line := range lines {
		if strings.Contains(line, needle) {
			continue
		}

		out = append(out, line)

		if strings.TrimSpace(line) == heading {
			out = append(out, "", card)
		}
	}

	return squeezeBlankLines(strings.Join(out, "\n"))
}

func squeezeBlankLines(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	blank := false

	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			blank = true

			continue
		}

		if len(out) > 0 && (blank || strings.HasPrefix(line, "## ")) {
			out = append(out, "")
		}

		blank = false

		out = append(out, line)
	}

	return strings.Join(out, "\n") + "\n"
}

func padAfterFrontmatter(content string, spaces int) string {
	lines := strings.Split(content, "\n")
	fm := 0

	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			fm++

			continue
		}

		if fm == 1 {
			continue
		}

		lines[i] = line + strings.Repeat(" ", spaces)

		break
	}

	return strings.Join(lines, "\n")
}
