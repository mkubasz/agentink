package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/gitrepo"
	"github.com/mkubasz/agentink/internal/platform/specguard"
)

// EventCheckRecorded is one result of a gate row.
const EventCheckRecorded = "CheckRecorded"

// gitLimit bounds what git may take for one question about a checkout.
const gitLimit = 10 * time.Second

// maxChangedFiles is how many files a stale row names.
const maxChangedFiles = 20

// CheckRecordedData is the payload of CheckRecorded.
type CheckRecordedData struct {
	SpecID      string `json:"spec_id"`
	Row         string `json:"row"`
	Identity    string `json:"identity"`
	Command     string `json:"command"`
	ResultID    string `json:"result_id"`
	Basis       string `json:"basis"`
	Outcome     string `json:"outcome"`
	ExitCode    int    `json:"exit_code"`
	Folder      string `json:"folder"`
	Fingerprint string `json:"fingerprint"`
	Tail        string `json:"tail,omitempty"`
}

// checkResult is a recorded result with the hub's time of it.
type checkResult struct {
	CheckRecordedData

	at time.Time
}

// Checks is what the hub knows about gate rows, folded from the event log. A
// row's state is not kept: it is a question about the code at the moment.
type Checks struct {
	mu      sync.RWMutex
	results map[string][]checkResult // by project and spec, oldest first
}

// NewChecks is an empty projection.
func NewChecks() *Checks { return &Checks{results: map[string][]checkResult{}} }

// Apply folds one event.
func (c *Checks) Apply(e eventlog.Envelope) error {
	if e.Type != EventCheckRecorded {
		return nil
	}

	var data CheckRecordedData
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return fmt.Errorf("specflow: %s %s: %w", e.Type, e.ID, err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	key := checksKey(e.Project, data.SpecID)
	if c.hasLocked(key, data.ResultID) {
		return nil
	}

	// Only a wording's newest output is ever shown.
	for i := range c.results[key] {
		if c.results[key][i].Identity == data.Identity {
			c.results[key][i].Tail = ""
		}
	}

	c.results[key] = append(c.results[key], checkResult{data, e.At})

	return nil
}

// Has reports whether a result with this id is already recorded for the spec.
func (c *Checks) Has(project, specID, resultID string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return c.hasLocked(checksKey(project, specID), resultID)
}

func (c *Checks) hasLocked(key, resultID string) bool {
	return slices.ContainsFunc(c.results[key], func(r checkResult) bool { return r.ResultID == resultID })
}

// newest is the newest result that belongs to one of the identities, on the
// given code if there is one.
func (c *Checks) newest(project, specID string, identities []string, fingerprint string) (checkResult, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var (
		last  checkResult
		found bool
	)

	for _, r := range slices.Backward(c.results[checksKey(project, specID)]) {
		if !slices.Contains(identities, r.Identity) {
			continue
		}

		if r.Fingerprint == fingerprint {
			return r, true
		}

		if !found {
			last, found = r, true
		}
	}

	return last, found
}

func checksKey(project, specID string) string { return project + "/" + specID }

// SpecCheckout is a spec as one checkout of its project has it.
type SpecCheckout struct {
	Project string
	Spec    ParsedSpec
	Rows    []specguard.Row
	// Root is the checkout; Ignore are the paths in it that are no code.
	Root   string
	Ignore []string
	Tree   gitrepo.Tree
}

// OpenSpecCheckout reads the spec and the code in folder, a checkout of the
// project: the project's own folder when it is empty. The spec is looked for in
// the files there, so the hub need not have seen it.
func OpenSpecCheckout(ctx context.Context, proj api.Project, folder, specID string) (SpecCheckout, error) {
	ctx, cancel := context.WithTimeout(ctx, gitLimit)
	defer cancel()

	if folder == "" {
		folder = proj.Path
	}

	if !filepath.IsAbs(folder) {
		return SpecCheckout{}, fmt.Errorf("%w: %q is not an absolute path", ErrNotACheckout, folder)
	}

	at, err := gitrepo.CheckoutOf(ctx, folder, proj.Path)
	if err != nil {
		return SpecCheckout{}, fmt.Errorf("%w: %w", ErrNotACheckout, err)
	}

	c := SpecCheckout{Project: proj.Slug, Root: at.Root, Ignore: []string{at.Prefix + specsDir(proj) + "/"}}

	c.Spec, err = findSpec(proj, filepath.Join(at.Root, filepath.FromSlash(at.Prefix)), specID)
	if err != nil {
		return SpecCheckout{}, err
	}

	c.Rows = specguard.Rows(extractSectionBody(c.Spec.AgentContext.RawMarkdown, "Plan"))

	c.Tree, err = specguard.Fingerprint(ctx, c.Root, c.Ignore)
	if err != nil {
		return SpecCheckout{}, fmt.Errorf("specflow: fingerprint: %w", err)
	}

	return c, nil
}

func specsDir(proj api.Project) string {
	dir := strings.TrimSuffix(proj.SpecsDir, "/")
	if dir == "" {
		dir = "docs/specs"
	}

	return path.Clean(dir)
}

// findSpec reads the spec with this id from the specs folder below root.
func findSpec(proj api.Project, root, specID string) (ParsedSpec, error) {
	for _, dir := range []string{specsDir(proj), path.Join(specsDir(proj), "archive")} {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil {
			continue
		}

		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}

			rel := path.Join(dir, e.Name())

			abs, err := SafeFilePath(root, rel)
			if err != nil {
				continue
			}

			data, err := os.ReadFile(abs) //nolint:gosec // verified by SafeFilePath
			if err != nil {
				continue
			}

			if sp, ok := ParseSpecFile(proj.Slug, rel, data, false); ok && sp.Summary.ID == specID {
				return sp, nil
			}
		}
	}

	return ParsedSpec{}, fmt.Errorf("%w: %s in %s", ErrNotFound, specID, root)
}

