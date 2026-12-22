package gitworktree_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/gitworktree"
)

// session is the one that the process belongs to, 0 being our own process.
func session(t *testing.T, pid int) uintptr {
	t.Helper()

	id, _, errno := syscall.Syscall(syscall.SYS_GETSID, uintptr(pid), 0, 0)
	if errno != 0 {
		t.Errorf("the session of %d: %v", pid, errno)
	}

	return id
}

// Ctrl-C in the hub's terminal goes to every program of its group, and git would leave
// half of the files. A filter that asks in that terminal would be stopped for good.
func TestCreate_GitHasNoTerminal(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	pid, goOn := filepath.Join(t.TempDir(), "pid"), filepath.Join(t.TempDir(), "go-on")

	write(t, filepath.Join(repo, ".gitattributes"), "app/a.txt filter=x\n")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "a filter")
	git(t, repo, "config", "filter.x.smudge", "echo $$ >'"+pid+"'; while [ ! -e '"+goOn+"' ]; do sleep 0.05; done; cat")

	head, made := git(t, repo, "rev-parse", "HEAD"), make(chan error, 1)
	go func() { made <- gitworktree.Create(t.Context(), repo, gitworktree.At(repo, "M1"), head) }()

	var filter int

	for deadline := time.Now().Add(20 * time.Second); filter == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		text, _ := os.ReadFile(pid) //nolint:gosec // the test's own file
		filter, _ = strconv.Atoi(strings.TrimSpace(string(text)))
	}

	theirs, ours := session(t, filter), session(t, 0)
	if filter == 0 || theirs == ours {
		t.Errorf("the filter %d is in the session %d, and we are in %d", filter, theirs, ours)
	}

	write(t, goOn, "")

	if err := <-made; err != nil {
		t.Error(err)
	}
}
