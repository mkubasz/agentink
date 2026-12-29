package domain

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// DefaultTTL is the lifetime of a sandbox whose request names none.
const DefaultTTL = time.Hour

// PlanRequest is what an owner asks for. It names credentials, never values.
type PlanRequest struct {
	TemplateRef          string
	Owner                string
	Parameters           map[string]string
	TargetID             string
	TTL                  time.Duration
	RequiredCapabilities []Capability
	Resources            *Resources
	CredentialNames      []string
	Labels               map[string]string
}

// TargetView is one target as the planner sees it: the registration, what
// its driver declares, what the target confirmed, and how full it is.
type TargetView struct {
	Target   Target
	Declared []Capability
	Report   CapabilityReport
	Active   int
}

// PlanInput is everything DecidePlan needs; the catalog has already resolved
// the template reference (aliases are resolved at planning, ADR 0036).
type PlanInput struct {
	Request  PlanRequest
	Class    Class
	Template Template
	Policy   Policy
	Targets  []TargetView
	Now      time.Time
}

// RejectCode says why a variant on a target was not chosen.
type RejectCode string

// Reasons a variant is rejected.
const (
	RejectEngineNotAllowed       RejectCode = "EngineNotAllowed"
	RejectTargetDisabled         RejectCode = "TargetDisabled"
	RejectTargetMismatch         RejectCode = "TargetMismatch"
	RejectCapabilityNotDeclared  RejectCode = "CapabilityNotDeclared"
	RejectCapabilityNotConfirmed RejectCode = "CapabilityNotConfirmed"
	RejectCapabilityNotAllowed   RejectCode = "CapabilityNotAllowed"
	RejectReportStale            RejectCode = "ReportStale"
	RejectNativeTemplateOverride RejectCode = "NativeTemplateOverride"
	RejectCapacityExhausted      RejectCode = "CapacityExhausted"
	RejectResourcesAboveLimit    RejectCode = "ResourcesAboveLimit"
)

// RejectedVariant is one variant and target that did not fit, with the reason.
type RejectedVariant struct {
	VariantID  string     `json:"variantId"`
	TargetID   string     `json:"targetId,omitempty"`
	Code       RejectCode `json:"code"`
	Capability Capability `json:"capability,omitempty"`
	Detail     string     `json:"detail,omitempty"`
}

// ResolvedPlan is the result of planning, pinned on the sandbox at create
// (http/v1/resolved-plan). It holds no secret.
type ResolvedPlan struct {
	ClassRef        string
	TemplateRef     string
	TargetID        string
	Engine          string
	VariantID       string
	Mode            WorkloadMode
	Resources       Resources
	Capabilities    []Capability
	NetworkIntents  []string
	CredentialNames []string
	Parameters      map[string]string
	PolicyDigest    string
	TTL             time.Duration
	MaxTTL          time.Duration
	Fingerprint     string
	Rejected        []RejectedVariant
}

// HasCapability reports whether the plan's target offers c.
func (p ResolvedPlan) HasCapability(c Capability) bool { return slices.Contains(p.Capabilities, c) }

// IsZero is true for a plan nobody resolved.
func (p ResolvedPlan) IsZero() bool { return p.TargetID == "" || p.Engine == "" }

type planWire struct {
	ClassRef        string            `json:"classRef"`
	TemplateRef     string            `json:"templateRef"`
	TargetID        string            `json:"targetId"`
	Engine          string            `json:"engine"`
	VariantID       string            `json:"variantId"`
	Mode            WorkloadMode      `json:"mode"`
	Resources       Resources         `json:"resources"`
	Capabilities    []Capability      `json:"capabilities"`
	NetworkIntents  []string          `json:"networkIntents,omitempty"`
	CredentialNames []string          `json:"credentialNames,omitempty"`
	Parameters      map[string]string `json:"parameters,omitempty"`
	PolicyDigest    string            `json:"policyDigest"`
	MaxTTLSeconds   int64             `json:"maxTtlSeconds,omitempty"`
	TTLSeconds      int64             `json:"ttlSeconds"`
	Fingerprint     string            `json:"fingerprint"`
	Rejected        []RejectedVariant `json:"rejected,omitempty"`
}

