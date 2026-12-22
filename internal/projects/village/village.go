// Package village manages per-project village layouts stored in
// .agentink/village.json so both the browser Build Mode and orchestrators/agents
// (via agentink-cli village or direct file edits) share one source of truth.
package village

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const (
	// ConfigRelPath is the repo-relative path for a project's village layout.
	ConfigRelPath = ".agentink/village.json"
	// EventVillageLayoutUpdated is emitted when a project's village layout changes via API.
	EventVillageLayoutUpdated = "VillageLayoutUpdated"

	// GridSize is the legacy/minimum island dimension (8x8); dynamic maps scale up to MaxGridSize (14x14).
	GridSize = MinGridSize
	// MaxBuildings is the upper limit of buildings allowed in a single project village.
	MaxBuildings = 24
	// MaxFileBytes bounds the size of .agentink/village.json read from disk.
	MaxFileBytes     = 262144
	maxLabelLen      = 48
	maxFilterAreaLen = 64
	maxStageRoleLen  = 32
	maxBoundStages   = 12
	maxStageNameLen  = 64
	maxSeedLen       = 96
	maxStyleLen      = 32
)

var (
	// ErrInvalidVillage indicates a malformed or out-of-bounds village layout.
	ErrInvalidVillage = errors.New("village: invalid layout")
	// ErrProjectNotFound indicates the requested project slug is not registered.
	ErrProjectNotFound = errors.New("village: project not found")
	// ErrNoProjectPath indicates the project has no local repository path.
	ErrNoProjectPath = errors.New("village: project has no repository path")
)

var buildingDefaultNames = map[string]string{
	"posthouse":  "Post House",
	"guildboard": "Guild Board",
	"watchtower": "Watchtower",
	"windmill":   "Architect Study",
	"forge":      "Blacksmith Forge",
	"gate":       "Stone Gate",
	"oak":        "Oak Archive",
	"garrison":   "Garrison",
	"library":    "Herbarium Study",
}

// BuildingTypes returns the supported building blueprint type identifiers.
func BuildingTypes() []string {
	return []string{"posthouse", "guildboard", "watchtower", "windmill", "forge", "gate", "oak", "garrison", "library"}
}

// DefaultLayout returns the built-in 9-building procedural starter village
// on a spacious 10x10 forest island obeying all spacing and terrain rules.
func DefaultLayout() api.VillageLayout {
	return GenerateLayoutWithTheme("default-herbarium", StyleCrossroads, ThemeForest, nil)
}

// ValidateAndNormalize validates layout strictly (including spacing and terrain rules)
// and returns a clean normalized copy.
func ValidateAndNormalize(in api.VillageLayout) (api.VillageLayout, error) {
	return validateAndNormalize(in, true)
}

func validateAndNormalize(in api.VillageLayout, strictRules bool) (api.VillageLayout, error) {
	if len(in.Buildings) > MaxBuildings {
		return api.VillageLayout{}, fmt.Errorf("%w: at most %d buildings allowed (got %d)", ErrInvalidVillage, MaxBuildings, len(in.Buildings))
	}

	gridSize, err := ResolveGridSize(in)
	if err != nil {
		return api.VillageLayout{}, err
	}

	theme := NormalizeTheme(in.Theme)
	if theme == "" {
		return api.VillageLayout{}, fmt.Errorf("%w: unknown theme %q", ErrInvalidVillage, in.Theme)
	}

	tileMap, err := normalizeTiles(in.Tiles, gridSize)
	if err != nil {
		return api.VillageLayout{}, err
	}

	buildings, seenTiles, err := normalizeBuildings(in.Buildings, gridSize, tileMap, strictRules)
	if err != nil {
		return api.VillageLayout{}, err
	}

	roads, err := normalizeRoads(in.Roads, gridSize, seenTiles, tileMap)
	if err != nil {
		return api.VillageLayout{}, err
	}

	tiles := compactTileMap(tileMap)

	return api.VillageLayout{
		GridSize:  gridSize,
		Theme:     theme,
		Style:     trimRunes(strings.ToLower(strings.TrimSpace(in.Style)), maxStyleLen),
		Seed:      trimRunes(strings.TrimSpace(in.Seed), maxSeedLen),
		Buildings: buildings,
		Roads:     roads,
		Tiles:     tiles,
	}, nil
}

