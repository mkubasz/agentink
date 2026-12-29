package domain

import (
	"fmt"
	"strconv"
	"time"
)

// Class is a kind of environment (catalog/v1/class). Loading files is INK-50
// phase 5; the planner works on these values.
type Class struct {
	ID               string
	Revision         int
	AllowedEngines   []string
	RequiredFeatures []Capability
	AllowedActions   []Action
	MaxTTL           time.Duration
}

// Ref is "id@revision".
func (c Class) Ref() string { return c.ID + "@" + strconv.Itoa(c.Revision) }

// Template is a versioned recipe (catalog/v1/template).
type Template struct {
	ID             string
	Group          string // agents, training, analytics
	Revision       int
	Aliases        []string
	ClassRef       string
	Parameters     []ParameterSpec
	Variants       []Variant
	NetworkIntents []string
	Credentials    []string // names only
}

// Ref is "group/id@revision" (or "id@revision" without a group).
func (t Template) Ref() string {
	ref := t.ID + "@" + strconv.Itoa(t.Revision)
	if t.Group != "" {
		ref = t.Group + "/" + ref
	}

	return ref
}

// ParameterSpec is one parameter the template author exposed.
type ParameterSpec struct {
	Name    string
	Default string
	Allowed []string
}

// Variant is one way to run the template on one engine.
type Variant struct {
	ID             string
	Engine         string
	Mode           WorkloadMode
	Image          string
	NativeTemplate string
	Resources      Resources
}

// Resources are CPU in millicores, memory and disk in bytes. Zero means "not
// specified" here; the wire omits it.
type Resources struct {
	CPUMillicores int64 `json:"cpuMillicores,omitempty"`
	MemoryBytes   int64 `json:"memoryBytes,omitempty"`
	DiskBytes     int64 `json:"diskBytes,omitempty"`
	GPUCount      int64 `json:"gpuCount,omitempty"`
}

// Validate rejects negative resource values.
func (r Resources) Validate() error {
	if r.hasNegative() {
		return fmt.Errorf("%w: resource values must not be negative", ErrInvalid)
	}

	return nil
}

func (r Resources) hasNegative() bool {
	return r.CPUMillicores < 0 || r.MemoryBytes < 0 || r.DiskBytes < 0 || r.GPUCount < 0
}

// overlay returns r with every positive field o specifies.
func (r Resources) overlay(o Resources) Resources {
	if o.CPUMillicores > 0 {
		r.CPUMillicores = o.CPUMillicores
	}

	if o.MemoryBytes > 0 {
		r.MemoryBytes = o.MemoryBytes
	}

	if o.DiskBytes > 0 {
		r.DiskBytes = o.DiskBytes
	}

	if o.GPUCount > 0 {
		r.GPUCount = o.GPUCount
	}

	return r
}

// narrow tightens r using o as an upper bound: a capability report may only lower
// an operator's configured maximum (or set a limit where none existed), never widen it.
func (r Resources) narrow(o Resources) Resources {
	tighter := func(cur, bound int64) int64 {
		if bound <= 0 {
			return cur
		}

		if cur <= 0 || bound < cur {
			return bound
		}

		return cur
	}

	return Resources{
		CPUMillicores: tighter(r.CPUMillicores, o.CPUMillicores),
		MemoryBytes:   tighter(r.MemoryBytes, o.MemoryBytes),
		DiskBytes:     tighter(r.DiskBytes, o.DiskBytes),
		GPUCount:      tighter(r.GPUCount, o.GPUCount),
	}
}

// within is true when r has no negative values and every limit set in maximum covers r.
func (r Resources) within(maximum Resources) bool {
	if r.hasNegative() {
		return false
	}

	over := func(v, limit int64) bool { return limit > 0 && v > limit }

	return !over(r.CPUMillicores, maximum.CPUMillicores) && !over(r.MemoryBytes, maximum.MemoryBytes) &&
		!over(r.DiskBytes, maximum.DiskBytes) && !over(r.GPUCount, maximum.GPUCount)
}

// Policy is an engine-neutral profile (catalog/v1/policy).
type Policy struct {
	ID                    string
	Revision              int
	AllowedCapabilities   []Capability
	AllowedNetworkIntents []string
	MaxTTL                time.Duration
}

// Target is a registered instance of an engine (catalog/v1/target). It holds
// references, never secret values.
type Target struct {
	ID            string
	Engine        string
	Enabled       bool
	EndpointRef   string
	CredentialRef string
	Limits        TargetLimits
}

// TargetLimits bound what a target accepts.
type TargetLimits struct {
	MaxActive    int
	MaxResources Resources
}

// CapabilityReport is the answer of Describe (driver/v1/capability-report).
type CapabilityReport struct {
	TargetID        string            `json:"targetId"`
	Engine          string            `json:"engine"`
	DriverVersion   string            `json:"driverVersion"`
	ContractVersion string            `json:"contractVersion"`
	ObservedAt      time.Time         `json:"observedAt"`
	ValidUntil      time.Time         `json:"validUntil"`
	Features        []Capability      `json:"features"`
	Constraints     ReportConstraints `json:"constraints"`
	Capacity        *ReportCapacity   `json:"capacity,omitempty"`
}

// ReportConstraints are the limits the target confirmed.
type ReportConstraints struct {
	MaxResources  *Resources     `json:"maxResources,omitempty"`
	WorkloadModes []WorkloadMode `json:"workloadModes,omitempty"`
}

// ReportCapacity is the target's own count of active allocations.
type ReportCapacity struct {
	Active int `json:"active"`
	Max    int `json:"max"`
}

// ContractVersion is the driver contract this code speaks.
const ContractVersion = "v1"
