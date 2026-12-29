package secrets_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/secrets"
)

const theValue = "s3cr3t-VALUE-9f2"

func TestSecret_NeverPrintsOrMarshals(t *testing.T) {
	t.Parallel()

	s := secrets.NewSecret([]byte(theValue))

	var logs bytes.Buffer

	slog.New(slog.NewTextHandler(&logs, nil)).Info("resolved", "secret", s, "ptr", &s)

	for name, text := range map[string]string{
		"%v": fmt.Sprintf("%v", s), "%+v": fmt.Sprintf("%+v", s), "%#v": fmt.Sprintf("%#v", s),
		"%s": fmt.Sprintf("%s", s), "%q": fmt.Sprintf("%q", s), "%x": fmt.Sprintf("%x", s), "slog": logs.String(),
		"struct": fmt.Sprintf("%+v", struct{ S *secrets.Secret }{s}),
	} {
		if strings.Contains(text, theValue) || strings.Contains(text, fmt.Sprintf("%x", theValue)) {
			t.Errorf("%s leaks the value: %s", name, text)
		}
	}

	if _, err := json.Marshal(struct{ S *secrets.Secret }{s}); err == nil {
		t.Error("a Secret marshaled as JSON")
	}

	if got := string(s.Bytes()); got != theValue {
		t.Fatalf("Bytes() = %q", got)
	}

	s.Zero()

	if s.Len() != 0 || s.Bytes() != nil {
		t.Fatal("Zero did not clear the secret")
	}
}