func normalizeTiles(in []api.VillageTile, gridSize int) (map[gridCoord]api.VillageTile, error) {
	tileMap := make(map[gridCoord]api.VillageTile, len(in))

	for i, t := range in {
		if t.GX < 0 || t.GX >= gridSize || t.GY < 0 || t.GY >= gridSize {
			return nil, fmt.Errorf("%w: tiles[%d] coordinates (%d,%d) out of 0..%d bounds", ErrInvalidVillage, i, t.GX, t.GY, gridSize-1)
		}

		kind := strings.ToLower(strings.TrimSpace(t.Kind))
		if kind == "" {
			kind = TileGrass
		}

		if !validTileKinds[kind] {
			return nil, fmt.Errorf("%w: tiles[%d] unknown kind %q", ErrInvalidVillage, i, t.Kind)
		}

		elev := clampElevation(t.Elevation, kind)

		prop := strings.ToLower(strings.TrimSpace(t.Prop))
		if !validProps[prop] {
			return nil, fmt.Errorf("%w: tiles[%d] unknown prop %q", ErrInvalidVillage, i, t.Prop)
		}

		if kind == TileWater || kind == TileBridge {
			prop = ""
		}

		tileMap[gridCoord{t.GX, t.GY}] = api.VillageTile{
			GX:        t.GX,
			GY:        t.GY,
			Kind:      kind,
			Elevation: elev,
			Prop:      prop,
		}
	}

	return tileMap, nil
}

func clampElevation(elev int, kind string) int {
	if kind == TileWater || kind == TileBridge || elev < 0 {
		return 0
	}

	if elev > 1 {
		return 1
	}

	return elev
}

func normalizeBuildings(
	in []api.VillageBuilding,
	gridSize int,
	tileMap map[gridCoord]api.VillageTile,
	strictRules bool,
) ([]api.VillageBuilding, map[string]struct{}, error) {
	seenTiles := make(map[string]struct{}, len(in))
	seenIDs := make(map[string]struct{}, len(in))
	buildings := make([]api.VillageBuilding, 0, len(in))

	for i, b := range in {
		clean, tileKey, err := normalizeOneBuilding(i, b, gridSize, tileMap, seenTiles, seenIDs, buildings, strictRules)
		if err != nil {
			return nil, nil, err
		}

		seenTiles[tileKey] = struct{}{}
		seenIDs[clean.ID] = struct{}{}
		buildings = append(buildings, clean)
	}

	return buildings, seenTiles, nil
}

func normalizeOneBuilding(
	idx int,
	b api.VillageBuilding,
	gridSize int,
	tileMap map[gridCoord]api.VillageTile,
	seenTiles, seenIDs map[string]struct{},
	prevBuildings []api.VillageBuilding,
	strictRules bool,
) (api.VillageBuilding, string, error) {
	bType := strings.TrimSpace(strings.ToLower(b.Type))

	defaultName, ok := buildingDefaultNames[bType]
	if !ok {
		return api.VillageBuilding{}, "", fmt.Errorf("%w: building[%d] unknown type %q", ErrInvalidVillage, idx, b.Type)
	}

	if b.GX < 0 || b.GX >= gridSize || b.GY < 0 || b.GY >= gridSize {
		return api.VillageBuilding{}, "", fmt.Errorf("%w: building[%d] coordinates (%d,%d) out of 0..%d bounds", ErrInvalidVillage, idx, b.GX, b.GY, gridSize-1)
	}

	tileKey := fmt.Sprintf("%d,%d", b.GX, b.GY)
	if _, dup := seenTiles[tileKey]; dup {
		return api.VillageBuilding{}, "", fmt.Errorf("%w: duplicate building on tile %s", ErrInvalidVillage, tileKey)
	}

	if err := checkBuildingTerrainAndClearProp(idx, b.GX, b.GY, tileMap); err != nil {
		return api.VillageBuilding{}, "", err
	}

	if strictRules {
		if err := checkStrictSpacing(idx, b.GX, b.GY, prevBuildings); err != nil {
			return api.VillageBuilding{}, "", err
		}
	}

	id := uniqueBuildingID(b.ID, bType, b.GX, b.GY, idx, seenIDs)

	label := trimRunes(strings.TrimSpace(b.Label), maxLabelLen)
	if label == "" {
		label = defaultName
	}

	return api.VillageBuilding{
		ID:          id,
		Type:        bType,
		Label:       label,
		GX:          b.GX,
		GY:          b.GY,
		FilterArea:  trimRunes(strings.TrimSpace(b.FilterArea), maxFilterAreaLen),
		StageRole:   trimRunes(strings.TrimSpace(b.StageRole), maxStageRoleLen),
		BoundStages: cleanBoundStages(b.BoundStages),
	}, tileKey, nil
}

