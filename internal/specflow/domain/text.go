package domain

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

// SpecText is a spec's file as a checkout of the project has it.
type SpecText struct {
	Title  string
	Folder string // the checkout
	Dir    string // the project's folder in it
	File   string // in Dir
	Text   string
	// Extra is the contract or the architecture beside it, ExtraFile where that is in
	// Dir. Both are empty when there is none.
	Extra, ExtraFile string
	// Over is a spec that is closed or in the archive.
	Over bool
}

// ReadText reads the spec's file in folder, or when that is empty where the spec
// was last worked on.
func (c *Checks) ReadText(ctx context.Context, proj api.Project, folder, specID string) (SpecText, error) {
	ctx, cancel := context.WithTimeout(ctx, gitLimit)
	defer cancel()

	found, err := c.find(ctx, proj, folder, specID)
	if err != nil {
		return SpecText{}, err
	}

	at := SpecCheckout{Project: proj.Slug, Spec: found.spec}
	if err := at.readSettings(proj, found.dir); err != nil {
		return SpecText{}, err
	}

	file := found.spec.Summary.Path

	extra, extraFile, err := readExtra(found.dir, strings.TrimSuffix(file, ".md"))
	if err != nil {
		return SpecText{}, err
	}

	return SpecText{
		Title: found.spec.Summary.Title, Folder: found.where.Root, Dir: found.dir, File: file, Text: found.text,
		Extra: extra, ExtraFile: extraFile,
		Over: at.done() || at.ended() || filepath.Base(filepath.Dir(file)) == "archive",
	}, nil
}

// readExtra reads the one extra file that a spec may have, and names it when it
// says anything.
func readExtra(dir, name string) (text, file string, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", "", err
	}

	defer root.Close() //nolint:errcheck // only read from

	for _, kind := range []string{".contract.md", ".architecture.md"} {
		data, err := root.ReadFile(name + kind)
		if os.IsNotExist(err) {
			continue
		}

		if err != nil || len(data) == 0 {
			return "", "", err
		}

		return string(data), name + kind, nil
	}

	return "", "", nil
}
