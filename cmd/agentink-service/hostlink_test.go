package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mkubasz/agentink/internal/platform/grpcapi"
	"github.com/mkubasz/agentink/internal/platform/hostpb"
)

// lockedBuffer is written by agentink-service while the test reads it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p) //nolint:wrapcheck // never fails
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// hostArgs starts agentink-service with nothing but the socket and the machines' port.
func hostArgs(t *testing.T, listen string) []string {
	t.Helper()

	dir, err := os.MkdirTemp("", "agentink-service") //nolint:usetesting // a macOS socket path has at most 104 bytes
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	args := []string{"--data", filepath.Join(dir, "data"), "--socket", filepath.Join(dir, "d.sock"), "--host-listen", listen}
	for _, flag := range []string{"--http-listen", "--webdav-listen", "--render", "--obsidian-backup", "--rex-bin"} {
		args = append(args, flag, "off")
	}

	return args
}

func TestRun_ServesMachinesPortAndStops(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var stdout, stderr lockedBuffer

	done := make(chan int, 1)
	args := hostArgs(t, "127.0.0.1:0")

	go func() { done <- run(ctx, args, &stdout, &stderr) }()

	port := regexp.MustCompile(`machines' port at (\S+)`)

	var addr string

	for deadline := time.Now().Add(10 * time.Second); addr == ""; time.Sleep(10 * time.Millisecond) {
		if m := port.FindStringSubmatch(stdout.String()); m != nil {
			addr = m[1]
		} else if time.Now().After(deadline) {
			t.Fatalf("no port: %s%s", stdout.String(), stderr.String())
		}
	}

	conn, err := grpcapi.Dial(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // the end of the test

	_, err = hostpb.NewHostLinkClient(conn).Push(ctx, &hostpb.PushRequest{})
	if status.Code(err) != codes.Unauthenticated || grpcapi.Reason(err) != grpcapi.ReasonTokenUnknown {
		t.Fatalf("a call with no token: %v", err)
	}

	cancel()

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("agentink-service did not stop")
	}
}

func TestRun_PublicHostListenIsRefused(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer

	code := run(t.Context(), hostArgs(t, "0.0.0.0:7443"), &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "host-listen") {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
}
