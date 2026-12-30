package tunnel_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkubasz/agentink/desktop/shell/tunnel"
)

const (
	target     = "http://127.0.0.1:8091"
	someHost   = "panel.example.com"
	someHeader = "X-Checked-By"
	someID     = "mine"
	third      = "third"

	keyProgram = "program"
	keyArgs    = "args"
	keyHost    = "host"
	keyJSON    = "json" // also what makes the third program print JSON
	keyNotice  = "notice"
	keyHeader  = "require_header"
	toGateway  = "{target}"
	publicName = "public.name" // where the third program prints its host name
)

// fields is a definition before it is written down.
type fields map[string]any

// standIn is the absolute path of testdata/<dir>/<name>.
func standIn(t *testing.T, dir, name string) string {
	t.Helper()

	path, err := filepath.Abs(filepath.Join("testdata", dir, name))
	if err != nil {
		t.Fatal(err)
	}

	return path
}

// good is a definition of the third program that passes; change replaces some of its fields, and a
// change to nil leaves the field out.
func good(t *testing.T, change fields) fields {
	t.Helper()

	d := fields{keyProgram: standIn(t, "bin", third), keyArgs: []string{toGateway}, keyHost: someHost, keyHeader: someHeader}

	for name, value := range change {
		if value == nil {
			delete(d, name)
		} else {
			d[name] = value
		}
	}

	return d
}

// write puts a definition in a folder of its own and returns the folder.
func write(t *testing.T, id string, d fields) string {
	t.Helper()

	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}

	return writeRaw(t, id, raw)
}

func writeRaw(t *testing.T, id string, raw []byte) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, id+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	return dir
}

func load(t *testing.T, d fields) (tunnel.Endpoint, error) {
	t.Helper()

	return tunnel.Load(t.Context(), write(t, someID, d), someID, target)
}

// ready is a definition from contracts/examples/tunnel.
func ready(t *testing.T, id string) fields {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "contracts", "examples", "tunnel", id+".json")) //nolint:gosec // a ready definition of this repository
	if err != nil {
		t.Fatal(err)
	}

	var d fields
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}

	return d
}

// filled is a ready definition with the stand-in as its program and every blank filled in.
func filled(t *testing.T, id string) fields {
	t.Helper()

	d := ready(t, id)
	d[keyProgram] = standIn(t, "bin", d[keyProgram].(string)) //nolint:errcheck,forcetypeassert // the contract says text

	if d[keyHost] == "<your host name>" {
		d[keyHost] = someHost
	}

	args := d[keyArgs].([]any) //nolint:errcheck,forcetypeassert // the contract says a list
	for i, arg := range args {
		if arg == "<your tunnel>" {
			args[i] = "ink"
		}
	}

	return d
}

func TestLoad_ReadyDefinitions(t *testing.T) {
	t.Parallel()

	for id, want := range map[string]tunnel.Endpoint{
		"tailscale": {
			Host: "mac.tail1234.ts.net", RequireHeader: "Tailscale-User-Login", Notice: "tailscale up",
			Args: []string{"serve", "--https=443", target},
		},
		"cloudflare": {
			Host: someHost, RequireHeader: "Cf-Access-Jwt-Assertion", Notice: "Cloudflare Access policy",
			Args: []string{"tunnel", "--no-autoupdate", "--config", "/dev/null", "run", "--url", target, "ink"},
		},
	} {
		t.Run(id, func(t *testing.T) {
			t.Parallel()

			d := filled(t, id)
			dir := write(t, id, d)

			got, err := tunnel.Load(t.Context(), dir, id, target)
			if err != nil {
				t.Fatal(err)
			}

			if got.Host != want.Host || got.Address != want.Host || got.RequireHeader != want.RequireHeader {
				t.Errorf("host %q, address %q, header %q", got.Host, got.Address, got.RequireHeader)
			}

			if !slices.Equal(got.Args, want.Args) || got.Program != d[keyProgram] {
				t.Errorf("runs %q with %q, want %q", got.Program, got.Args, want.Args)
			}

			if got.File != filepath.Join(dir, id+".json") || !strings.Contains(got.Notice, want.Notice) {
				t.Errorf("file %q, notice %q", got.File, got.Notice)
			}
		})
	}
}