// States are the spec's rows judged by the code in the checkout.
func (c *Checks) States(ctx context.Context, at SpecCheckout) []api.CheckRow {
	rows := make([]api.CheckRow, 0, len(at.Rows))
	for _, row := range at.Rows {
		rows = append(rows, c.state(ctx, at, row))
	}

	return rows
}

func (c *Checks) state(ctx context.Context, at SpecCheckout, row specguard.Row) api.CheckRow {
	out := api.CheckRow{
		ID: row.ID, Behaviour: row.Behaviour, Where: row.Where, Place: row.Place, Command: row.Command,
		Run: row.Run, Runnable: row.Runnable(), Identity: row.Identity(), State: api.CheckNotRun,
	}

	last, found := c.newest(at.Project, at.Spec.Summary.ID, sharing(at.Rows, row), at.Tree.ID)
	if !found {
		return out
	}

	out.State, out.Basis, out.ResultID, out.Folder = last.Outcome, last.Basis, last.ResultID, last.Folder
	out.At, out.ExitCode, out.Tail = &last.at, last.ExitCode, last.Tail

	if last.Fingerprint == at.Tree.ID {
		return out
	}

	out.State, out.Last = api.CheckStale, last.Outcome

	ctx, cancel := context.WithTimeout(ctx, gitLimit)
	defer cancel()

	files, known := specguard.Changed(ctx, at.Root, last.Fingerprint, at.Tree.ID)
	out.ChangedUnknown = !known

	if len(files) > maxChangedFiles {
		out.ChangedMore = len(files) - maxChangedFiles
		files = files[:maxChangedFiles]
	}

	out.ChangedFiles = files

	return out
}

// sharing are the identities whose results count for the row: its own, and
// those of the rows that run the same command at the same place.
func sharing(rows []specguard.Row, row specguard.Row) []string {
	ids := []string{row.Identity()}

	for _, other := range rows {
		if row.Run != "" && other.Run == row.Run && other.Place == row.Place {
			ids = append(ids, other.Identity())
		}
	}

	return ids
}