func checkBuildingTerrainAndClearProp(idx, gx, gy int, tileMap map[gridCoord]api.VillageTile) error {
	coord := gridCoord{gx, gy}

	t, hasTile := tileMap[coord]
	if !hasTile {
		return nil
	}

	if isUnbuildableTerrain(t.Kind) {
		return fmt.Errorf("%w: building[%d] at (%d,%d) cannot sit on %s", ErrInvalidVillage, idx, gx, gy, t.Kind)
	}

	if t.Prop != "" {
		t.Prop = ""
		tileMap[coord] = t
	}

	return nil
}

func checkStrictSpacing(idx, gx, gy int, prevBuildings []api.VillageBuilding) error {
	for _, prev := range prevBuildings {
		if chebyshevDist(gx, gy, prev.GX, prev.GY) < MinBuildingSpacing {
			return fmt.Errorf("%w: building[%d] (%d,%d) too close to %q (%d,%d); keep at least 1 empty tile between buildings", ErrInvalidVillage, idx, gx, gy, prev.Label, prev.GX, prev.GY)
		}
	}

	return nil
}

func uniqueBuildingID(rawID, bType string, gx, gy, idx int, seenIDs map[string]struct{}) string {
	id := strings.TrimSpace(rawID)
	if id == "" {
		id = fmt.Sprintf("b-%s-%d-%d", bType, gx, gy)
	}

	if _, dup := seenIDs[id]; dup {
		id = fmt.Sprintf("%s-%d", id, idx)
	}

	return id
}

func cleanBoundStages(stages []string) []string {
	var bound []string

	for _, s := range stages {
		trimmed := trimRunes(strings.TrimSpace(s), maxStageNameLen)
		if trimmed == "" {
			continue
		}

		bound = append(bound, trimmed)
		if len(bound) >= maxBoundStages {
			break
		}
	}

	return bound
}

func normalizeRoads(
	in []string,
	gridSize int,
	seenTiles map[string]struct{},
	tileMap map[gridCoord]api.VillageTile,
) ([]string, error) {
	roads := make([]string, 0, len(in))
	seenRoads := make(map[string]struct{}, len(in))

	for i, r := range in {
		gx, gy, err := parseCoordPairBounds(r, gridSize)
		if err != nil {
			return nil, fmt.Errorf("%w: roads[%d] %q: %w", ErrInvalidVillage, i, r, err)
		}

		key := fmt.Sprintf("%d,%d", gx, gy)
		if _, dup := seenRoads[key]; dup {
			continue
		}

		if _, onBuilding := seenTiles[key]; onBuilding {
			continue
		}

		seenRoads[key] = struct{}{}
		roads = append(roads, key)

		promoteRoadTile(gridCoord{gx, gy}, tileMap)
	}

	return roads, nil
}

func promoteRoadTile(coord gridCoord, tileMap map[gridCoord]api.VillageTile) {
	t, hasTile := tileMap[coord]
	if !hasTile {
		return
	}

	if t.Kind == TileWater {
		t.Kind = TileBridge
		t.Prop = ""
		tileMap[coord] = t

		return
	}

	if t.Prop != "" {
		t.Prop = ""
		tileMap[coord] = t
	}
}

func compactTileMap(tileMap map[gridCoord]api.VillageTile) []api.VillageTile {
	tiles := make([]api.VillageTile, 0, len(tileMap))
	for _, t := range tileMap {
		if t.Kind == TileGrass && t.Elevation == 0 && t.Prop == "" {
			continue
		}

		tiles = append(tiles, t)
	}

	sortTilesCanonical(tiles)

	return tiles
}

