package specguard

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// Validate checks the plan and its references to the surrounding spec record.
func (d Document) Validate(root string) error {
	if err := d.Plan.Validate(root); err != nil {
		return err
	}

	if !strings.HasPrefix(string(d.Raw), "---\n") {
		return invalid("missing spec frontmatter")
	}

	_, metadata, ok := strings.Cut(string(d.Raw), "---\n")

	metadata, _, closed := strings.Cut(metadata, "\n---\n")
	if !ok || !closed || !strings.Contains("\n"+metadata+"\n", "\nid: "+d.Plan.Spec+"\n") {
		return invalid("plan spec id differs from the record")
	}

	decisions, err := sectionText(string(d.Raw), "Decisions")
	if err != nil {
		return err
	}

	for _, task := range d.Plan.Tasks {
		for _, id := range task.Decisions {
			if !strings.HasPrefix(id, "D") || !strings.Contains("\n"+decisions, "\n- "+id+" — ") {
				return invalid("unknown decision reference: " + id)
			}
		}
	}

	return nil
}

// ScopeDigest binds the agreed summary, clarification and decision record.
// Execution fields have their separate Plan.Digest; Log and progress are not scope.
func (d Document) ScopeDigest() (string, error) {
	var b strings.Builder
	b.WriteString("spec-flow-scope:v1\n")

	for _, name := range []string{"Summary", "Clarify", "Decisions"} {
		body, err := sectionText(string(d.Raw), name)
		if err != nil {
			return "", err
		}

		fmt.Fprintf(&b, "## %s\n%s\n", name, strings.TrimSpace(body))
	}

	sum := sha256.Sum256([]byte(b.String()))

	return hex.EncodeToString(sum[:]), nil
}

// Approved checks an explicit owner-acceptance source, not an arbitrary A answer.
// The plan digest is displayed beside the selected acceptance question.
func (d Document) Approved() error {
	scope, err := d.ScopeDigest()
	if err != nil {
		return err
	}

	if err := d.Plan.Approved(scope); err != nil {
		return err
	}

	source, err := approvalSource(string(d.Raw), d.Plan.Approval.Source)
	if err != nil {
		return err
	}

	a := d.Plan.Approval

	answer := "**Answer:** " + a.Choice + " — owner, " + a.Date + ": \"" + a.Words + "\"."
	if !strings.Contains(source, "**Approves plan:** "+d.Plan.Digest()) ||
		!strings.Contains(source, answer) {
		return invalid("owner source does not explicitly accept this plan")
	}

	return nil
}

func approvalSource(raw, id string) (string, error) {
	if !idPattern.MatchString(id) || !strings.HasPrefix(id, "Q") {
		return "", invalid("approval source must name a clarification question")
	}

	body, err := sectionText(raw, "Clarify")
	if err != nil {
		return "", err
	}

	prefix := "### " + id + "."

	var selected []string

	found, active := false, false

	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, prefix) {
			if found {
				return "", invalid("duplicate owner acceptance question")
			}

			found, active = true, true
		} else if strings.HasPrefix(line, "### ") {
			active = false
		}

		if active {
			selected = append(selected, line)
		}
	}

	if !found {
		return "", invalid("owner acceptance question not found")
	}

	return strings.Join(selected, "\n"), nil
}

func sectionText(raw, name string) (string, error) {
	marker := "## " + name

	var lines []string

	found, active := false, false

	for line := range strings.SplitSeq(raw, "\n") {
		switch {
		case line == marker:
			if found {
				return "", invalid("duplicate section: " + name)
			}

			found, active = true, true
		case strings.HasPrefix(line, "## "):
			active = false
		case active:
			lines = append(lines, line)
		}
	}

	if !found {
		return "", invalid("missing section: " + name)
	}

	return strings.TrimSpace(strings.Join(lines, "\n")), nil
}
