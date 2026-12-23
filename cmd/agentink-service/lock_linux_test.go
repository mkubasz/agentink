package main

import "testing"

func TestProfileLock(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	first, err := lockProfile(dir)
	if err != nil {
		t.Fatal(err)
	}

	if second, err := lockProfile(dir); err == nil {
		_ = second.Close()

		t.Fatal("concurrent writer accepted")
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	next, err := lockProfile(dir)
	if err != nil {
		t.Fatal(err)
	}

	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
}