// Load reads .agentink/village.json inside projectRoot when present.
// When absent, it returns DefaultLayout(), false, nil.
func Load(projectRoot string) (api.VillageLayout, bool, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return DefaultLayout(), false, nil
	}

	filePath, err := safeVillagePath(projectRoot, false)
	if err != nil {
		return api.VillageLayout{}, true, fmt.Errorf("%w: %w", ErrInvalidVillage, err)
	}

	info, err := os.Stat(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultLayout(), false, nil
	}

	if err != nil {
		return api.VillageLayout{}, true, fmt.Errorf("%w: stat: %w", ErrInvalidVillage, err)
	}

	if info.IsDir() {
		return api.VillageLayout{}, true, fmt.Errorf("%w: %s is a directory", ErrInvalidVillage, ConfigRelPath)
	}

	if info.Size() > MaxFileBytes {
		return api.VillageLayout{}, true, fmt.Errorf("%w: file exceeds %d bytes", ErrInvalidVillage, MaxFileBytes)
	}

	raw, err := os.ReadFile(filePath) //nolint:gosec // verified inside projectRoot by safeVillagePath
	if err != nil {
		return api.VillageLayout{}, true, fmt.Errorf("%w: read: %w", ErrInvalidVillage, err)
	}

	var parsed api.VillageLayout
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return api.VillageLayout{}, true, fmt.Errorf("%w: %w", ErrInvalidVillage, err)
	}

	isLegacy := parsed.GridSize == 0 && len(parsed.Tiles) == 0
	if isLegacy {
		parsed.GridSize = inferLegacyGridSize(parsed.Buildings)
	}

	clean, err := validateAndNormalize(parsed, !isLegacy)
	if err != nil {
		return api.VillageLayout{}, true, err
	}

	if len(clean.Tiles) == 0 {
		clean = DecorateLegacyTerrain(clean, filepath.Base(projectRoot))
	}

	return clean, true, nil
}

func inferLegacyGridSize(buildings []api.VillageBuilding) int {
	maxCoord := 0
	for _, b := range buildings {
		if b.GX > maxCoord {
			maxCoord = b.GX
		}

		if b.GY > maxCoord {
			maxCoord = b.GY
		}
	}

	if maxCoord < MinGridSize {
		return MinGridSize
	}

	return 0
}

// Save validates layout and writes it atomically to .agentink/village.json inside projectRoot.
func Save(projectRoot string, layout api.VillageLayout) (api.VillageLayout, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return api.VillageLayout{}, ErrNoProjectPath
	}

	clean, err := ValidateAndNormalize(layout)
	if err != nil {
		return api.VillageLayout{}, err
	}

	filePath, err := safeVillagePath(projectRoot, true)
	if err != nil {
		return api.VillageLayout{}, fmt.Errorf("%w: %w", ErrInvalidVillage, err)
	}

	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return api.VillageLayout{}, fmt.Errorf("village: marshal: %w", err)
	}

	data = append(data, '\n')

	dir := filepath.Dir(filePath)

	tmp, err := os.CreateTemp(dir, ".village-*.json.tmp")
	if err != nil {
		return api.VillageLayout{}, fmt.Errorf("village: create temp: %w", err)
	}

	tmpPath := tmp.Name()
	cleanup := true

	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()

		return api.VillageLayout{}, fmt.Errorf("village: write temp: %w", err)
	}

	if err := tmp.Close(); err != nil {
		return api.VillageLayout{}, fmt.Errorf("village: close temp: %w", err)
	}

	if err := os.Rename(tmpPath, filePath); err != nil {
		return api.VillageLayout{}, fmt.Errorf("village: rename: %w", err)
	}

	cleanup = false

	return clean, nil
}

// Reset removes .agentink/village.json if present and returns DefaultLayout().
func Reset(projectRoot string) (api.VillageLayout, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return DefaultLayout(), ErrNoProjectPath
	}

	filePath, err := safeVillagePath(projectRoot, false)
	if err != nil {
		return api.VillageLayout{}, fmt.Errorf("%w: %w", ErrInvalidVillage, err)
	}

	if err := os.Remove(filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return api.VillageLayout{}, fmt.Errorf("village: remove: %w", err)
	}

	return DefaultLayout(), nil
}

func safeVillagePath(projectRoot string, createDir bool) (string, error) {
	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", fmt.Errorf("resolve project root: %w", err)
	}

	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("eval project root: %w", err)
	}

	dirPath := filepath.Join(realRoot, ".agentink")
	if createDir {
		//nolint:gosec // G301: .agentink lives inside the user's own project repository, where tooling and collaborators must be able to traverse it.
		if err := os.MkdirAll(dirPath, 0o755); err != nil {
			return "", fmt.Errorf("mkdir .agentink: %w", err)
		}
	}

	if err := checkInsideRoot(realRoot, dirPath, ".agentink"); err != nil {
		return "", err
	}

	filePath := filepath.Join(dirPath, "village.json")
	if err := checkInsideRoot(realRoot, filePath, "village.json"); err != nil {
		return "", err
	}

	return filePath, nil
}