// Nobody can start the ready file with its blanks by mistake.
func TestLoad_ReadyDefinitionsWithBlanksAreRefused(t *testing.T) {
	t.Parallel()

	d := ready(t, "cloudflare")
	d[keyProgram] = standIn(t, "bin", "cloudflared")

	if _, err := load(t, d); !errors.Is(err, tunnel.ErrDefinition) || !strings.Contains(err.Error(), "<your") {
		t.Errorf("err = %v", err)
	}
}

func TestLoad_AThirdProgramNeedsNoCode(t *testing.T) {
	t.Parallel()

	const odd = `$HOME;{{.X}}`

	got, err := load(t, good(t, fields{
		keyArgs: []string{"--to=127.0.0.1:{port}", "--name={host}", odd, "{target}/{port}"},
		keyHost: "Panel.Example.com:8443",
	}))
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"--to=127.0.0.1:8091", "--name=" + someHost, odd, target + "/8091"}; !slices.Equal(got.Args, want) {
		t.Errorf("args = %q, want %q", got.Args, want)
	}

	if got.Host != someHost || got.Address != someHost+":8443" {
		t.Errorf("host %q, address %q", got.Host, got.Address)
	}

	// A program that prints its state and still ends with an error has said its host name.
	for _, mode := range []string{keyJSON, "json-and-error"} {
		got, err := load(t, good(t, fields{keyHost: fields{keyArgs: []string{mode}, keyJSON: publicName}}))
		if err != nil || got.Host != someHost {
			t.Errorf("%s: host %q, err %v", mode, got.Host, err)
		}
	}
}

func TestLoad_SaysWhatIsWrong(t *testing.T) {
	t.Parallel()

	ask := func(mode, key string) fields {
		return fields{keyHost: fields{keyArgs: []string{mode}, keyJSON: key}, keyNotice: "ask the vendor"}
	}

	for name, tc := range map[string]struct {
		change fields
		want   error
		says   []string
	}{
		"no header":                 {fields{keyHeader: nil}, tunnel.ErrDefinition, []string{keyHeader}},
		"null as header":            {fields{keyHeader: json.RawMessage("null")}, tunnel.ErrDefinition, []string{keyHeader, "null"}},
		"unknown field":             {fields{"shell": "sh"}, tunnel.ErrDefinition, []string{"shell"}},
		"a blank":                   {fields{keyArgs: []string{toGateway, "<your tunnel>"}}, tunnel.ErrDefinition, []string{"<your tunnel>", "fill"}},
		"a blank as a question":     {fields{keyHost: fields{keyArgs: []string{keyJSON, "<how to ask>"}, keyJSON: "a"}}, tunnel.ErrDefinition, []string{"<how to ask>"}},
		"unknown placeholder":       {fields{keyArgs: []string{toGateway, "{hostname}"}}, tunnel.ErrDefinition, []string{"{hostname}"}},
		"no way to the gateway":     {fields{keyArgs: []string{"--name={host}"}}, tunnel.ErrDefinition, []string{toGateway, "{port}"}},
		"placeholder in a question": {fields{keyHost: fields{keyArgs: []string{keyJSON, toGateway}, keyJSON: "a"}}, tunnel.ErrDefinition, []string{toGateway}},
		"a relative path":           {fields{keyProgram: "./tool"}, tunnel.ErrDefinition, []string{"./tool"}},
		"program not found":         {fields{keyProgram: "no-such-tunnel-program", keyNotice: "ask the vendor"}, tunnel.ErrNotInstalled, []string{"no-such-tunnel-program", "full path", "note in the file: ask the vendor"}},
		"full path not found":       {fields{keyProgram: "/no/such/tunnel"}, tunnel.ErrNotInstalled, []string{"/no/such/tunnel"}},
		"a URL as host":             {fields{keyHost: "https://a.example"}, tunnel.ErrDefinition, []string{"https://a.example"}},
		"a host with port 0":        {fields{keyHost: "a.example:0"}, tunnel.ErrDefinition, []string{"a.example:0"}},
		"a host with port 70000":    {fields{keyHost: "a.example:70000"}, tunnel.ErrDefinition, []string{"a.example:70000"}},
		"missing key":               {ask(keyJSON, "public.nome"), tunnel.ErrNotReady, []string{" json`", "public.nome", "note in the file: ask the vendor"}},
		"a key inside a list":       {ask(keyJSON, "public.names.0"), tunnel.ErrNotReady, []string{"public.names.0"}},
		"a number":                  {ask(keyJSON, "public.port"), tunnel.ErrNotReady, []string{"public.port"}},
		"a URL printed":             {ask(keyJSON, "public.url"), tunnel.ErrNotReady, []string{"https://panel.example.com"}},
		"a long text printed":       {ask("long", "public.long"), tunnel.ErrNotReady, []string{"public.long", "…"}},
		"too much output":           {ask("flood", publicName), tunnel.ErrNotReady, []string{" flood`", "longer than"}},
		"output that is not JSON":   {ask("text", publicName), tunnel.ErrNotReady, []string{" text`", publicName, "log in first"}},
		"no DNS name": {fields{
			keyProgram: standIn(t, "nodns", "tailscale"), keyHost: fields{keyArgs: []string{"status", "--json"}, keyJSON: "Self.DNSName"},
		}, tunnel.ErrNotReady, []string{"status --json", "Self.DNSName"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := write(t, someID, good(t, tc.change))
			_, err := tunnel.Load(t.Context(), dir, someID, target)
			wantError(t, err, tc.want, append(tc.says, filepath.Join(dir, someID+".json")))

			if len(err.Error()) > 2000 {
				t.Errorf("the error has %d characters", len(err.Error()))
			}
		})
	}
}

