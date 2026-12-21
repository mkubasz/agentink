package hookprovider

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	lockWait     = 300 * time.Millisecond
	lockStaleAge = 10 * time.Second
	lockPoll     = 10 * time.Millisecond
)

// ReadFileTail reads at most maxBytes of the file's end, from the first whole
// line when it was cut (fail-open: a missing, empty or unreadable file is
// ok false).
func ReadFileTail(path string, maxBytes int64) ([]byte, bool) {
	p := strings.TrimSpace(path)
	if p == "" {
		return nil, false
	}

	f, err := os.Open(filepath.Clean(p))
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()

	st, err := f.Stat()
	if err != nil || st.IsDir() || st.Size() == 0 {
		return nil, false
	}

	truncated := false

	if st.Size() > maxBytes {
		if _, err := f.Seek(st.Size()-maxBytes, io.SeekStart); err != nil {
			return nil, false
		}

		truncated = true
	}

	buf, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(buf) == 0 {
		return nil, false
	}

	if truncated {
		if idx := bytes.IndexByte(buf, '\n'); idx >= 0 && idx+1 < len(buf) {
			buf = buf[idx+1:]
		}
	}

	return buf, true
}

// StatePath is the session's state file under the hooks directory dir, that
// directory created; "" for a session id that is not a plain identifier.
func StatePath(dataDir, dir, sessionID string) string {
	if sessionID == "" || strings.ContainsFunc(sessionID, func(r rune) bool {
		return r != '-' && r != '_' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
	}) {
		return ""
	}

	path := filepath.Join(dataDir, "hooks", dir)
	if err := os.MkdirAll(path, 0o700); err != nil {
		return ""
	}

	return filepath.Join(path, sessionID)
}

// LockFile takes an exclusive lock file within lockWait, so the hooks of
// parallel tool calls do not send the same words twice; a lock older than
// lockStaleAge belonged to a hook that died and is taken over.
func LockFile(path string) (unlock func(), ok bool) {
	deadline := time.Now().Add(lockWait)

	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // path from StatePath
		if err == nil {
			_ = f.Close()

			return func() { _ = os.Remove(path) }, true
		}

		if !errors.Is(err, os.ErrExist) {
			return nil, false
		}

		if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) > lockStaleAge {
			_ = os.Remove(path)

			continue
		}

		if time.Now().After(deadline) {
			return nil, false
		}

		time.Sleep(lockPoll)
	}
}