func TestParseRef(t *testing.T) {
	t.Parallel()

	scheme, name, err := secrets.ParseRef("secret:pm:nas/password")
	if err != nil || scheme != "pm" || name != "nas/password" {
		t.Fatalf("%q %q %v", scheme, name, err)
	}

	for _, bad := range []string{"", "env:X", "secret:vault:x", "secret:env:", "secret:env:a b", theValue} {
		if _, _, err := secrets.ParseRef(bad); !errors.Is(err, secrets.ErrBadRef) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestEnvResolver(t *testing.T) {
	t.Parallel()

	r := secrets.EnvResolver{Lookup: func(k string) (string, bool) { return map[string]string{"KEY": theValue}[k], k == "KEY" }}

	s, err := r.Resolve(context.Background(), "secret:env:KEY")
	if err != nil || string(s.Bytes()) != theValue {
		t.Fatalf("%v", err)
	}

	_, err = r.Resolve(context.Background(), "secret:env:MISSING")
	if !errors.Is(err, secrets.ErrUnavailable) || !strings.Contains(err.Error(), "secret:env:MISSING") {
		t.Fatalf("missing: %v", err)
	}

	if _, err := r.Resolve(context.Background(), "secret:file:/x"); !errors.Is(err, secrets.ErrBadRef) {
		t.Fatalf("wrong scheme: %v", err)
	}
}

func TestFileResolver(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	good := filepath.Join(dir, "key")

	if err := os.WriteFile(good, []byte(theValue+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	open := filepath.Join(dir, "open")
	if err := os.WriteFile(open, []byte(theValue), 0o644); err != nil { //nolint:gosec // the test makes a world-readable file on purpose
		t.Fatal(err)
	}

	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	s, err := secrets.FileResolver{}.Resolve(ctx, "secret:file:"+good)
	if err != nil || string(s.Bytes()) != theValue {
		t.Fatalf("good: %v", err)
	}

	for name, ref := range map[string]string{
		"world readable": "secret:file:" + open, "empty": "secret:file:" + empty, "missing": "secret:file:" + dir + "/none",
		"relative": "secret:file:key", "directory": "secret:file:" + dir,
	} {
		_, err := secrets.FileResolver{}.Resolve(ctx, ref)
		if !errors.Is(err, secrets.ErrUnavailable) {
			t.Errorf("%s: %v", name, err)

			continue
		}

		if strings.Contains(err.Error(), theValue) {
			t.Errorf("%s: the error repeats the value", name)
		}
	}
}

type fakeRunner struct {
	out    string
	code   int
	err    error
	calls  [][]string
	envs   [][]string
	binary []string
	delay  time.Duration
}

func (f *fakeRunner) Run(ctx context.Context, name string, args, env []string) ([]byte, int, error) {
	f.calls = append(f.calls, args)
	f.envs = append(f.envs, env)
	f.binary = append(f.binary, name)

	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, -1, ctx.Err()
		}
	}

	return []byte(f.out), f.code, f.err
}

func bw(r secrets.Runner, env map[string]string) secrets.BitwardenResolver {
	return secrets.BitwardenResolver{Runner: r, Timeout: 200 * time.Millisecond, Lookup: func(k string) (string, bool) { v, ok := env[k]; return v, ok }}
}

func TestBitwarden_ArgvHasNoSecretAndTheSessionGoesToTheEnvironment(t *testing.T) {
	t.Parallel()

	run := &fakeRunner{out: theValue + "\n"}
	r := bw(run, map[string]string{"BW_SESSION": "session-token-xyz", "PATH": "/usr/bin", "AWS_SECRET_ACCESS_KEY": "other-hub-secret"})

	s, err := r.Resolve(context.Background(), "secret:pm:nas/password")
	if err != nil || string(s.Bytes()) != theValue {
		t.Fatalf("%v", err)
	}

	if want := []string{"get", "password", "nas"}; !slices.Equal(run.calls[0], want) {
		t.Fatalf("argv %v, want %v", run.calls[0], want)
	}

	if strings.Contains(strings.Join(run.calls[0], " "), "session-token-xyz") {
		t.Fatal("the session token is in argv")
	}

	env := strings.Join(run.envs[0], "\n")
	if !strings.Contains(env, "BW_SESSION=session-token-xyz") || strings.Contains(env, "other-hub-secret") {
		t.Fatalf("the child's environment is wrong: %v", run.envs[0])
	}

	// item with no field defaults to password; a custom field reads the item JSON
	run.out = `{"fields":[{"name":"token","value":"` + theValue + `"}]}`

	s, err = r.Resolve(context.Background(), "secret:pm:agentink/token")
	if err != nil || string(s.Bytes()) != theValue || !slices.Equal(run.calls[1], []string{"get", "item", "agentink"}) {
		t.Fatalf("custom field: %v %v", err, run.calls[1])
	}

	if _, err := r.Resolve(context.Background(), "secret:pm:agentink/nope"); !errors.Is(err, secrets.ErrUnavailable) {
		t.Fatalf("absent custom field: %v", err)
	}
}

func TestBitwarden_RefusesFlagLookingItemsAndMapsFailures(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	run := &fakeRunner{}

	if _, err := bw(run, nil).Resolve(ctx, "secret:pm:--session=x/password"); !errors.Is(err, secrets.ErrBadRef) || len(run.calls) != 0 {
		t.Fatalf("a flag-looking item reached bw: %v %v", err, run.calls)
	}

	for name, tc := range map[string]struct {
		run  *fakeRunner
		want string
	}{
		"missing binary": {&fakeRunner{err: exec.ErrNotFound, code: -1}, "not installed"},
		"locked":         {&fakeRunner{err: errors.New("exit status 1"), code: 1}, "unlocked"},
		"timeout":        {&fakeRunner{delay: time.Second}, "in time"},
	} {
		_, err := bw(tc.run, nil).Resolve(ctx, "secret:pm:nas/password")
		if !errors.Is(err, secrets.ErrUnavailable) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBitwarden_RealRunnerRunsAnArgumentVectorWithoutAShell(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	script := filepath.Join(dir, "bw")
	// echoes its arguments joined and the session variable, proving argv and env travel as given.
	body := "#!/bin/sh\nprintf '%s|%s|%s' \"$1\" \"$2\" \"$3\"\n"

	if err := os.WriteFile(script, []byte(body), 0o700); err != nil { //nolint:gosec // a test script
		t.Fatal(err)
	}

	r := secrets.BitwardenResolver{Binary: script, Lookup: func(string) (string, bool) { return "", false }}

	s, err := r.Resolve(context.Background(), "secret:pm:x;touch$(id)/password")
	if err != nil || string(s.Bytes()) != "get|password|x;touch$(id)" {
		t.Fatalf("argv was altered or the run failed: %v", err)
	}
}

func TestMux(t *testing.T) {
	t.Parallel()

	m := secrets.Mux{secrets.SchemeEnv: secrets.EnvResolver{Lookup: func(string) (string, bool) { return theValue, true }}}

	if s, err := m.Resolve(context.Background(), "secret:env:A"); err != nil || string(s.Bytes()) != theValue {
		t.Fatal(err)
	}

	if _, err := m.Resolve(context.Background(), "secret:pm:x"); !errors.Is(err, secrets.ErrUnknownScheme) {
		t.Fatalf("%v", err)
	}
}