// A header that browsers or proxies send by themselves is there without any check of the visitor.
func TestLoad_RefusesHeadersThatProveNoCheck(t *testing.T) {
	t.Parallel()

	for _, header := range []string{
		"Accept-Language", "Authorization", "Cache-Control", "Cf-Connecting-Ip", "Cf-Ray", "Connection", "Content-Length",
		"Content-Type", "Cookie", "Forwarded", "Host", "If-None-Match", "Origin", "Pragma", "Priority", "Referer", "Sec-Fetch-Site",
		"TE", "True-Client-Ip", "Upgrade-Insecure-Requests", "user-agent", "Via", "X-Forwarded-For", "X-Real-IP", "X-Request-Id",
	} {
		_, err := load(t, good(t, fields{keyHeader: header}))
		wantError(t, err, tunnel.ErrDefinition, []string{header})
	}

	for _, header := range []string{someHeader, "Tailscale-User-Login", "Cf-Access-Jwt-Assertion"} {
		if _, err := load(t, good(t, fields{keyHeader: header})); err != nil {
			t.Errorf("%s: %v", header, err)
		}
	}
}

// {port} is a port on 127.0.0.1, so a program told only that would miss a gateway on another address.
func TestLoad_PortNeedsAGatewayOnIPv4(t *testing.T) {
	t.Parallel()

	const v6 = "http://[::1]:8091"

	_, err := tunnel.Load(t.Context(), write(t, someID, good(t, fields{keyArgs: []string{"--to=127.0.0.1:{port}"}})), someID, v6)
	wantError(t, err, tunnel.ErrDefinition, []string{"{port}", "[::1]:8091", toGateway})

	got, err := tunnel.Load(t.Context(), write(t, someID, good(t, nil)), someID, v6)
	if err != nil || !slices.Equal(got.Args, []string{v6}) {
		t.Errorf("args = %q, err = %v", got.Args, err)
	}
}

