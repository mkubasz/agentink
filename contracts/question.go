package contracts

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
)

// ErrSpecPath is returned when a question names a spec file the answer writer
// must never touch: outside the project, or not a plain relative path.
var ErrSpecPath = errors.New("spec.path must be a relative path inside the project")

// CheckQuestion is the whole check of a question, wherever it is asked: on the
// hub's socket, on a registered machine's, and when the machine's item reaches
// the hub (ADR 0022). It is the schema, and a spec path that stays inside the
// project (threat model §3).
func CheckQuestion(question []byte) error {
	if err := Validate(Question, question); err != nil {
		return err
	}

	return checkSpecPath(question)
}

func checkSpecPath(question []byte) error {
	var q struct {
		Spec *struct {
			Path string `json:"path"`
		} `json:"spec"`
	}

	if err := json.Unmarshal(question, &q); err != nil || q.Spec == nil {
		return nil //nolint:nilerr // the schema was checked already; a question without a spec is fine
	}

	p := q.Spec.Path
	if strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.Contains(p, ":") {
		return fmt.Errorf("contracts: %w", ErrSpecPath)
	}

	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("contracts: %w", ErrSpecPath)
	}

	return nil
}
