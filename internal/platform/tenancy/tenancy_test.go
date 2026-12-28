package tenancy_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

const (
	ownerName    = "owner"
	romeCampaign = "rome-campaign"
	annaName     = "anna"
)

func TestScope_Validate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		scope tenancy.Scope
		ok    bool
	}{
		{"valid", tenancy.Scope{User: ownerName, Profile: romeCampaign}, true},
		{"digits first", tenancy.Scope{User: "1st", Profile: "p1"}, true},
		{"empty user", tenancy.Scope{Profile: "p"}, false},
		{"empty profile", tenancy.Scope{User: "u"}, false},
		{"upper case", tenancy.Scope{User: "Owner", Profile: "p"}, false},
		{"parent dir", tenancy.Scope{User: "u", Profile: ".."}, false},
		{"slash", tenancy.Scope{User: "u", Profile: "a/b"}, false},
		{"backslash", tenancy.Scope{User: `a\b`, Profile: "p"}, false},
		{"leading dash", tenancy.Scope{User: "-u", Profile: "p"}, false},
		{"too long", tenancy.Scope{User: "u", Profile: strings.Repeat("a", 65)}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.scope.Validate()
			if tt.ok && err != nil {
				t.Fatalf("Validate() = %v, want nil", err)
			}

			if !tt.ok && !errors.Is(err, tenancy.ErrInvalidScope) {
				t.Fatalf("Validate() = %v, want ErrInvalidScope", err)
			}
		})
	}
}

func TestScope_DirLayout(t *testing.T) {
	t.Parallel()

	data := filepath.Join(t.TempDir(), "data")
	scope := tenancy.Scope{User: ownerName, Profile: romeCampaign}

	dir, err := scope.Dir(data)
	if err != nil {
		t.Fatal(err)
	}

	if want := filepath.Join(data, "users", ownerName, "profiles", romeCampaign); dir != want {
		t.Fatalf("Dir = %q, want %q", dir, want)
	}

	if got, want := tenancy.InstanceDir(data), filepath.Join(data, "instance"); got != want {
		t.Fatalf("InstanceDir = %q, want %q", got, want)
	}

	if _, err := (tenancy.Scope{User: "u", Profile: ".."}).Dir(data); !errors.Is(err, tenancy.ErrInvalidScope) {
		t.Fatalf("Dir with a traversing profile = %v, want ErrInvalidScope", err)
	}
}

// TestScope_Isolation is the isolation suite of INK-66 in its first form: two
// scopes never share a directory, not even by prefix, so one profile's store
// cannot be reached from another's.
func TestScope_Isolation(t *testing.T) {
	t.Parallel()

	data := t.TempDir()
	scopes := []tenancy.Scope{
		{User: ownerName, Profile: "rome"},
		{User: ownerName, Profile: romeCampaign},
		{User: annaName, Profile: "rome"},
	}

	var dirs []string

	for _, scope := range scopes {
		dir, err := scope.Dir(data)
		if err != nil {
			t.Fatal(err)
		}

		dirs = append(dirs, dir+string(filepath.Separator))
	}

	for i, a := range dirs {
		for j, b := range dirs {
			if i != j && strings.HasPrefix(a, b) {
				t.Fatalf("%q lies inside %q", a, b)
			}
		}
	}
}

func TestContext_RoundTrip(t *testing.T) {
	t.Parallel()

	if _, ok := tenancy.FromContext(context.Background()); ok {
		t.Fatal("empty context reported a scope")
	}

	want := tenancy.Scope{User: ownerName, Profile: "default"}

	got, ok := tenancy.FromContext(tenancy.WithScope(context.Background(), want))
	if !ok || got != want {
		t.Fatalf("FromContext = %v, %v; want %v", got, ok, want)
	}
}

func TestDefaultScope_IsValid(t *testing.T) {
	t.Parallel()

	if err := tenancy.DefaultScope().Validate(); err != nil {
		t.Fatalf("DefaultScope is invalid: %v", err)
	}
}
