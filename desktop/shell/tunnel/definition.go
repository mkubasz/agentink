package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/contracts"
	"github.com/mkubasz/agentink/internal/platform/plaintext"
)

const (
	maxDefinition = 256 << 10
	maxQuoted     = 400     // characters of a program's own words in an error
	maxAnswer     = 8 << 20 // what a program may print when it is asked for its host name
	extension     = ".json"
	manual        = "docs/architecture/remote-access.md"
)

const (
	placeTarget = "{target}"
	placePort   = "{port}"
	placeHost   = "{host}"

	portHost = "127.0.0.1" // where {port} is, by the contract
)

// statusTimeout bounds the command that asks a program for its host name.
var statusTimeout = 15 * time.Second

var (
	validID     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	placeholder = regexp.MustCompile(`\{[a-z]+\}`)
	blank       = regexp.MustCompile(`^<.*>$`)
)

// definition is contracts/tunnel.schema.json.
type definition struct {
	Program       string   `json:"program"`
	Args          []string `json:"args"`
	Host          question `json:"host"`
	RequireHeader string   `json:"require_header"`
	Notice        string   `json:"notice"`
}

// question is a host name, or how to ask the program for it.
type question struct {
	Name string   `json:"-"`
	Args []string `json:"args"`
	JSON string   `json:"json"`
}

func (q *question) UnmarshalJSON(raw []byte) error {
	*q = question{} // of two equal keys the last one counts, as in the schema

	if bytes.HasPrefix(raw, []byte(`"`)) {
		return json.Unmarshal(raw, &q.Name) //nolint:wrapcheck // Load names the file
	}

	type plain question // without this method

	return json.Unmarshal(raw, (*plain)(q)) //nolint:wrapcheck // Load names the file
}

// Load reads the definition <dir>/<id>.json and works out what to run for the gateway at target. It
// may ask the program for its host name, and it publishes nothing.
func Load(ctx context.Context, dir, id, target string) (Endpoint, error) {
	if !validID.MatchString(id) {
		return Endpoint{}, fmt.Errorf("%w: %q is no id (small letters, digits, - and _)", ErrNoDefinition, id)
	}

	path := filepath.Join(dir, id+extension)

	raw, err := read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Endpoint{}, fmt.Errorf("%w: %s does not exist (%s); %s says how to copy a ready one",
			ErrNoDefinition, path, others(dir), manual)
	}

	if err != nil {
		return Endpoint{}, fmt.Errorf("%s: %w: %w", path, ErrDefinition, err)
	}

	e, err := prepare(ctx, raw, target)
	if err != nil {
		return Endpoint{}, fmt.Errorf("%s: %w", path, err)
	}

	e.File = path

	return e, nil
}

func read(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // <data>/instance/tunnels/<id>.json with a checked id
	if err != nil {
		return nil, err //nolint:wrapcheck // Load names the file
	}

	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, maxDefinition+1))
	if err != nil {
		return nil, err //nolint:wrapcheck // Load names the file
	}

	if len(raw) > maxDefinition {
		return nil, fmt.Errorf("longer than %d KB", maxDefinition>>10) //nolint:err113 // wrapped in ErrDefinition
	}

	return raw, nil
}

// others lists the ids in the folder, for a mistyped one.
func others(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "there are no definitions yet"
	}

	var ids []string

	for _, entry := range entries {
		if id, ok := strings.CutSuffix(entry.Name(), extension); ok && validID.MatchString(id) {
			ids = append(ids, id)
		}
	}

	if len(ids) == 0 {
		return "there are no definitions yet"
	}

	return "defined: " + strings.Join(ids, ", ")
}

