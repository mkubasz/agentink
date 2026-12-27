package contracts_test

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/api"
)

type navigation struct {
	Version int            `json:"version"`
	Classes map[string]int `json:"windowClassesDp"`
	Groups  []struct {
		ID string `json:"id"`
	} `json:"groups"`
	Destinations []struct {
		ID, View, Group, Shortcut string
		PinnedFooter              bool `json:"pinnedFooter"`
	} `json:"destinations"`
}

func loadNavigation(t *testing.T) navigation {
	t.Helper()

	raw, err := os.ReadFile("navigation.json")
	if err != nil {
		t.Fatal(err)
	}

	var nav navigation
	if err := json.Unmarshal(raw, &nav); err != nil {
		t.Fatal(err)
	}

	return nav
}

func webViews(t *testing.T) map[string]bool {
	t.Helper()

	html, err := os.ReadFile("../desktop/ui/assets/index.html")
	if err != nil {
		t.Fatal(err)
	}

	views := map[string]bool{}
	for _, m := range regexp.MustCompile(`data-view="([a-z-]+)"`).FindAllStringSubmatch(string(html), -1) {
		views[m[1]] = true
	}

	return views
}

// TestNavigation_MatchesTheWebUI keeps the tablet navigation model and the web UI's top-level views in step
// (INK-64): every destination must be a real data-view of the UI, ids and shortcuts unique, one pinned footer.
func TestNavigation_MatchesTheWebUI(t *testing.T) {
	t.Parallel()

	nav, views := loadNavigation(t), webViews(t)

	groups := map[string]bool{}
	for _, g := range nav.Groups {
		groups[g.ID] = true
	}

	seen, pinned := map[string]bool{}, 0

	for _, d := range nav.Destinations {
		if seen["id:"+d.ID] || seen["key:"+d.Shortcut] {
			t.Errorf("duplicate id or shortcut: %+v", d)
		}

		seen["id:"+d.ID], seen["key:"+d.Shortcut] = true, true

		if !views[d.View] || !groups[d.Group] {
			t.Errorf("destination %q: view %q or group %q is unknown", d.ID, d.View, d.Group)
		}

		if d.PinnedFooter {
			pinned++
		}
	}

	if pinned != 1 {
		t.Errorf("want exactly one pinned footer destination, got %d", pinned)
	}

	if c := nav.Classes; c["medium"] != 600 || c["expanded"] != 840 || c["large"] != 1200 {
		t.Errorf("window classes = %v", c)
	}
}

// TestHubStatusFixture_DecodesStrictlyIntoTheAPIType pins contracts/examples/hub-status/status.json to the Go
// api.Status type; the Kotlin HubClientTest decodes the same file into HubStatus (INK-64, G5).
func TestHubStatusFixture_DecodesStrictlyIntoTheAPIType(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("examples/hub-status/status.json")
	if err != nil {
		t.Fatal(err)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	var st api.Status
	if err := dec.Decode(&st); err != nil {
		t.Fatal(err)
	}

	if st.Version != "f107349" || st.Projects != 3 || len(st.AgentProfiles) != 1 || !st.AgentLaunchEnabled {
		t.Fatalf("decoded %+v", st)
	}
}
