package missions

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	agentmission "github.com/mkubasz/agentink/internal/agents/domain/mission"
	agentruntime "github.com/mkubasz/agentink/internal/agents/domain/runtime"
	"github.com/mkubasz/agentink/internal/daemon/ledger"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// Why a mission's agent is not the one that was launched (ADR 0022: a pane is not
// the program). Rex brings its panes back after a restart, with the same ids and an
// idle shell in them, so only the program's identity can tell.
const (
	reasonRestarted   = "the machine restarted"
	reasonProgramGone = "the agent's program is gone"
	reasonNoProgram   = "Rex did not name the agent's program"
	reasonRexForgot   = "Rex has no pane with its agent"
	reasonNeverHeard  = "nobody knows if its agent started: this Rex cannot be asked for its pane"
)

// identifyTries is how many times Rex is asked for the program right after a launch.
const identifyTries = 5

// Machine tells who a process is. The boot id changes with each start of the
// machine; a start time with the pid names one process for as long as it runs.
type Machine interface {
	Boot(ctx context.Context) (string, error)
	// Started is when the process started, as the system says it; empty when there
	// is no such process.
	Started(ctx context.Context, pid int) (string, error)
	// Parent is the parent of a process; 0 when there is no such process.
	Parent(ctx context.Context, pid int) (int, error)
}

// program is who a mission's agent is. The boot id is written with the launch, the
// rest once Rex has named the process.
type program struct {
	Boot  string `json:"boot"`
	PID   int    `json:"pid,omitempty"`
	Start string `json:"start,omitempty"`
	Name  string `json:"name,omitempty"`
}

func (p *program) known() bool { return p != nil && p.PID > 0 && p.Start != "" }

// OSMachine reads the identity from the system: /proc on Linux, sysctl and ps on
// macOS.
type OSMachine struct{}

const procRoot = "/proc"

// Boot returns this start's boot id.
func (OSMachine) Boot(ctx context.Context) (string, error) {
	if runtime.GOOS == "linux" {
		raw, err := os.ReadFile(filepath.Join(procRoot, "sys", "kernel", "random", "boot_id"))
		if err != nil {
			return "", fmt.Errorf("daemon: boot id: %w", err)
		}

		return strings.TrimSpace(string(raw)), nil
	}

	out, err := exec.CommandContext(ctx, "sysctl", "-n", "kern.boottime").Output()
	if err != nil {
		return "", fmt.Errorf("daemon: boot time: %w", err)
	}

	// "{ sec = 1734567890, usec = 1 } Sat Dec ...": the seconds name the start.
	text := string(out)
	if before, _, ok := strings.Cut(text, "}"); ok {
		text = before
	}

	return strings.TrimSpace(strings.TrimPrefix(text, "{")), nil
}

// Started returns the start time of a process.
func (OSMachine) Started(ctx context.Context, pid int) (string, error) {
	if pid <= 0 {
		return "", nil
	}

	if runtime.GOOS == "linux" {
		raw, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "stat"))
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}

		if err != nil {
			return "", fmt.Errorf("daemon: process %d: %w", pid, err)
		}

		return statStart(raw), nil
	}

	cmd := exec.CommandContext(ctx, "ps", "-o", "lstart=", "-p", strconv.Itoa(pid)) //nolint:gosec // G204: a number

	cmd.Env = append(os.Environ(), "LC_ALL=C")

	out, err := cmd.Output()

	var exit *exec.ExitError
	if errors.As(err, &exit) && len(bytes.TrimSpace(out)) == 0 {
		return "", nil // no such process
	}

	if err != nil {
		return "", fmt.Errorf("daemon: process %d: %w", pid, err)
	}

	return strings.TrimSpace(string(out)), nil
}

// Parent returns the parent of a process.
func (OSMachine) Parent(ctx context.Context, pid int) (int, error) {
	if pid <= 0 {
		return 0, nil
	}

	if runtime.GOOS == "linux" {
		raw, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "stat"))
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}

		if err != nil {
			return 0, fmt.Errorf("daemon: process %d: %w", pid, err)
		}

		return statParent(raw), nil
	}

	out, err := exec.CommandContext(ctx, "ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output() //nolint:gosec // G204: a number

	var exit *exec.ExitError
	if errors.As(err, &exit) && len(bytes.TrimSpace(out)) == 0 {
		return 0, nil // no such process
	}

	if err != nil {
		return 0, fmt.Errorf("daemon: process %d: %w", pid, err)
	}

	ppid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("daemon: process %d: %w", pid, err)
	}

	return ppid, nil
}

// statParent is field 4 of /proc/<pid>/stat.
func statParent(raw []byte) int {
	i := bytes.LastIndexByte(raw, ')')
	if i < 0 {
		return 0
	}

	fields := strings.Fields(string(raw[i+1:]))
	if len(fields) < 2 {
		return 0
	}

	ppid, _ := strconv.Atoi(fields[1])

	return ppid
}

// statStart is field 22 of /proc/<pid>/stat; the name in field 2 may hold spaces
// and parentheses, so the count starts after the last ')'.
func statStart(raw []byte) string {
	i := bytes.LastIndexByte(raw, ')')
	if i < 0 {
		return ""
	}

	fields := strings.Fields(string(raw[i+1:]))
	if len(fields) < 20 {
		return ""
	}

	return fields[19]
}

func (s *Manager) machine() Machine { return cmp.Or[Machine](s.launcher.Machine, OSMachine{}) }

