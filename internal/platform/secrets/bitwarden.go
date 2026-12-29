package secrets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Runner runs an external program with an argument vector (never a shell) and returns its stdout.
// It never returns stderr text to the caller: stderr may name items.
type Runner interface {
	Run(ctx context.Context, name string, args, env []string) (stdout []byte, exitCode int, err error)
}

// DefaultBitwardenTimeout bounds one `bw` call so a locked vault cannot hang a backup.
const DefaultBitwardenTimeout = 20 * time.Second

// BitwardenResolver serves secret:pm:<item>[/<field>] with the Bitwarden CLI (INK-52 Q2 = B).
// The field is password (the default), username, totp, notes, uri, or the name of a custom field.
// A BW_SESSION token comes from the environment of the hub and goes to the child's environment
// only, never into argv or logs.
type BitwardenResolver struct {
	// Binary is the program to run; "bw" when empty.
	Binary string
	// Timeout bounds one call; DefaultBitwardenTimeout when zero.
	Timeout time.Duration
	// Runner runs the program; a real one when nil.
	Runner Runner
	// Lookup reads BW_SESSION and the few variables the CLI needs; os.LookupEnv when nil.
	Lookup func(string) (string, bool)
}

var bwBuiltinFields = map[string]bool{"password": true, "username": true, "totp": true, "notes": true, "uri": true}

// Resolve implements Resolver.
func (b BitwardenResolver) Resolve(ctx context.Context, ref string) (*Secret, error) {
	scheme, name, err := ParseRef(ref)
	if err != nil || scheme != SchemePM {
		return nil, fmt.Errorf("%w: %s", ErrBadRef, ref)
	}

	item, field := name, "password"
	if i := strings.LastIndex(name, "/"); i > 0 && i < len(name)-1 {
		item, field = name[:i], name[i+1:]
	}

	// An item that starts with "-" would be read as a flag by the CLI.
	if strings.HasPrefix(item, "-") || strings.HasPrefix(field, "-") || strings.ContainsRune(name, 0) {
		return nil, fmt.Errorf("%w: %s: the item and field must not start with '-'", ErrBadRef, ref)
	}

	timeout := b.Timeout
	if timeout <= 0 {
		timeout = DefaultBitwardenTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{"get", field, item}
	if !bwBuiltinFields[field] {
		args = []string{"get", "item", item}
	}

	out, code, err := b.run(ctx, args)
	if err != nil {
		return nil, b.unavailable(ctx, ref, code, err)
	}

	if bwBuiltinFields[field] {
		out = bytes.TrimSuffix(out, []byte("\n"))
		if len(out) == 0 {
			return nil, fmt.Errorf("%w: %s: the item has no %s", ErrUnavailable, ref, field)
		}

		return NewSecret(out), nil
	}

	return customField(out, ref, field)
}

func customField(out []byte, ref, field string) (*Secret, error) {
	var item struct {
		Fields []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"fields"`
	}

	if err := json.Unmarshal(out, &item); err != nil {
		clear(out)

		return nil, fmt.Errorf("%w: %s: unreadable answer from bw", ErrUnavailable, ref)
	}

	clear(out)

	for _, f := range item.Fields {
		if f.Name == field && f.Value != "" {
			return NewSecret([]byte(f.Value)), nil
		}
	}

	return nil, fmt.Errorf("%w: %s: the item has no custom field %q", ErrUnavailable, ref, field)
}

func (b BitwardenResolver) run(ctx context.Context, args []string) ([]byte, int, error) {
	bin := b.Binary
	if bin == "" {
		bin = "bw"
	}

	r := b.Runner
	if r == nil {
		r = execRunner{}
	}

	look := b.Lookup
	if look == nil {
		look = os.LookupEnv
	}

	var env []string

	for _, k := range []string{"PATH", "HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "BITWARDENCLI_APPDATA_DIR", "BW_SESSION", "BW_NOINTERACTION"} {
		if v, ok := look(k); ok {
			env = append(env, k+"="+v)
		}
	}

	env = append(env, "BW_NOINTERACTION=true")

	return r.Run(ctx, bin, args, env)
}

// unavailable maps a failure to words that name the reference and the reason, never stderr.
func (b BitwardenResolver) unavailable(ctx context.Context, ref string, code int, err error) error {
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return fmt.Errorf("%w: %s: the Bitwarden CLI (bw) is not installed", ErrUnavailable, ref)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("%w: %s: bw did not answer in time (is the vault locked? run bw unlock and export BW_SESSION)", ErrUnavailable, ref)
	default:
		return fmt.Errorf("%w: %s: bw failed (exit %d; is the vault unlocked and BW_SESSION set?)", ErrUnavailable, ref, code)
	}
}

type execRunner struct{}

const maxStderr = 4096

func (execRunner) Run(ctx context.Context, name string, args, env []string) ([]byte, int, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // an argument vector of fixed verbs and an item name checked above
	cmd.Env = env
	cmd.WaitDelay = time.Second

	var stdout bytes.Buffer

	cmd.Stdout = &limitedBuffer{buf: &stdout, max: maxSecretBytes}
	cmd.Stderr = &limitedBuffer{buf: &bytes.Buffer{}, max: maxStderr} // read nowhere: stderr may name items

	if err := cmd.Run(); err != nil {
		code := -1

		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}

		clear(stdout.Bytes())

		return nil, code, err //nolint:wrapcheck // classified by unavailable
	}

	return stdout.Bytes(), 0, nil
}

// limitedBuffer keeps at most max bytes and discards the rest without failing the child.
type limitedBuffer struct {
	buf *bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := l.max - l.buf.Len(); room > 0 {
		l.buf.Write(p[:min(len(p), room)])
	}

	return len(p), nil
}
