package platform_test

import (
	"path/filepath"
	"testing"

	"github.com/mkubasz/agentink/desktop/shell/platform"
)

func TestCurrent_DataDirEndsWithTheApplicationID(t *testing.T) {
	t.Parallel()

	dir, err := platform.Current().DataDir("com.example.app")
	if err != nil {
		t.Fatal(err)
	}

	if !filepath.IsAbs(dir) || filepath.Base(dir) != "com.example.app" {
		t.Fatalf("DataDir = %q", dir)
	}
}

func TestCurrent_QuitsOnInterrupt(t *testing.T) {
	t.Parallel()

	if len(platform.Current().QuitSignals()) == 0 {
		t.Fatal("no quit signals")
	}
}

func TestStub_IsHarmless(t *testing.T) {
	t.Parallel()

	var p platform.Platform = platform.Stub{Root: "/r"}
	if err := p.ChildStarted(nil); err != nil || p.ExeSuffix() != "" {
		t.Fatal("stub must do nothing")
	}
}
