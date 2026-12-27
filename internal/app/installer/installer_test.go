package installer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunLinuxFolderPicker_DistinguishesCancelFromToolAndSpawnErrors(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("unix shell script picker fixture")
	}

	dir := t.TempDir()

	writeScript := func(name, body string) string {
		t.Helper()

		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { //nolint:gosec // test fixture executable
			t.Fatal(err)
		}

		return p
	}

	cases := []struct {
		name      string
		bin       string
		wantPath  string
		wantCanc  bool
		wantErr   bool
		errSubstr string
	}{
		{name: "ok", bin: writeScript("picker-ok.sh", `printf '/tmp/my-repo\n'`), wantPath: "/tmp/my-repo"},
		{name: "cancel exit 1", bin: writeScript("picker-cancel.sh", `exit 1`), wantCanc: true},
		{name: "tool error exit 2", bin: writeScript("picker-fail.sh", `echo 'cannot open display :0' >&2; exit 2`), wantErr: true, errSubstr: "cannot open display :0"},
		{name: "missing binary", bin: filepath.Join(dir, "does-not-exist"), wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			picked, cancelled, err := runLinuxFolderPicker(context.Background(), tc.bin)
			if (err != nil) != tc.wantErr || cancelled != tc.wantCanc || picked != tc.wantPath {
				t.Fatalf("got (%q, cancelled=%v, err=%v), want (%q, cancelled=%v, wantErr=%v)",
					picked, cancelled, err, tc.wantPath, tc.wantCanc, tc.wantErr)
			}

			if tc.errSubstr != "" && !strings.Contains(err.Error(), tc.errSubstr) {
				t.Fatalf("err = %q, want substring %q", err.Error(), tc.errSubstr)
			}
		})
	}
}

func TestFolderPicker_InspectProjectFolder(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "My.Cool Repo")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(dir, "specs"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := inspectProjectFolder(dir)
	if got.Path != filepath.Clean(dir) || got.Name != "My.Cool Repo" || got.Slug != "my-cool-repo" ||
		got.Type != "go" || got.SpecsDir != "specs" || !got.IsGit || got.Cancelled {
		t.Fatalf("inspectProjectFolder = %+v", got)
	}
}
