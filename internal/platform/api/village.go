package api

// GenerateVillageRequest is POST /v1/projects/{slug}/village/generate.
type GenerateVillageRequest struct {
	Style        string `json:"style,omitempty"`
	Theme        string `json:"theme,omitempty"`
	Seed         string `json:"seed,omitempty"`
	SyncWorkflow bool   `json:"sync_workflow,omitempty"`
	Save         *bool  `json:"save,omitempty"`
}

// VillageStyleInfo describes one built-in procedural village layout archetype.
type VillageStyleInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// VillageThemeInfo describes one built-in visual biome/era theme for villages.
type VillageThemeInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// VillageTile describes one procedurally generated or customized terrain tile.
// Only non-default tiles (water, bridge, plaza, garden, elevated terraces, or props)
// need to be serialized; omitted coordinates default to flat grass at elevation 0.
type VillageTile struct {
	GX        int    `json:"gx"`
	GY        int    `json:"gy"`
	Kind      string `json:"kind"`
	Elevation int    `json:"elevation,omitempty"`
	Prop      string `json:"prop,omitempty"`
}

// VillageBuilding is one placed building tile on a project's village grid.
type VillageBuilding struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Label       string   `json:"label"`
	GX          int      `json:"gx"`
	GY          int      `json:"gy"`
	FilterArea  string   `json:"filterArea,omitempty"`
	StageRole   string   `json:"stageRole,omitempty"`
	BoundStages []string `json:"boundStages,omitempty"`
}

// VillageLayout is a project's declarative village map (.agentink/village.json
// or the built-in procedural default layout).
type VillageLayout struct {
	GridSize  int               `json:"gridSize,omitempty"`
	Theme     string            `json:"theme,omitempty"`
	Style     string            `json:"style,omitempty"`
	Seed      string            `json:"seed,omitempty"`
	Buildings []VillageBuilding `json:"buildings"`
	Roads     []string          `json:"roads"`
	Tiles     []VillageTile     `json:"tiles,omitempty"`
}

// ProjectVillage pairs a registered project with its active village layout.
type ProjectVillage struct {
	Project string        `json:"project"`
	Layout  VillageLayout `json:"layout"`
	Source  string        `json:"source"`
	Error   string        `json:"error,omitempty"`
}

// VillagesResponse is GET /v1/villages.
type VillagesResponse struct {
	Villages []ProjectVillage `json:"villages"`
}
