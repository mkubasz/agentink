package web

import (
	"encoding/json"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/contracts"
	worldsdomain "github.com/mkubasz/agentink/internal/worlds/domain"
)

// worldAssetBudget is the per-world artwork limit (INK-14 set 2 MB; INK-45 raised it to 100 MiB at the owner's request).
const worldAssetBudget = 100 << 20

var assetPathRE = regexp.MustCompile(`"(/assets/[^"]+)"`)

type worldManifest struct {
	ID         string `json:"id"`
	Campaigns  string `json:"campaigns"`
	Characters string `json:"characters"`
	EmpireMap  string `json:"empireMap"`
	Explorers  string `json:"explorers"`
	Landmarks  string `json:"landmarks"`
	Theme      struct {
		Stylesheet *string `json:"stylesheet"`
	} `json:"theme"`
}

func readManifest(t *testing.T, assets fs.FS, id string) ([]byte, worldManifest) {
	t.Helper()

	raw, err := fs.ReadFile(assets, path.Join("worlds", id, "world.json"))
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}

	if err := contracts.Validate(contracts.World, raw); err != nil {
		t.Fatalf("manifest does not match the contract: %v", err)
	}

	var m worldManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}

	return raw, m
}

func checkReferencedAssets(t *testing.T, assets fs.FS, raw []byte) {
	t.Helper()

	for _, ref := range assetPathRE.FindAllSubmatch(raw, -1) {
		if _, err := fs.Stat(assets, strings.TrimPrefix(string(ref[1]), "/assets/")); err != nil {
			t.Errorf("referenced asset %s is missing", ref[1])
		}
	}
}

func worldAssetBytes(assets fs.FS, id string) int64 {
	var total int64

	_ = fs.WalkDir(assets, path.Join("worlds", id), func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}

		if info, ierr := e.Info(); ierr == nil && !strings.HasSuffix(p, ".md") {
			total += info.Size()
		}

		return nil
	})

	return total
}

func checkThemeStylesheet(t *testing.T, assets fs.FS, id string, sheet *string) {
	t.Helper()

	if sheet == nil {
		return
	}

	css, err := fs.ReadFile(assets, strings.TrimPrefix(*sheet, "/assets/"))
	if err != nil {
		t.Fatal(err)
	}

	s := string(css)
	if strings.Contains(s, "url(") || strings.Contains(s, "@import") || strings.Contains(s, "expression(") {
		t.Error("theme stylesheet may hold tokens only (no url, @import)")
	}

	if !strings.Contains(s, `:root[data-world="`+id+`"]`) {
		t.Error("theme stylesheet must be scoped to its world")
	}
}

func checkCampaigns(t *testing.T, assets fs.FS, ref string) {
	t.Helper()

	if ref == "" {
		return
	}

	raw, err := fs.ReadFile(assets, strings.TrimPrefix(ref, "/assets/"))
	if err != nil {
		t.Fatalf("campaigns: %v", err)
	}

	if err := contracts.Validate(contracts.Campaigns, raw); err != nil {
		t.Errorf("campaigns do not match the contract: %v", err)
	}
}

// TestWorldPacks_Conformance holds every pack to the same template (ADR 0029).
func TestWorldPacks_Conformance(t *testing.T) {
	t.Parallel()

	assets, err := fs.Sub(embeddedAssetsFS, "assets")
	if err != nil {
		t.Fatal(err)
	}

	dirs, err := fs.ReadDir(assets, "worlds")
	if err != nil {
		t.Fatal(err)
	}

	if len(dirs) != len(worldsdomain.Known()) {
		t.Errorf("%d world packs on disk, %d known to the server", len(dirs), len(worldsdomain.Known()))
	}

	seen := map[string]bool{}

	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}

		id := d.Name()
		seen[id] = true

		t.Run(id, func(t *testing.T) {
			t.Parallel()

			raw, m := readManifest(t, assets, id)
			if m.ID != id {
				t.Errorf("manifest id %q does not match directory %q", m.ID, id)
			}

			checkReferencedAssets(t, assets, raw)

			if total := worldAssetBytes(assets, id); total > worldAssetBudget {
				t.Errorf("world assets are %d bytes, budget %d", total, worldAssetBudget)
			}

			checkThemeStylesheet(t, assets, id, m.Theme.Stylesheet)
			checkCampaigns(t, assets, m.Campaigns)
			checkPackFile(t, assets, contracts.Characters, m.Characters)
			checkPackFile(t, assets, contracts.EmpireMap, m.EmpireMap)
			checkPackFile(t, assets, contracts.Explorers, m.Explorers)
			checkPackFile(t, assets, contracts.Landmarks, m.Landmarks)
		})
	}

	for _, want := range worldsdomain.Known() {
		if !seen[want] {
			t.Errorf("world pack %q is missing", want)
		}
	}
}

func checkPackFile(t *testing.T, assets fs.FS, contract, ref string) {
	t.Helper()

	if ref == "" {
		return
	}

	raw, err := fs.ReadFile(assets, strings.TrimPrefix(ref, "/assets/"))
	if err != nil {
		t.Fatalf("%s: %v", contract, err)
	}

	if err := contracts.Validate(contract, raw); err != nil {
		t.Errorf("%s does not match the contract: %v", contract, err)
	}

	checkReferencedAssets(t, assets, raw)
}
