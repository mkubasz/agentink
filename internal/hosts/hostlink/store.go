package hostlink

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/mkubasz/agentink/internal/hosts/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/atomicfile"
	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// store keeps a directory for each machine: its link, and a file for each command.
type store struct{ dir string }

// record is what the hub knows of a machine's link through a restart.
type record struct {
	LastSeen  time.Time           `json:"last_seen"`
	Cursors   domain.Cursors      `json:"cursors"`
	Refusals  []refusal           `json:"refusals,omitempty"` // the newest, oldest first
	Version   string              `json:"version,omitempty"`
	Limit     int                 `json:"limit"`
	Waiting   int                 `json:"waiting_items"`
	Warnings  []string            `json:"warnings,omitempty"`
	Refused   []api.HostAttention `json:"refused,omitempty"`
	Gaps      []api.HostAttention `json:"gaps,omitempty"`      // activity the machine dropped when its spool was full
	Dismissed []string            `json:"dismissed,omitempty"` // ids the owner has seen
	Left      []string            `json:"left,omitempty"`      // commands of a revoked registration that still have to end
}

// refusal is an item that was refused for good. The machine has to hear it even
// when the reply was lost: only then does it keep the item for the owner.
type refusal struct {
	Epoch  string `json:"epoch"`
	N      uint64 `json:"n"`
	Reason string `json:"reason"`
}

// keepRefusals is enough for every refusal whose reply may have been lost: that is
// one batch, which the machine sends again before anything new.
const keepRefusals = grpcapi.MaxBatchItems

func (r *record) refuse(epoch string, n uint64, reason string) {
	r.Refusals = append(r.Refusals, refusal{Epoch: epoch, N: n, Reason: reason})
	r.Refusals = r.Refusals[max(0, len(r.Refusals)-keepRefusals):]
}

// replay answers for a number that was settled before.
func (r *record) replay(epoch string, n uint64) Outcome {
	for _, x := range r.Refusals {
		if x.Epoch == epoch && x.N == n {
			return Outcome{State: Refused, Reason: x.Reason}
		}
	}

	return Outcome{State: Duplicate}
}

// storedCommand is a command on the disk; its name is its id.
type storedCommand struct {
	At      time.Time `json:"at"`
	Command []byte    `json:"command"`
}

const commandExt = ".json"

func (s store) linkPath(host string) string { return filepath.Join(s.dir, host, "link.json") }

func (s store) commandDir(host string) string { return filepath.Join(s.dir, host, "commands") }

func (s store) commandPath(host, id string) string {
	return filepath.Join(s.commandDir(host), id+commandExt)
}

func (s store) saveRecord(host string, r record) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("hostlink: %s: %w", host, err)
	}

	if err := atomicfile.Write(s.linkPath(host), raw); err != nil {
		return fmt.Errorf("hostlink: %s: %w", host, err)
	}

	return nil
}

func (s store) saveCommand(host string, c domain.Queued) error {
	body, err := proto.Marshal(c.Command)
	if err != nil {
		return fmt.Errorf("hostlink: command for %s: %w", host, err)
	}

	raw, err := json.Marshal(storedCommand{At: c.At, Command: body})
	if err != nil {
		return fmt.Errorf("hostlink: command for %s: %w", host, err)
	}

	if err := atomicfile.Write(s.commandPath(host, c.Command.GetId()), raw); err != nil {
		return fmt.Errorf("hostlink: command for %s: %w", host, err)
	}

	return nil
}

func (s store) removeCommand(host, id string) error {
	if err := os.Remove(s.commandPath(host, id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("hostlink: command for %s: %w", host, err)
	}

	return nil
}

// load reads every machine's link. A file that cannot be read stops the start:
// going on without a cursor would take the machine's items twice.
func (s store) load() (map[string]*link, error) {
	links := map[string]*link{}

	hosts, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return links, nil
	}

	if err != nil {
		return nil, fmt.Errorf("hostlink: %w", err)
	}

	for _, d := range hosts {
		if !d.IsDir() || domain.CheckName(d.Name()) != nil {
			continue
		}

		l := newLink()

		if err := s.loadInto(d.Name(), l); err != nil {
			return nil, fmt.Errorf("hostlink: the link of %s: %w", d.Name(), err)
		}

		links[d.Name()] = l
	}

	return links, nil
}

func (s store) loadInto(host string, l *link) error {
	if err := readJSON(s.linkPath(host), &l.record); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if l.record.Cursors == nil {
		l.record.Cursors = domain.Cursors{}
	}

	files, err := filepath.Glob(filepath.Join(s.commandDir(host), "*"+commandExt)) // sorted: by id, the order they were made in
	if err != nil {
		return fmt.Errorf("commands: %w", err)
	}

	for _, path := range files {
		var c storedCommand
		if err := readJSON(path, &c); err != nil {
			return err
		}

		cmd := &hostpb.Command{}
		if err := proto.Unmarshal(c.Command, cmd); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(path), err)
		}

		l.queue.Add(domain.Queued{At: c.At, Command: cmd})
	}

	return nil
}

func readJSON(path string, into any) error {
	raw, err := os.ReadFile(path) //nolint:gosec // a file of the hub's own data directory
	if err != nil {
		return err //nolint:wrapcheck // the error names the file
	}

	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}

	return nil
}
