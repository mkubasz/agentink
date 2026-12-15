// Package specguard checks development plans and their local evidence.
// It is repository tooling, not a product context or an OCR component.
package specguard

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	planStart    = "<!-- spec-flow-plan:v1 -->"
	planEnd      = "<!-- /spec-flow-plan:v1 -->"
	viewStart    = "<!-- spec-flow-view:v1 -->"
	viewEnd      = "<!-- /spec-flow-view:v1 -->"
	maxPlanBytes = 256 << 10
)

// ErrInvalidPlan identifies an invalid, incomplete or unapproved plan.
var ErrInvalidPlan = errors.New("specguard: invalid plan")

// Plan is the versioned execution contract, independent of its presentation.
type Plan struct {
	Version      int           `json:"version"`
	Spec         string        `json:"spec"`
	Part         string        `json:"part"`
	Kind         string        `json:"kind"`
	Requirements []Requirement `json:"requirements"`
	Tasks        []Task        `json:"tasks"`
	Checks       []Check       `json:"checks"`
	Parallel     [][]string    `json:"parallel,omitempty"`
	Inherited    []Obligation  `json:"inherited,omitempty"`
	Approval     Approval      `json:"approval"`
	Progress     Progress      `json:"progress,omitempty"`
}

// Requirement names one agreed outcome and the checks that establish it.
type Requirement struct {
	ID      string   `json:"id"`
	Outcome string   `json:"outcome"`
	Basis   string   `json:"basis"`
	Checks  []string `json:"checks"`
	Stage   string   `json:"stage"`
}

// Task declares prerequisites and planned writes, not actual edit monitoring.
type Task struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Requirements []string `json:"requirements"`
	Decisions    []string `json:"decisions,omitempty"`
	Needs        []string `json:"needs,omitempty"`
	Writes       []string `json:"writes"`
	Proofs       []string `json:"proofs"`
}

// Check describes an explicit invocation and its acceptance predicate.
type Check struct {
	ID        string   `json:"id"`
	Argv      []string `json:"argv"`
	Cwd       string   `json:"cwd"`
	Place     string   `json:"place"`
	Starter   string   `json:"starter"`
	Timeout   int      `json:"timeout"`
	Stage     string   `json:"stage"`
	Predicate string   `json:"predicate"`
	Env       []string `json:"env,omitempty"`
}

// Obligation preserves an unfinished earlier scope when a future part starts.
type Obligation struct {
	Spec        string `json:"spec"`
	Part        string `json:"part"`
	Requirement string `json:"requirement"`
	Source      string `json:"source"`
}

// Approval transcribes the owner's decision and the exact accepted identities.
// It is provenance, not a cryptographic owner signature.
type Approval struct {
	PlanDigest  string `json:"plan_digest"`
	ScopeDigest string `json:"scope_digest"`
	Words       string `json:"words"`
	Date        string `json:"date"`
	Source      string `json:"source"`
	Choice      string `json:"choice"`
}

// Progress is mutable bookkeeping; it cannot change a command or requirement.
type Progress struct {
	Completed []string        `json:"completed,omitempty"`
	Results   []CheckProgress `json:"results,omitempty"`
}

// CheckProgress is a displayed pointer, never proof of a successful execution.
type CheckProgress struct {
	Check  string `json:"check"`
	Status string `json:"status"`
	Run    string `json:"run,omitempty"`
}

// Document contains a parsed plan and its original spec.
type Document struct {
	Plan Plan
	Raw  []byte
}

// ReadDocument reads exactly one canonical block and its checked presentation.
func ReadDocument(raw []byte) (Document, error) {
	if !utf8.Valid(raw) || bytes.ContainsRune(raw, '\r') {
		return Document{}, fmt.Errorf("%w: expected utf-8 with lf line endings", ErrInvalidPlan)
	}

	section, err := planSection(string(raw))
	if err != nil {
		return Document{}, err
	}

	payload, rest, err := marked(section, planStart, planEnd)
	if err != nil {
		return Document{}, err
	}

	payload = strings.TrimSpace(payload)
	if !strings.HasPrefix(payload, "```json\n") || !strings.HasSuffix(payload, "\n```") {
		return Document{}, fmt.Errorf("%w: missing json fence", ErrInvalidPlan)
	}

	data := []byte(strings.TrimSuffix(strings.TrimPrefix(payload, "```json\n"), "\n```"))

	p, err := decodePlan(data)
	if err != nil {
		return Document{}, err
	}

	view, prose, err := marked(rest, viewStart, viewEnd)
	if err != nil {
		return Document{}, err
	}

	if strings.TrimSpace(view) != render(p) || hasOtherView(prose) {
		return Document{}, fmt.Errorf("%w: conflicting readable plan", ErrInvalidPlan)
	}

	return Document{Plan: p, Raw: bytes.Clone(raw)}, nil
}

func planSection(raw string) (string, error) {
	lines := strings.Split(raw, "\n")

	start, end := -1, len(lines)
	for i, line := range lines {
		if line == "## Plan" {
			if start >= 0 {
				return "", fmt.Errorf("%w: duplicate plan section", ErrInvalidPlan)
			}

			start = i + 1
		} else if start >= 0 && end == len(lines) && strings.HasPrefix(line, "## ") {
			end = i
		}
	}

	if start < 0 || end < start {
		return "", fmt.Errorf("%w: missing plan section", ErrInvalidPlan)
	}

	return strings.Join(lines[start:end], "\n"), nil
}

