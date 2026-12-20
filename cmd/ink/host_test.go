package main

import (
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/config"
)

func TestHostCLI_AddAllowLsRevoke(t *testing.T) {
	t.Parallel()

	socket, _ := daemon(t)
	run := func(want int, args ...string) result {
		t.Helper()

		r := ink(socket, map[string]string{config.EnvData: t.TempDir()}, "/", "", append([]string{"host"}, args...)...)
		if r.code != want {
			t.Fatalf("ink host %v: code=%d\n%s%s", args, r.code, r.stdout, r.stderr)
		}

		return r
	}

	for _, slug := range []string{"agentink", "other"} {
		if r := ink(socket, nil, "/", "", "project", "add", t.TempDir(), "--slug", slug); r.code != exitOK {
			t.Fatalf("project add: %+v", r)
		}
	}

	if r := run(exitOK, "ls"); !strings.Contains(r.stdout, "no machines") {
		t.Fatalf("ls on an empty hub: %q", r.stdout)
	}

	r := run(exitOK, "add", "vps-1", "--project", "agentink", "--ssh", "vps@vps-1.example")
	if !strings.Contains(r.stdout, "code: ") || !strings.Contains(r.stdout, "--host-listen") {
		t.Fatalf("add: %q", r.stdout)
	}

	if r := run(exitOK, "ls"); !strings.Contains(r.stdout, "vps-1") || !strings.Contains(r.stdout, "never_joined") || strings.Contains(r.stdout, "other") {
		t.Fatalf("ls: %q", r.stdout)
	}

	run(exitOK, "allow", "vps-1", "other")
	run(exitError, "allow", "vps-1", "nope")
	run(exitError, "allow", "vps-9", "other")

	if r := run(exitOK, "ls"); !strings.Contains(r.stdout, "agentink, other") {
		t.Fatalf("ls after allow: %q", r.stdout)
	}

	run(exitOK, "revoke", "vps-1", "--stop")

	if r := run(exitOK, "ls"); !strings.Contains(r.stdout, "revoked") || strings.Contains(r.stdout, "agentink") {
		t.Fatalf("ls after revoke: %q", r.stdout)
	}

	run(exitError, "revoke", "vps-9")
	run(exitUsage)
	run(exitUsage, "add")
	run(exitUsage, "join", "--hub", "127.0.0.1:1")
	run(exitError, "join", "--hub", "0.0.0.0:7443", "--code", "X")
}