// checkInsideRoot rejects path when it is a symlink or resolves outside
// realRoot; a path that does not exist yet is accepted.
func checkInsideRoot(realRoot, path, name string) error {
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		return err
	}

	if st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s must not be a symlink", name)
	}

	realPath, err := filepath.EvalSymlinks(path)
	if err != nil || !isWithin(realRoot, realPath) {
		return fmt.Errorf("%s escapes project root", name)
	}

	return nil
}

func isWithin(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}

	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func parseCoordPairBounds(raw string, gridSize int) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(raw), ",")
	if len(parts) != 2 {
		return 0, 0, errors.New("expected \"gx,gy\"")
	}

	gx, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, 0, errors.New("invalid gx")
	}

	gy, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil {
		return 0, 0, errors.New("invalid gy")
	}

	if gx < 0 || gx >= gridSize || gy < 0 || gy >= gridSize {
		return 0, 0, fmt.Errorf("coordinates (%d,%d) out of 0..%d bounds", gx, gy, gridSize-1)
	}

	return gx, gy, nil
}

func trimRunes(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}

	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}

	return string(runes[:maxLen])
}

// Projects resolves registered projects.
type Projects interface {
	Get(slug string) (api.Project, error)
	List() []api.Project
}

// Publisher emits village layout change events on the hub bus.
type Publisher interface {
	Publish(context.Context, eventlog.Envelope) error
}

// Handler serves GET /v1/villages, GET /v1/village-styles, and
// GET/PUT/DELETE/POST generate /v1/projects/{slug}/village.
type Handler struct {
	projects       Projects
	bus            Publisher
	now            func() time.Time
	workflowLookup func(slug string) (api.WorkflowDefinition, bool)
}

// NewHandler constructs a village HTTP handler.
func NewHandler(projects Projects, bus Publisher, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}

	return &Handler{projects: projects, bus: bus, now: now}
}

// WithWorkflowLookup attaches an optional project workflow lookup so generated
// villages adapt their buildings to each project's custom workflow stages.
func (h *Handler) WithWorkflowLookup(fn func(slug string) (api.WorkflowDefinition, bool)) *Handler {
	h.workflowLookup = fn

	return h
}

// HandleStyles serves GET /v1/village-styles.
func (h *Handler) HandleStyles(w http.ResponseWriter, _ *http.Request) {
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"styles": LayoutStyles(),
		"themes": Themes(),
	})
}

// HandleList serves GET /v1/villages (optional ?project=<slug>).
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	filter := strings.TrimSpace(r.URL.Query().Get("project"))
	projects := h.projects.List()
	out := make([]api.ProjectVillage, 0, len(projects))

	for _, proj := range projects {
		if filter != "" && proj.Slug != filter {
			continue
		}

		out = append(out, h.projectVillageView(proj))
	}

	httpapi.WriteJSON(w, http.StatusOK, api.VillagesResponse{Villages: out})
}

// HandleGet serves GET /v1/projects/{slug}/village.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	proj, err := h.projects.Get(r.PathValue("slug"))
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("%w: %s", ErrProjectNotFound, r.PathValue("slug")))

		return
	}

	httpapi.WriteJSON(w, http.StatusOK, h.projectVillageView(proj))
}

// HandlePut serves PUT /v1/projects/{slug}/village.
func (h *Handler) HandlePut(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")

	proj, err := h.projects.Get(slug)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("%w: %s", ErrProjectNotFound, slug))

		return
	}

	var req api.VillageLayout
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	clean, err := Save(proj.Path, req)
	if err != nil {
		writeVillageError(w, err)

		return
	}

	h.emitUpdated(r.Context(), proj.Slug, "file")

	httpapi.WriteJSON(w, http.StatusOK, api.ProjectVillage{
		Project: proj.Slug,
		Layout:  clean,
		Source:  "file",
	})
}

// HandleDelete serves DELETE /v1/projects/{slug}/village (resets to default).
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")

	proj, err := h.projects.Get(slug)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("%w: %s", ErrProjectNotFound, slug))

		return
	}

	def, err := Reset(proj.Path)
	if err != nil {
		writeVillageError(w, err)

		return
	}

	h.emitUpdated(r.Context(), proj.Slug, sourceDefault)

	httpapi.WriteJSON(w, http.StatusOK, api.ProjectVillage{
		Project: proj.Slug,
		Layout:  def,
		Source:  sourceDefault,
	})
}

