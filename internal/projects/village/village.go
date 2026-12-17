// Package village manages per-project village layouts stored in
// .agentink/village.json so both the browser Build Mode and orchestrators/agents
// (via ink village or direct file edits) share one source of truth.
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

	GridSize         = 8
	MaxBuildings     = 24
	MaxFileBytes     = 262144
	maxLabelLen      = 48
	maxFilterAreaLen = 64
	maxStageRoleLen  = 32
	maxBoundStages   = 12
	maxStageNameLen  = 64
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

// DefaultLayout returns the built-in 9-building, 8-road starter village.
func DefaultLayout() api.VillageLayout {
	return api.VillageLayout{
		Buildings: []api.VillageBuilding{
			{ID: "b-watchtower", Type: "watchtower", Label: "Watchtower", GX: 0, GY: 2},
			{ID: "b-oak", Type: "oak", Label: "Oak Archive", GX: 2, GY: 0},
			{ID: "b-posthouse", Type: "posthouse", Label: "Post House", GX: 0, GY: 5},
			{ID: "b-forge", Type: "forge", Label: "Blacksmith Forge", GX: 3, GY: 3},
			{ID: "b-windmill", Type: "windmill", Label: "Architect Study", GX: 5, GY: 0},
			{ID: "b-library", Type: "library", Label: "Herbarium Study", GX: 2, GY: 7},
			{ID: "b-garrison", Type: "garrison", Label: "Garrison", GX: 5, GY: 5},
			{ID: "b-guildboard", Type: "guildboard", Label: "Guild Board", GX: 7, GY: 2},
			{ID: "b-gate", Type: "gate", Label: "Stone Gate", GX: 6, GY: 7},
		},
		Roads: []string{"1,5", "2,5", "3,5", "4,5", "3,4", "4,4", "5,4", "5,6"},
	}
}

// ValidateAndNormalize validates layout strictly and returns a clean copy.
func ValidateAndNormalize(in api.VillageLayout) (api.VillageLayout, error) {
	if len(in.Buildings) > MaxBuildings {
		return api.VillageLayout{}, fmt.Errorf("%w: at most %d buildings allowed (got %d)", ErrInvalidVillage, MaxBuildings, len(in.Buildings))
	}

	seenTiles := make(map[string]struct{}, len(in.Buildings))
	seenIDs := make(map[string]struct{}, len(in.Buildings))
	buildings := make([]api.VillageBuilding, 0, len(in.Buildings))

	for i, b := range in.Buildings {
		bType := strings.TrimSpace(strings.ToLower(b.Type))
		defaultName, ok := buildingDefaultNames[bType]
		if !ok {
			return api.VillageLayout{}, fmt.Errorf("%w: building[%d] unknown type %q", ErrInvalidVillage, i, b.Type)
		}

		if b.GX < 0 || b.GX >= GridSize || b.GY < 0 || b.GY >= GridSize {
			return api.VillageLayout{}, fmt.Errorf("%w: building[%d] coordinates (%d,%d) out of 0..%d bounds", ErrInvalidVillage, i, b.GX, b.GY, GridSize-1)
		}

		tileKey := fmt.Sprintf("%d,%d", b.GX, b.GY)
		if _, dup := seenTiles[tileKey]; dup {
			return api.VillageLayout{}, fmt.Errorf("%w: duplicate building on tile %s", ErrInvalidVillage, tileKey)
		}

		seenTiles[tileKey] = struct{}{}

		id := strings.TrimSpace(b.ID)
		if id == "" {
			id = fmt.Sprintf("b-%s-%d-%d", bType, b.GX, b.GY)
		}

		if _, dup := seenIDs[id]; dup {
			id = fmt.Sprintf("%s-%d", id, i)
		}

		seenIDs[id] = struct{}{}

		label := trimRunes(strings.TrimSpace(b.Label), maxLabelLen)
		if label == "" {
			label = defaultName
		}

		var bound []string
		for _, s := range b.BoundStages {
			trimmed := trimRunes(strings.TrimSpace(s), maxStageNameLen)
			if trimmed == "" {
				continue
			}

			bound = append(bound, trimmed)
			if len(bound) >= maxBoundStages {
				break
			}
		}

		buildings = append(buildings, api.VillageBuilding{
			ID:          id,
			Type:        bType,
			Label:       label,
			GX:          b.GX,
			GY:          b.GY,
			FilterArea:  trimRunes(strings.TrimSpace(b.FilterArea), maxFilterAreaLen),
			StageRole:   trimRunes(strings.TrimSpace(b.StageRole), maxStageRoleLen),
			BoundStages: bound,
		})
	}

	roads := make([]string, 0, len(in.Roads))
	seenRoads := make(map[string]struct{}, len(in.Roads))

	for i, r := range in.Roads {
		gx, gy, err := parseCoordPair(r)
		if err != nil {
			return api.VillageLayout{}, fmt.Errorf("%w: roads[%d] %q: %w", ErrInvalidVillage, i, r, err)
		}

		key := fmt.Sprintf("%d,%d", gx, gy)
		if _, dup := seenRoads[key]; dup {
			continue
		}

		seenRoads[key] = struct{}{}
		roads = append(roads, key)
	}

	return api.VillageLayout{
		Buildings: buildings,
		Roads:     roads,
	}, nil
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

	clean, err := ValidateAndNormalize(parsed)
	if err != nil {
		return api.VillageLayout{}, true, err
	}

	return clean, true, nil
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
		if err := os.MkdirAll(dirPath, 0o755); err != nil {
			return "", fmt.Errorf("mkdir .agentink: %w", err)
		}
	}

	if st, err := os.Lstat(dirPath); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return "", errors.New(".agentink must not be a symlink")
		}

		realDir, err := filepath.EvalSymlinks(dirPath)
		if err != nil || !isWithin(realRoot, realDir) {
			return "", errors.New(".agentink escapes project root")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	filePath := filepath.Join(dirPath, "village.json")
	if st, err := os.Lstat(filePath); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("village.json must not be a symlink")
		}

		realFile, err := filepath.EvalSymlinks(filePath)
		if err != nil || !isWithin(realRoot, realFile) {
			return "", errors.New("village.json escapes project root")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	return filePath, nil
}

func isWithin(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}

	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func parseCoordPair(raw string) (int, int, error) {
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

	if gx < 0 || gx >= GridSize || gy < 0 || gy >= GridSize {
		return 0, 0, fmt.Errorf("coordinates (%d,%d) out of 0..%d bounds", gx, gy, GridSize-1)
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

	h.emitUpdated(r.Context(), proj.Slug, "default")

	httpapi.WriteJSON(w, http.StatusOK, api.ProjectVillage{
		Project: proj.Slug,
		Layout:  def,
		Source:  "default",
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

	seed := strings.TrimSpace(req.Seed)
	if seed == "" {
		seed = fmt.Sprintf("%s-%d", proj.Slug, h.now().UTC().UnixNano())
	}

	var wfPtr *api.WorkflowDefinition

	if req.SyncWorkflow && h.workflowLookup != nil {
		if wf, ok := h.workflowLookup(proj.Slug); ok {
			wfPtr = &wf
		}
	}

	generated := GenerateLayout(seed, req.Style, wfPtr)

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
			Source:  "default",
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
			Source:  "default",
		}
	}

	return api.ProjectVillage{
		Project: proj.Slug,
		Layout:  layout,
		Source:  "default",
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
