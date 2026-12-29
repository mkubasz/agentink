package local_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/backups/backuptest"
	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/backups/target/local"
)

func TestLocal_Conformance(t *testing.T) {
	t.Parallel()

	backuptest.RunTargetConformance(t, func(t *testing.T) domain.Target {
		t.Helper()

		tg, err := local.New(filepath.Join(t.TempDir(), "backups"))
		if err != nil {
			t.Fatal(err)
		}

		return tg
	})
}

func TestLocal_ModesAndTemporaryFilesStayHidden(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "b")

	tg, err := local.New(root)
	if err != nil {
		t.Fatal(err)
	}

	if err := tg.Put(ctx, "s1/instance/a.age", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}

	for p, want := range map[string]os.FileMode{root: 0o700, filepath.Join(root, "s1"): 0o700, filepath.Join(root, "s1/instance/a.age"): 0o600} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v", p, info.Mode().Perm(), err)
		}
	}

	// a crash leaves a temporary file: it is never listed, never readable, and not an object
	if err := os.WriteFile(filepath.Join(root, "s1", ".part-123"), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}

	objs, _ := tg.List(ctx, "")
	if len(objs) != 1 || objs[0].Key != "s1/instance/a.age" {
		t.Fatalf("%v", objs)
	}
}

func TestLocal_PutFailsWholeNotHalf(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	tg, _ := local.New(filepath.Join(t.TempDir(), "b"))

	if err := tg.Put(ctx, "s1/a", strings.NewReader("old")); err != nil {
		t.Fatal(err)
	}

	cancel()

	if err := tg.Put(ctx, "s1/a", bytes.NewReader(bytes.Repeat([]byte("x"), 1<<20))); err == nil {
		t.Fatal("a cancelled put succeeded")
	}

	rc, err := tg.Get(context.Background(), "s1/a")
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rc.Close() }()

	buf := make([]byte, 16)
	n, _ := rc.Read(buf)

	if string(buf[:n]) != "old" {
		t.Fatalf("the old object was damaged: %q", buf[:n])
	}

	if objs, _ := tg.List(context.Background(), ""); len(objs) != 1 {
		t.Fatalf("a temporary file is listed: %v", objs)
	}
}

func TestLocal_RefusesARootInsideTheSweptData(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	instance := filepath.Join(data, "instance")
	users := filepath.Join(data, "users")

	for _, root := range []string{instance, filepath.Join(instance, "backups"), filepath.Join(users, "owner", "x"), users, data} {
		if _, err := local.New(root, instance, users); !errors.Is(err, local.ErrInsideData) {
			t.Errorf("%s accepted", root)
		}
	}

	if _, err := local.New(filepath.Join(data, "backups"), instance, users); err != nil {
		t.Fatalf("the default directory was refused: %v", err)
	}
}

func TestLocal_DeleteRemovesEmptyDirectories(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "b")
	tg, _ := local.New(root)

	_ = tg.Put(ctx, "s1/instance/deep/a", strings.NewReader("x"))

	if err := tg.Delete(ctx, "s1/instance/deep/a"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(root, "s1")); err == nil {
		t.Fatal("the emptied set directory is still there")
	}

	if _, err := os.Stat(root); err != nil {
		t.Fatal("the root must stay")
	}
}
