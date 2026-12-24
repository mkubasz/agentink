package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func panelURL(line string) string {
	port, ok := strings.CutPrefix(line, "browser panel at http://127.0.0.1:")
	n, err := strconv.ParseUint(port, 10, 16)
	if !ok || err != nil || n == 0 {
		return ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d/", n)
}

type hub struct {
	url  string
	stop context.CancelFunc
	done chan struct{}
	err  error
}

func (h *hub) close() {
	h.stop()
	<-h.done
}

func startHub(binary, home string) (*hub, error) {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, binary, "--data", filepath.Join(home, "data"),
		"--socket", filepath.Join(home, "hub.sock"), "--http-listen", "127.0.0.1:0",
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
			if url := panelURL(scanner.Text()); url != "" {
				ready <- url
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
	case h.url = <-ready:
		return h, nil
	case <-h.done:
		cancel()
		return nil, errors.Join(errors.New("agentinkd exited before announcing the panel"), h.err)
	case <-time.After(15 * time.Second):
		h.close()
		return nil, errors.New("agentinkd startup timed out")
	}
}