// identify asks Rex for the process the pane started and keeps who it is. Only then
// is the mission called running. The caller holds m.changing; it is let go between
// the questions, so a Stop does not wait for them, and what changed meanwhile wins.
func (s *Manager) identify(ctx context.Context, m *Mission) ledger.Outcome {
	m.identifying.Store(true)
	defer m.identifying.Store(false)

	for try := 1; ; try++ {
		rec := s.RecordOf(m)
		if rec.Status != agentmission.MissionStatusLaunching || rec.Handle == nil {
			return ledger.Outcome{State: ledger.StateDone} // stopped meanwhile
		}

		res, err := s.launcher.Runtime.Inspect(ctx, *rec.Handle)

		switch {
		case ctx.Err() != nil:
			return ledger.Outcome{State: ledger.StateUncertain, Reason: "the daemon stopped before Rex named the agent's program"}
		case err == nil && res.State != agentruntime.InspectRunning:
			s.ended(m, res, reasonOf(rec, rec.Program.Boot))

			return ledger.Outcome{State: ledger.StateDone}
		case err == nil && res.Child != nil:
			if start, err := s.machine().Started(ctx, res.Child.PID); err == nil && start != "" {
				p := program{Boot: rec.Program.Boot, PID: res.Child.PID, Start: start, Name: res.Child.Name}

				s.change(m, func(r *Record) { r.Status, r.Note, r.Program = agentmission.MissionStatusRunning, "", &p })

				return ledger.Outcome{State: ledger.StateDone}
			}
		}

		if try >= identifyTries {
			s.change(m, func(r *Record) { r.Note = agentruntime.HostNoteUncertain })

			return ledger.Outcome{State: ledger.StateUncertain, Reason: reasonNoProgram}
		}

		m.changing.Unlock()
		sleep(ctx, s.poll())
		m.changing.Lock()
	}
}

func (s *Manager) poll() time.Duration { return cmp.Or(s.launcher.Poll, defaultPoll) }

// adopt takes up a mission whose launch was cut after Rex answered and before the
// program was known: the pane's process counts only on the same boot and with the
// name of the profile's program. Anything else leaves it uncertain.
func (s *Manager) adopt(ctx context.Context, m *Mission, res agentruntime.InspectResult) {
	rec := s.RecordOf(m)
	boot, err := s.machine().Boot(ctx)

	if err == nil && rec.Program != nil && boot == rec.Program.Boot && res.Child != nil && s.isProgramOf(rec.Profile, res.Child) {
		if start, err := s.machine().Started(ctx, res.Child.PID); err == nil && start != "" {
			p := program{Boot: boot, PID: res.Child.PID, Start: start, Name: res.Child.Name}

			s.change(m, func(r *Record) { r.Status, r.Note, r.Program = agentmission.MissionStatusRunning, "", &p })

			return
		}
	}

	if rec.Note != agentruntime.HostNoteUncertain {
		s.change(m, func(r *Record) { r.Note = agentruntime.HostNoteUncertain })
	}
}

// isProgramOf is true when the process is the program the profile runs.
func (s *Manager) isProgramOf(profile string, c *agentruntime.InspectChild) bool {
	if s.launcher.Profiles == nil {
		return false
	}

	p, err := s.launcher.Profiles.Get(profile)
	if err != nil || p.Binary == "" {
		return false
	}

	want := filepath.Base(p.Binary)

	for _, name := range []string{c.Script, strings.TrimPrefix(c.Argv0, "-"), c.Path, c.Name} {
		if name != "" && filepath.Base(name) == want {
			return true
		}
	}

	return false
}

// verify compares the pane's process with the one launched. It returns why it is
// another, or "" when it is the same.
func (s *Manager) verify(ctx context.Context, rec Record, child *agentruntime.InspectChild, deep bool) string {
	if !rec.Program.known() {
		return reasonProgramGone
	}

	boot, err := s.machine().Boot(ctx)
	if err == nil && boot != rec.Program.Boot {
		return reasonRestarted
	}

	if child != nil && child.PID != rec.Program.PID {
		return reasonProgramGone
	}

	if !deep {
		return ""
	}

	start, err := s.machine().Started(ctx, rec.Program.PID)
	if err != nil {
		return "" // the system did not answer; nothing says it is another
	}

	if start != rec.Program.Start {
		return reasonProgramGone
	}

	return ""
}

// reasonOf is why a mission's pane is gone: the machine restarted, or only Rex.
func reasonOf(rec Record, boot string) string {
	if rec.Program != nil && boot != "" && rec.Program.Boot != "" && rec.Program.Boot != boot {
		return reasonRestarted
	}

	return ""
}

// Listed is what the hub compares with its own list at each connect: the missions
// that live or may, and those whose end it has not heard yet.
func (s *Manager) Listed(waits func(id string) bool) []*hostpb.HostMission {
	var out []*hostpb.HostMission

	for _, m := range s.List() {
		rec := s.RecordOf(m)
		if !rec.Live() && !s.spool.Holds(rec.Report) && !waits(rec.ID) {
			continue
		}

		status := rec.Status
		if rec.Live() && rec.Note == agentruntime.HostNoteUncertain {
			status = agentruntime.HostNoteUncertain
		}

		out = append(out, &hostpb.HostMission{
			MissionId: rec.ID, Project: rec.Project, SpecId: rec.SpecID, Workflow: rec.Workflow, Profile: rec.Profile, Model: rec.Model,
			RemoteDir: rec.Dir, Origin: agentruntime.OriginPanel, Status: status,
		})
	}

	return out
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-t.C:
	case <-ctx.Done():
	}
}
