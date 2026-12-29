// Package supervisor starts the shell's private hub (agentinkd), waits for its readiness line and
// stops it again (INK-64, ADR 0062). The operating-system differences come from platform.Platform.
package supervisor

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/hubstart"
	"github.com/mkubasz/agentink/desktop/shell/platform"
)

const (
	startupTimeout = 15 * time.Second
	stopTimeout    = 12 * time.Second
)

// Hub is a running private hub.
type Hub struct {
	socket string
	stop   context.CancelFunc
	done   chan struct{}
	err    error
}

// Socket is the hub's shell socket, announced on its readiness line.
func (h *Hub) Socket() string { return h.socket }

// Done is closed when the hub process has exited.
func (h *Hub) Done() <-chan struct{} { return h.done }

// Err is the exit error of the hub; read it after Done is closed.
func (h *Hub) Err() error { return h.err }

// Stop asks the hub to stop gracefully without waiting.
func (h *Hub) Stop() { h.stop() }

// Close stops the hub and waits for it to exit.
func (h *Hub) Close() {
	h.stop()
	<-h.done
}

// Start runs the hub binary with a private profile under home and returns once it announced its
// shell socket, the process ended, or the startup timeout passed. When preview is true, the hub
// starts with --steward-offline so disposable preview runs never call models (ADR 0076).
func Start(plat platform.Platform, binary, home string, preview bool) (*Hub, error) {
	ctx, cancel := context.WithCancel(context.Background())

	const off = "off"

	args := []string{
		"--data", filepath.Join(home, "data"),
		"--socket", filepath.Join(home, "hub.sock"), "--http-listen", off, "--web-socket", filepath.Join(home, "web.sock"),
		"--webdav-listen", off, "--obsidian-backup", off, "--rex-bin", off,
		"--render", off, "--enable-agent-launch=false",
	}
	if preview {
		args = append(args, "--steward-offline")
	}

	cmd := exec.CommandContext(ctx, binary, args...) //nolint:gosec // binary is the hub next to the shell executable, never user input
	cmd.Dir = home
	cmd.Env = childEnv(home)
	cmd.Stderr = os.Stderr
	cmd.WaitDelay = stopTimeout
	plat.PrepareChild(cmd)

	reader, writer := io.Pipe()
	cmd.Stdout = writer

	if err := cmd.Start(); err != nil {
		cancel()

		return nil, err
	}

	if err := plat.ChildStarted(cmd); err != nil {
		cancel()

		_ = cmd.Wait()

		return nil, errors.Join(errors.New("tie the hub to the shell"), err)
	}

	h := &Hub{stop: cancel, done: make(chan struct{})}
	ready := make(chan string, 1)

	go func() {
		defer close(h.done)

		h.err = cmd.Wait()
		_ = writer.Close()
	}()

	go func() {
		defer func() { _ = reader.Close() }()

		scanner := bufio.NewScanner(reader)
		for scanner.Scan() {
			if sock, ok := hubstart.Parse(scanner.Text()); ok {
				ready <- sock

				break
			}
		}

		if err := scanner.Err(); err != nil {
			log.Printf("agentinkd output: %v", err)
		}
		// Keep the daemon's output flowing after the startup announcement.
		_, _ = io.Copy(io.Discard, reader)
	}()

	select {
	case h.socket = <-ready:
		return h, nil
	case <-h.done:
		cancel()

		return nil, errors.Join(errors.New("agentinkd exited before announcing its shell socket"), h.err)
	case <-time.After(startupTimeout):
		h.Close()

		return nil, errors.New("agentinkd startup timed out")
	}
}

// childEnv is the minimal environment of the hub: a private home and the PATH.
func childEnv(home string) []string {
	env := []string{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + os.Getenv("PATH")}
	if root := os.Getenv("SYSTEMROOT"); root != "" { // Windows needs it for sockets and DNS
		env = append(env, "SYSTEMROOT="+root)
	}

	return env
}