func prepare(ctx context.Context, raw []byte, target string) (Endpoint, error) {
	d, err := parse(raw)
	if err != nil {
		return Endpoint{}, err
	}

	at, err := url.Parse(target)
	if err != nil {
		return Endpoint{}, fmt.Errorf("tunnel: the gateway's address: %w", err)
	}

	if at.Hostname() != portHost && strings.Contains(strings.Join(d.Args, " "), placePort) {
		return Endpoint{}, wrong("%s is a port on %s, but the gateway is at %s; use %s", placePort, portHost, at.Host, placeTarget)
	}

	program, err := find(d.Program)
	if err != nil {
		return Endpoint{}, d.noted(err)
	}

	host, address, err := d.Host.resolve(ctx, program)
	if err != nil {
		return Endpoint{}, d.noted(err)
	}

	fill := strings.NewReplacer(placeTarget, target, placePort, at.Port(), placeHost, host)
	args := make([]string, len(d.Args))

	for i, arg := range d.Args {
		args[i] = fill.Replace(arg)
	}

	return Endpoint{
		Host: host, Address: address, RequireHeader: d.RequireHeader, Notice: d.Notice, Program: program, Args: args,
	}, nil
}

// noted adds the file's note to an error that the owner solves outside the file.
func (d definition) noted(err error) error {
	if errors.Is(err, ErrDefinition) {
		return err
	}

	return withNote(err, d.Notice)
}

func withNote(err error, notice string) error {
	if notice == "" {
		return err
	}

	return fmt.Errorf("%w; note in the file: %s", err, notice)
}

// parse checks everything about a definition that needs neither the disk nor the program.
func parse(raw []byte) (definition, error) {
	var d definition

	if err := contracts.Validate(contracts.Tunnel, raw); err != nil {
		return d, wrong("%s", plaintext.Line(err.Error()))
	}

	if err := json.Unmarshal(raw, &d); err != nil {
		return d, wrong("%s", plaintext.Line(err.Error()))
	}

	texts := slices.Concat([]string{d.Program, d.Host.Name, d.Host.JSON, d.Notice}, d.Args, d.Host.Args)
	for _, text := range texts {
		if plaintext.Line(text) != text {
			return d, wrong("%q holds a control or hidden character", text)
		}

		if blank.MatchString(text) {
			return d, wrong("fill in %q", text)
		}
	}

	if err := checkPlaceholders(d); err != nil {
		return d, err
	}

	if sentByAnyone(d.RequireHeader) {
		return d, wrong("`require_header` %q is sent by browsers and proxies; name the header that the check of the visitor adds", d.RequireHeader)
	}

	return d, nil
}

func wrong(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrDefinition, fmt.Sprintf(format, args...))
}

func checkPlaceholders(d definition) error {
	aimed := false

	for _, arg := range d.Args {
		for _, word := range placeholder.FindAllString(arg, -1) {
			switch word {
			case placeTarget, placePort:
				aimed = true
			case placeHost:
			default:
				return wrong("%q in `args` is none of %s, %s and %s", word, placeTarget, placePort, placeHost)
			}
		}
	}

	if !aimed {
		return wrong("`args` needs %s or %s, so that the tunnel ends at the gateway", placeTarget, placePort)
	}

	for _, arg := range d.Host.Args {
		if word := placeholder.FindString(arg); word != "" {
			return wrong("%q cannot be used in `host`", word)
		}
	}

	return nil
}

// sentByAnyone tells whether a header comes with requests that nobody checked: browsers and proxies
// add these by themselves. A name that ends in -ip or -ray is a proxy's note of the visitor's address
// or of the request. The list cannot be complete.
func sentByAnyone(header string) bool {
	h := strings.ToLower(header)

	if slices.Contains([]string{
		"authorization", "cache-control", "connection", "cookie", "date", "dnt", "expect", "forwarded", "from", "host", "keep-alive",
		"origin", "pragma", "priority", "range", "referer", "te", "traceparent", "tracestate", "trailer", "transfer-encoding",
		"upgrade", "upgrade-insecure-requests", "user-agent", "via", "x-request-id", "x-requested-with",
	}, h) {
		return true
	}

	return slices.ContainsFunc([]string{"accept", "content-", "if-", "proxy-", "sec-", "x-forwarded-"}, func(prefix string) bool {
		return strings.HasPrefix(h, prefix)
	}) || strings.HasSuffix(h, "-ip") || strings.HasSuffix(h, "-ray")
}

