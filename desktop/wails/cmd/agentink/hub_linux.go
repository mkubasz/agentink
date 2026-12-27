package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/hubstart"
)

type hub struct {
	// socket is the hub's web socket; url is the shell web server in front of it (set by main).
	socket string
	url    string
	stop   context.CancelFunc
	done   chan struct{}
	err    error
}

func (h *hub) close() {
	h.stop()
	<-h.done
}

func startHub(binary, home string) (*hub, error) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, binary, "--data", filepath.Join(home, "data"),
		"--socket", filepath.Join(home, "hub.sock"), "--http-listen", "off", "--web-socket", filepath.Join(home, "web.sock"),
		"--webdav-listen", "off", "--obsidian-backup", "off", "--rex-bin", "off",
		"--render", "off", "--enable-agent-launch=false", "--steward-offline")
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	cmd.Stderr = os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 12 * time.Second
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	reader, writer := io.Pipe()
	cmd.Stdout = writer
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	h := &hub{stop: cancel, done: make(chan struct{})}
	ready := make(chan string, 1)
	go func() {
		defer close(h.done)
		h.err = cmd.Wait()
		_ = writer.Close()
	}()
	go func() {
		defer reader.Close()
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
	case <-time.After(15 * time.Second):
		h.close()
		return nil, errors.New("agentinkd startup timed out")
	}
}