// MarshalJSON writes the http/v1/resolved-plan shape.
func (p ResolvedPlan) MarshalJSON() ([]byte, error) {
	caps := p.Capabilities
	if caps == nil {
		caps = []Capability{}
	}

	return json.Marshal(planWire{
		ClassRef: p.ClassRef, TemplateRef: p.TemplateRef, TargetID: p.TargetID, Engine: p.Engine,
		VariantID: p.VariantID, Mode: p.Mode, Resources: p.Resources, Capabilities: caps,
		NetworkIntents: p.NetworkIntents, CredentialNames: p.CredentialNames, Parameters: p.Parameters,
		PolicyDigest: p.PolicyDigest, MaxTTLSeconds: int64(p.MaxTTL / time.Second),
		TTLSeconds: int64(p.TTL / time.Second), Fingerprint: p.Fingerprint, Rejected: p.Rejected,
	})
}

// UnmarshalJSON reads the http/v1/resolved-plan shape.
func (p *ResolvedPlan) UnmarshalJSON(raw []byte) error {
	var w planWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return fmt.Errorf("resolved plan: %w", err)
	}

	*p = ResolvedPlan{
		ClassRef: w.ClassRef, TemplateRef: w.TemplateRef, TargetID: w.TargetID, Engine: w.Engine,
		VariantID: w.VariantID, Mode: w.Mode, Resources: w.Resources, Capabilities: w.Capabilities,
		NetworkIntents: w.NetworkIntents, CredentialNames: w.CredentialNames, Parameters: w.Parameters,
		PolicyDigest: w.PolicyDigest, MaxTTL: time.Duration(w.MaxTTLSeconds) * time.Second,
		TTL: time.Duration(w.TTLSeconds) * time.Second, Fingerprint: w.Fingerprint, Rejected: w.Rejected,
	}

	return nil
}

// ComputeFingerprint is the digest of everything the plan pins, without the
// fingerprint itself and without the rejected list.
func (p ResolvedPlan) ComputeFingerprint() string {
	p.Fingerprint, p.Rejected = "", nil

	return FingerprintOf(p)
}

// DecidePlan resolves a request into a plan without allocating anything.
// Order: the request's own limits (parameters, lifetime, credentials,
// network), then every variant against every target (lowest target id
// first); a capability counts only when the driver declares it, the target
// confirmed it in a fresh report and the policy allows it (ADR 0035).
func DecidePlan(in PlanInput) (ResolvedPlan, error) {
	if in.Template.ID == "" || in.Class.ID == "" {
		return ResolvedPlan{}, fmt.Errorf("%w: template or class not resolved", ErrInvalid)
	}

	base, err := resolveRequest(in)
	if err != nil {
		return ResolvedPlan{}, err
	}

	need := requiredCapabilities(in, base.CredentialNames)

	targets := slices.Clone(in.Targets)
	slices.SortFunc(targets, func(a, b TargetView) int { return strings.Compare(a.Target.ID, b.Target.ID) })

	var (
		rejected []RejectedVariant
		chosen   *ResolvedPlan
	)

	for _, v := range in.Template.Variants {
		for _, tv := range targets {
			if in.Request.TargetID != "" && tv.Target.ID != in.Request.TargetID {
				continue
			}

			res, rej := fit(in, v, tv, need)
			if rej != nil {
				rejected = append(rejected, *rej)

				continue
			}

			if chosen == nil {
				p := base
				p.TargetID, p.Engine, p.VariantID, p.Mode = tv.Target.ID, v.Engine, v.ID, v.Mode
				p.Resources, p.Capabilities = res, effective(tv, in.Policy)
				chosen = &p
			}
		}
	}

	if chosen == nil {
		return ResolvedPlan{Rejected: rejected}, fmt.Errorf("%w: %d variant(s) rejected", ErrNoMatchingVariant, len(rejected))
	}

	chosen.Fingerprint = chosen.ComputeFingerprint()
	chosen.Rejected = rejected

	return *chosen, nil
}