// find resolves a program: a full path, or a name on PATH. A relative path would depend on the folder
// agentink-web was started in.
func find(program string) (string, error) {
	if !filepath.IsAbs(program) && strings.ContainsAny(program, `/\`) {
		return "", wrong("`program` %q has to be a name on PATH or a full path", program)
	}

	path, err := exec.LookPath(program)
	if err != nil {
		return "", fmt.Errorf("%w: %q; install it, or write the full path in `program` of this file", ErrNotInstalled, program)
	}

	return path, nil
}

// resolve returns the public host name, and the address with its port when the definition has one.
func (q question) resolve(ctx context.Context, program string) (host, address string, err error) {
	if q.Name == "" {
		host, err = q.ask(ctx, program)

		return host, host, err
	}

	name, port, hasPort := strings.Cut(q.Name, ":")
	if host = cleanHost(name); host == "" {
		return "", "", wrong("`host` %q is not a host name such as panel.example.com", q.Name)
	}

	if !hasPort {
		return host, host, nil
	}

	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 {
		return "", "", wrong("`host` %q does not end with a port", q.Name)
	}

	return host, host + ":" + strconv.FormatUint(number, 10), nil
}

// ask runs the program and reads the host name from the JSON it prints.
func (q question) ask(ctx context.Context, program string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()

	out, errOut := &capped{max: maxAnswer}, &capped{max: maxDefinition}

	cmd := exec.CommandContext(ctx, program, q.Args...) //nolint:gosec // the owner's own definition, without a shell
	cmd.Stdout, cmd.Stderr = out, errOut
	cmd.WaitDelay = stopGrace

	runErr := cmd.Run()

	// A program that is signed out may print its state and still end with an error, so the output decides.
	name, why := lookUp(out.buf.Bytes(), strings.Split(q.JSON, "."))
	if why == "" {
		if host := cleanHost(name); host != "" {
			return host, nil
		}

		why = fmt.Sprintf("%q is not a host name", shorten(name))
	}

	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		why = fmt.Sprintf("it did not answer within %s", statusTimeout)
	case out.full:
		why = fmt.Sprintf("the output is longer than %d MB", maxAnswer>>20)
	case runErr != nil:
		why += "; " + runErr.Error()
	}

	if said := shorten(plaintext.Line(errOut.buf.String())); said != "" {
		why += "; it said: " + said
	}

	return "", fmt.Errorf("%w: `%s %s` gave no host name at %q: %s",
		ErrNotReady, program, strings.Join(q.Args, " "), q.JSON, why)
}

// capped keeps the first max bytes and drops the rest, so that a program that prints without end
// does not fill the memory until the time is up.
type capped struct {
	buf  bytes.Buffer
	max  int
	full bool
}

func (c *capped) Write(p []byte) (int, error) {
	kept := p[:min(len(p), c.max-c.buf.Len())]
	c.full = c.full || len(kept) < len(p)

	_, _ = c.buf.Write(kept) // a bytes.Buffer never fails

	return len(p), nil
}

// lookUp walks keys through JSON objects to a text, or says why it cannot.
func lookUp(raw []byte, keys []string) (value, why string) {
	var node any

	if err := json.Unmarshal(raw, &node); err != nil {
		return "", "the output is not JSON"
	}

	for _, key := range keys {
		object, ok := node.(map[string]any)
		if !ok {
			return "", fmt.Sprintf("%q is not inside an object", key)
		}

		if node, ok = object[key]; !ok {
			return "", fmt.Sprintf("there is no %q", key)
		}
	}

	value, ok := node.(string)
	if !ok {
		return "", "the value is not a text"
	}

	return value, ""
}

func shorten(s string) string {
	if runes := []rune(s); len(runes) > maxQuoted {
		return string(runes[:maxQuoted]) + "…"
	}

	return s
}