// The schema looks at the last of two equal keys, so the loader has to use that one.
func TestLoad_TheLastHostCounts(t *testing.T) {
	t.Parallel()

	raw, err := json.Marshal(good(t, fields{keyHost: fields{keyArgs: []string{keyJSON}, keyJSON: publicName}}))
	if err != nil {
		t.Fatal(err)
	}

	dir := writeRaw(t, someID, []byte(`{"host":"first.example.com",`+string(raw[1:])))

	got, err := tunnel.Load(t.Context(), dir, someID, target)
	if err != nil || got.Host != someHost {
		t.Errorf("host %q, err %v", got.Host, err)
	}
}

func TestLoad_SaysWhenTheProgramDoesNotAnswer(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0)) // the time is up from the start
	defer cancel()

	d := good(t, fields{keyHost: fields{keyArgs: []string{keyJSON}, keyJSON: publicName}})
	_, err := tunnel.Load(ctx, write(t, someID, d), someID, target)
	wantError(t, err, tunnel.ErrNotReady, []string{"did not answer within"})
}

// wantError checks the kind of an error, what it tells, and that a terminal obeys nothing in it.
func wantError(t *testing.T, err, want error, says []string) {
	t.Helper()

	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}

	for _, text := range says {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("%q does not say %q", err, text)
		}
	}

	if strings.ContainsAny(err.Error(), "\x1b\r\n\u202e") {
		t.Errorf("%q is not plain text", err)
	}
}

func TestLoad_RefusesHiddenCharactersInEveryText(t *testing.T) {
	t.Parallel()

	for _, hidden := range []string{"a\x1b[2J", "a\u202eb", "a\u0085"} {
		for name, change := range map[string]fields{
			keyProgram:  {keyProgram: hidden},
			keyArgs:     {keyArgs: []string{toGateway, hidden}},
			keyHost:     {keyHost: hidden},
			"host.args": {keyHost: fields{keyArgs: []string{keyJSON, hidden}, keyJSON: "a"}},
			"host.json": {keyHost: fields{keyArgs: []string{keyJSON}, keyJSON: hidden}},
			keyHeader:   {keyHeader: hidden},
			keyNotice:   {keyNotice: hidden},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				dir := write(t, someID, good(t, change))
				_, err := tunnel.Load(t.Context(), dir, someID, target)
				wantError(t, err, tunnel.ErrDefinition, []string{filepath.Join(dir, someID+".json")})
			})
		}
	}
}

func TestLoad_FilesThatAreNoDefinition(t *testing.T) {
	t.Parallel()

	dir := write(t, someID, good(t, nil))

	for _, extra := range []string{"another.json", "Not-An-Id.json", "readme.txt"} {
		if err := os.WriteFile(filepath.Join(dir, extra), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	_, err := tunnel.Load(t.Context(), dir, "tailscael", target)
	wantError(t, err, tunnel.ErrNoDefinition, []string{
		filepath.Join(dir, "tailscael.json"), "another, " + someID, "docs/architecture/remote-access.md",
	})

	if strings.Contains(err.Error(), "Not-An-Id") {
		t.Errorf("%q offers a name that --tunnel does not take", err)
	}

	// Each of these is a definition that would work, but not under a name that --tunnel takes.
	fine, err := json.Marshal(good(t, nil))
	if err != nil {
		t.Fatal(err)
	}

	inner := filepath.Join(dir, "a")
	if err := os.Mkdir(inner, 0o700); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"../x", "a/b", "", "B", "c.d", "-e", strings.Repeat("a", 65)} {
		if err := os.WriteFile(filepath.Join(dir, id+".json"), fine, 0o600); err != nil {
			t.Fatal(err)
		}

		if _, err := tunnel.Load(t.Context(), dir, id, target); !errors.Is(err, tunnel.ErrNoDefinition) {
			t.Errorf("id %q: err = %v", id, err)
		}
	}

	for name, raw := range map[string]string{
		"not JSON": "program: x", "empty": "", "two documents": string(fine) + "{}",
		"too long": string(fine) + strings.Repeat(" ", 256<<10),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := writeRaw(t, someID, []byte(raw))
			_, err := tunnel.Load(t.Context(), dir, someID, target)
			wantError(t, err, tunnel.ErrDefinition, []string{filepath.Join(dir, someID+".json")})
		})
	}
}