func marked(raw, start, end string) (body, rest string, err error) {
	if strings.Count(raw, start) != 1 || strings.Count(raw, end) != 1 {
		return "", "", fmt.Errorf("%w: missing or duplicate %s", ErrInvalidPlan, start)
	}

	i := strings.Index(raw, start)

	j := strings.Index(raw, end)
	if j < i+len(start) {
		return "", "", fmt.Errorf("%w: inverted block markers", ErrInvalidPlan)
	}

	return raw[i+len(start) : j], raw[:i] + raw[j+len(end):], nil
}

func hasOtherView(prose string) bool {
	for line := range strings.SplitSeq(prose, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "- [") || strings.HasPrefix(line, "|") {
			return true
		}
	}

	return false
}

func decodePlan(data []byte) (Plan, error) {
	if len(data) > maxPlanBytes {
		return Plan{}, fmt.Errorf("%w: execution block exceeds 256 kib", ErrInvalidPlan)
	}

	if err := scanJSON(json.NewDecoder(bytes.NewReader(data)), 0); err != nil {
		return Plan{}, fmt.Errorf("%w: %w", ErrInvalidPlan, err)
	}

	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()

	var p Plan
	if err := d.Decode(&p); err != nil {
		return Plan{}, fmt.Errorf("%w: decode: %w", ErrInvalidPlan, err)
	}

	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return Plan{}, fmt.Errorf("%w: trailing json value", ErrInvalidPlan)
	}

	if p.Version != 1 {
		return Plan{}, fmt.Errorf("%w: unsupported version %d", ErrInvalidPlan, p.Version)
	}

	return p, nil
}

func scanJSON(d *json.Decoder, depth int) error {
	if depth > 32 {
		return errors.New("json nesting exceeds 32")
	}

	token, err := d.Token()
	if err != nil {
		return err
	}

	delim, compound := token.(json.Delim)
	if !compound {
		return nil
	}

	if delim != '{' && delim != '[' {
		return errors.New("unexpected json delimiter")
	}

	seen := map[string]bool{}

	for d.More() {
		if delim == '{' {
			key, keyErr := d.Token()

			name, ok := key.(string)
			if keyErr != nil || !ok || seen[name] {
				return errors.New("duplicate or invalid json key")
			}

			seen[name] = true
		}

		if err := scanJSON(d, depth+1); err != nil {
			return err
		}
	}

	_, err = d.Token()

	return err
}

// EncodePlan encodes the normative block and its deterministic readable view.
func EncodePlan(p Plan) ([]byte, error) {
	if p.Version != 1 {
		return nil, fmt.Errorf("%w: unsupported version", ErrInvalidPlan)
	}

	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%w: encode: %w", ErrInvalidPlan, err)
	}

	if len(data) > maxPlanBytes {
		return nil, fmt.Errorf("%w: execution block exceeds 256 kib", ErrInvalidPlan)
	}

	out := planStart + "\n```json\n" + string(data) + "\n```\n" + planEnd + "\n\n" + viewStart + "\n" + render(p) + "\n" + viewEnd + "\n"

	return []byte(out), nil
}

// Digest identifies the semantic execution plan, excluding approval and progress.
func (p Plan) Digest() string {
	p.Approval = Approval{}
	p.Progress = Progress{}

	data, err := json.Marshal(p)
	if err != nil {
		return ""
	}

	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// Approved verifies that the owner record binds this plan and current scope.
func (p Plan) Approved(scope string) error {
	a := p.Approval
	if len(a.Choice) != 1 || a.Choice[0] < 'A' || a.Choice[0] > 'Z' {
		return invalid("missing owner choice")
	}

	if a.PlanDigest != p.Digest() || scope == "" || a.ScopeDigest != scope {
		return fmt.Errorf("%w: approval does not bind current plan and scope", ErrInvalidPlan)
	}

	if strings.TrimSpace(a.Words) == "" || strings.TrimSpace(a.Source) == "" {
		return fmt.Errorf("%w: missing owner words or source", ErrInvalidPlan)
	}

	if _, err := time.Parse(time.DateOnly, a.Date); err != nil {
		return fmt.Errorf("%w: approval date: %w", ErrInvalidPlan, err)
	}

	return nil
}

func render(p Plan) string {
	var b strings.Builder

	completed := map[string]bool{}
	for _, id := range p.Progress.Completed {
		completed[id] = true
	}

	for _, task := range p.Tasks {
		mark := " "
		if completed[task.ID] {
			mark = "x"
		}

		fmt.Fprintf(&b, "- [%s] %s. %s · needs: %s · proves: %s\n", mark, cell(task.ID), cell(task.Title), cell(strings.Join(task.Needs, ", ")), cell(strings.Join(task.Proofs, ", ")))
	}

	b.WriteString("\n| ID | Outcome | Basis | Checks | Stage |\n|---|---|---|---|---|\n")

	for _, r := range p.Requirements {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", cell(r.ID), cell(r.Outcome), cell(r.Basis), cell(strings.Join(r.Checks, ", ")), cell(r.Stage))
	}

	b.WriteString("\n| Check | Argv | Cwd | Place / starter | Predicate |\n|---|---|---|---|---|\n")

	for _, c := range p.Checks {
		argv, err := json.Marshal(c.Argv)
		if err != nil {
			return ""
		}

		fmt.Fprintf(&b, "| %s | %s | %s | %s / %s | %s |\n", cell(c.ID), cell(string(argv)), cell(c.Cwd), cell(c.Place), cell(c.Starter), cell(c.Predicate))
	}

	return strings.TrimSpace(b.String())
}

func cell(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")

	return strings.ReplaceAll(s, "\r", " ")
}