// HandleGenerate serves POST /v1/projects/{slug}/village/generate, creating a
// procedural layout (optionally adapted to the project's workflow stages) and
// saving it to .agentink/village.json unless save=false.
func (h *Handler) HandleGenerate(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")

	proj, err := h.projects.Get(slug)
	if err != nil {
		httpapi.WriteError(w, http.StatusNotFound, fmt.Errorf("%w: %s", ErrProjectNotFound, slug))

		return
	}

	var req api.GenerateVillageRequest
	if r.Body != nil && r.ContentLength != 0 {
		if decErr := httpapi.Decode(r, &req); decErr != nil {
			httpapi.WriteError(w, http.StatusBadRequest, decErr)

			return
		}
	}

	seed := h.generationSeed(proj.Slug, req)
	wfPtr := h.syncedWorkflow(proj.Slug, req)

	theme := NormalizeTheme(req.Theme)
	if theme == "" {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("%w: unknown theme %q", ErrInvalidVillage, req.Theme))

		return
	}

	generated := GenerateLayoutWithTheme(seed, req.Style, theme, wfPtr)

	shouldSave := true
	if req.Save != nil {
		shouldSave = *req.Save
	}

	source := "generated"

	if shouldSave && strings.TrimSpace(proj.Path) != "" {
		saved, saveErr := Save(proj.Path, generated)
		if saveErr != nil {
			writeVillageError(w, saveErr)

			return
		}

		generated = saved
		source = "file"
		h.emitUpdated(r.Context(), proj.Slug, source)
	}

	httpapi.WriteJSON(w, http.StatusOK, api.ProjectVillage{
		Project: proj.Slug,
		Layout:  generated,
		Source:  source,
	})
}

// generationSeed is the requested seed, or a time-based one when none was given.
func (h *Handler) generationSeed(slug string, req api.GenerateVillageRequest) string {
	seed := strings.TrimSpace(req.Seed)
	if seed == "" {
		seed = fmt.Sprintf("%s-%d", slug, h.now().UTC().UnixNano())
	}

	return seed
}

// syncedWorkflow returns the project's workflow when the request asks to adapt
// the village to it and a lookup is wired, otherwise nil.
func (h *Handler) syncedWorkflow(slug string, req api.GenerateVillageRequest) *api.WorkflowDefinition {
	if !req.SyncWorkflow || h.workflowLookup == nil {
		return nil
	}

	wf, ok := h.workflowLookup(slug)
	if !ok {
		return nil
	}

	return &wf
}

func (h *Handler) emitUpdated(ctx context.Context, slug, source string) {
	if h.bus == nil {
		return
	}

	raw, err := json.Marshal(map[string]string{
		"project": slug,
		"source":  source,
	})
	if err != nil {
		return
	}

	now := h.now().UTC()
	_ = h.bus.Publish(ctx, eventlog.Envelope{
		ID:      eventlog.NewID(now),
		Type:    EventVillageLayoutUpdated,
		At:      now,
		Project: slug,
		Subject: "village/" + slug,
		Rev:     1,
		Data:    raw,
	})
}

func (h *Handler) projectVillageView(proj api.Project) api.ProjectVillage {
	layout, present, err := Load(proj.Path)
	if err != nil {
		return api.ProjectVillage{
			Project: proj.Slug,
			Layout:  DefaultLayout(),
			Source:  sourceDefault,
			Error:   err.Error(),
		}
	}

	if present {
		return api.ProjectVillage{
			Project: proj.Slug,
			Layout:  layout,
			Source:  "file",
		}
	}

	var wfPtr *api.WorkflowDefinition

	if h.workflowLookup != nil {
		if wf, ok := h.workflowLookup(proj.Slug); ok {
			wfPtr = &wf
		}
	}

	// Projects without an explicit .agentink/village.json receive a deterministic,
	// slug-seeded layout adapted to their workflow so every village feels distinct.
	if strings.TrimSpace(proj.Slug) != "" {
		return api.ProjectVillage{
			Project: proj.Slug,
			Layout:  GenerateLayout(proj.Slug, "", wfPtr),
			Source:  sourceDefault,
		}
	}

	return api.ProjectVillage{
		Project: proj.Slug,
		Layout:  layout,
		Source:  sourceDefault,
	}
}

func writeVillageError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrProjectNotFound):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, ErrInvalidVillage), errors.Is(err, ErrNoProjectPath):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}
