package profiles

import (
	"slices"
	"testing"

	"github.com/mkubasz/agentink/internal/agents/domain/activity"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// The keys a waiting mission offers come from its profile: agy's subagent
// banner, its command menu, an owner question; none when it does not wait.
func TestProfileWaitKeys(t *testing.T) {
	t.Parallel()

	cat := DefaultProfilesCatalog()
	agy, _ := cat.Get(activity.AgentAgy)
	pi, _ := cat.Get(activity.AgentPi)

	labels := make([]string, 0, len(agy.PermissionKeys))
	for _, k := range agy.PermissionKeys {
		labels = append(labels, k.Label)
	}

	if want := []string{"1 · Yes, run", "2 · Always (session)", "3 · Always (persist)", "4 · No, cancel", "Esc"}; !slices.Equal(labels, want) {
		t.Errorf("agy permission labels = %v, want %v", labels, want)
	}

	keysOf := func(ks []api.KeyAction) []string {
		out := make([]string, 0, len(ks))
		for _, k := range ks {
			out = append(out, k.Key)
		}

		return out
	}

	for _, tc := range []struct {
		name string
		p    ProfileConfig
		st   activity.ActivityState
		want []string
	}{
		{"agy subagent", agy, activity.ActivityState{State: activity.ActivityAwaitingPermission, Tool: "run_command", SubagentID: "s1"}, []string{"ctrl+k", "alt+j"}},
		{"agy command", agy, activity.ActivityState{State: activity.ActivityAwaitingPermission, Tool: "run_command"}, []string{"1", "2", "3", "4", "escape"}},
		{"agy question", agy, activity.ActivityState{State: activity.ActivityAwaitingPermission, Tool: "ask_question"}, []string{"1", "2", "3", "4", "escape"}},
		{"pi none", pi, activity.ActivityState{State: activity.ActivityAwaitingPermission, Tool: "bash"}, []string{}},
		{"agy idle", agy, activity.ActivityState{State: activity.ActivityAwaitingPrompt}, []string{}},
	} {
		if got := keysOf(tc.p.WaitKeys(tc.st)); !slices.Equal(got, tc.want) {
			t.Errorf("%s: WaitKeys = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// An operator's profile names its own keys; one rex could not read is refused.
func TestParseProfilesJSON_PermissionKeys(t *testing.T) {
	t.Parallel()

	ok := `{"profiles":[{"id":"x","binary":"x","subagent_permission_keys":[{"key":"ctrl+k","label":"Approve","answers":true}]}]}`

	cat, err := ParseProfilesJSON([]byte(ok))
	if err != nil {
		t.Fatalf("valid keys: %v", err)
	}

	p, _ := cat.Get("x")
	if len(p.SubagentPermissionKeys) != 1 || p.SubagentPermissionKeys[0].Key != "ctrl+k" || !p.SubagentPermissionKeys[0].Answers {
		t.Fatalf("parsed keys = %+v", p.SubagentPermissionKeys)
	}

	for _, bad := range []string{"ctrl+c; rm", "", "f13 x"} {
		raw := `{"profiles":[{"id":"x","binary":"x","permission_keys":[{"key":"` + bad + `","label":"L"}]}]}`
		if _, err := ParseProfilesJSON([]byte(raw)); err == nil {
			t.Errorf("key %q accepted", bad)
		}
	}
}