// resolveRequest checks the request's own limits and returns the plan's
// target-independent part.
func resolveRequest(in PlanInput) (ResolvedPlan, error) {
	if in.Request.Resources != nil {
		if err := in.Request.Resources.Validate(); err != nil {
			return ResolvedPlan{}, err
		}
	}

	params, err := resolveParameters(in.Template, in.Request.Parameters)
	if err != nil {
		return ResolvedPlan{}, err
	}

	ttl, maxTTL, err := resolveTTL(in)
	if err != nil {
		return ResolvedPlan{}, err
	}

	creds, err := resolveCredentials(in.Template, in.Request.CredentialNames)
	if err != nil {
		return ResolvedPlan{}, err
	}

	if err := checkIntents(in.Template.NetworkIntents, in.Policy); err != nil {
		return ResolvedPlan{}, err
	}

	return ResolvedPlan{
		ClassRef: in.Class.Ref(), TemplateRef: in.Template.Ref(), NetworkIntents: in.Template.NetworkIntents,
		CredentialNames: creds, Parameters: params, PolicyDigest: policyDigest(in.Policy), TTL: ttl, MaxTTL: maxTTL,
	}, nil
}

func resolveParameters(t Template, req map[string]string) (map[string]string, error) {
	out := map[string]string{}

	for _, spec := range t.Parameters {
		if spec.Default != "" {
			out[spec.Name] = spec.Default
		}
	}

	for name, value := range req {
		i := slices.IndexFunc(t.Parameters, func(p ParameterSpec) bool { return p.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("%w: %q", ErrParameterNotExposed, name)
		}

		if allowed := t.Parameters[i].Allowed; len(allowed) > 0 && !slices.Contains(allowed, value) {
			return nil, fmt.Errorf("%w: %q does not allow that value", ErrParameterNotExposed, name)
		}

		out[name] = value
	}

	if len(out) == 0 {
		return nil, nil
	}

	return out, nil
}

func resolveTTL(in PlanInput) (ttl, maxTTL time.Duration, err error) {
	maxTTL = in.Class.MaxTTL
	if in.Policy.MaxTTL > 0 && (maxTTL == 0 || in.Policy.MaxTTL < maxTTL) {
		maxTTL = in.Policy.MaxTTL
	}

	ttl = in.Request.TTL
	if ttl <= 0 {
		ttl = DefaultTTL
		if maxTTL > 0 && ttl > maxTTL {
			ttl = maxTTL
		}
	}

	if maxTTL > 0 && ttl > maxTTL {
		return 0, 0, fmt.Errorf("%w: lifetime %s above the limit %s", ErrPolicyDenied, ttl, maxTTL)
	}

	return ttl, maxTTL, nil
}

func resolveCredentials(t Template, req []string) ([]string, error) {
	if len(req) == 0 {
		return slices.Clone(t.Credentials), nil
	}

	for _, name := range req {
		if !slices.Contains(t.Credentials, name) {
			return nil, fmt.Errorf("%w: credential %q is not declared by the template", ErrPolicyDenied, name)
		}
	}

	return slices.Clone(req), nil
}

func checkIntents(intents []string, p Policy) error {
	for _, intent := range intents {
		if intent != IntentNone && !slices.Contains(p.AllowedNetworkIntents, intent) {
			return fmt.Errorf("%w: network intent %q", ErrPolicyDenied, intent)
		}
	}

	return nil
}

func requiredCapabilities(in PlanInput, creds []string) []Capability {
	need := slices.Clone(in.Class.RequiredFeatures)
	need = append(need, in.Request.RequiredCapabilities...)

	if slices.ContainsFunc(in.Template.NetworkIntents, func(i string) bool { return i != IntentNone }) {
		need = append(need, CapNetworkEgressAllowlist)
	}

	if len(creds) > 0 {
		need = append(need, CapCredentialsBind)
	}

	slices.Sort(need)

	return slices.Compact(need)
}

// fit checks one variant on one target and returns its resources or why not.
func fit(in PlanInput, v Variant, tv TargetView, need []Capability) (Resources, *RejectedVariant) {
	reject := func(code RejectCode, c Capability, detail string) *RejectedVariant {
		return &RejectedVariant{VariantID: v.ID, TargetID: tv.Target.ID, Code: code, Capability: c, Detail: detail}
	}

	if code, detail := targetFits(in, v, tv); code != "" {
		return Resources{}, reject(code, "", detail)
	}

	if code, c := capabilitiesFit(in.Policy, tv, need); code != "" {
		return Resources{}, reject(code, c, "")
	}

	if in.Request.Resources != nil && v.Mode == ModeNativeTemplate {
		return Resources{}, reject(RejectNativeTemplateOverride, "", "a native template cannot take a resource override")
	}

	if hasNegativeResources(v, tv) {
		return Resources{}, reject(RejectResourcesAboveLimit, "", "resource values must not be negative")
	}

	res := v.Resources
	if in.Request.Resources != nil {
		res = res.overlay(*in.Request.Resources)
	}

	limit := tv.Target.Limits.MaxResources
	if m := tv.Report.Constraints.MaxResources; m != nil {
		limit = limit.narrow(*m)
	}

	if !res.within(limit) {
		return Resources{}, reject(RejectResourcesAboveLimit, "", "")
	}

	if tv.Target.Limits.MaxActive > 0 && tv.Active >= tv.Target.Limits.MaxActive {
		return Resources{}, reject(RejectCapacityExhausted, "", "")
	}

	return res, nil
}

func hasNegativeResources(v Variant, tv TargetView) bool {
	return v.Resources.hasNegative() ||
		tv.Target.Limits.MaxResources.hasNegative() ||
		(tv.Report.Constraints.MaxResources != nil && tv.Report.Constraints.MaxResources.hasNegative())
}

func targetFits(in PlanInput, v Variant, tv TargetView) (RejectCode, string) {
	switch {
	case !slices.Contains(in.Class.AllowedEngines, v.Engine):
		return RejectEngineNotAllowed, "the class does not allow engine " + v.Engine
	case tv.Target.Engine != v.Engine:
		return RejectTargetMismatch, "the target runs engine " + tv.Target.Engine
	case !tv.Target.Enabled:
		return RejectTargetDisabled, ""
	case !in.Now.Before(tv.Report.ValidUntil):
		return RejectReportStale, "the capability report expired"
	}

	return "", ""
}

// capabilitiesFit: declared by the driver, confirmed on the target, allowed by the policy.
func capabilitiesFit(p Policy, tv TargetView, need []Capability) (RejectCode, Capability) {
	for _, c := range need {
		switch {
		case !slices.Contains(tv.Declared, c):
			return RejectCapabilityNotDeclared, c
		case !slices.Contains(tv.Report.Features, c):
			return RejectCapabilityNotConfirmed, c
		case !slices.Contains(p.AllowedCapabilities, c):
			return RejectCapabilityNotAllowed, c
		}
	}

	return "", ""
}

// effective is what the plan may use on this target: declared, confirmed and allowed.
func effective(tv TargetView, p Policy) []Capability {
	out := []Capability{}

	for _, c := range tv.Declared {
		if slices.Contains(tv.Report.Features, c) && slices.Contains(p.AllowedCapabilities, c) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}

	slices.Sort(out)

	return out
}

func policyDigest(p Policy) string {
	caps := slices.Clone(p.AllowedCapabilities)
	slices.Sort(caps)

	return FingerprintOf(struct {
		ID       string
		Revision int
		Caps     []Capability
		Intents  []string
		MaxTTL   time.Duration
	}{p.ID, p.Revision, caps, p.AllowedNetworkIntents, p.MaxTTL})
}
