package specguard

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Why a change cannot be made to a text.
var (
	ErrNotOnce   = errors.New("the text it replaces is not there exactly once")
	ErrNoChange  = errors.New("it changes nothing")
	ErrProtected = errors.New("it touches a protected part of the spec")
)

const logSection = "Log"

// protected are the parts of a spec that are the record, or the owner's words.
var protected = []string{logSection, "Decisions", "Clarify"}

// Replace puts now in the place of was, which has to be in the text exactly once.
func Replace(text, was, now string) (string, error) {
	switch {
	case was == "" || strings.Count(text, was) != 1:
		return "", ErrNotOnce
	case was == now:
		return "", ErrNoChange
	default:
		return strings.Replace(text, was, now, 1), nil
	}
}

// EditSpec is Replace for a spec. Its frontmatter, log, decisions and answers have
// to be the same after it, so a change that hides them in a code block or adds a
// second section by that name is refused too.
func EditSpec(text, was, now string) (string, error) {
	out, err := Replace(text, was, now)
	if err != nil {
		return "", err
	}

	if !slices.Equal(protectedParts(text), protectedParts(out)) {
		return "", fmt.Errorf("%w (the frontmatter, ## %s)", ErrProtected, strings.Join(protected, ", ## "))
	}

	return out, nil
}

// TextHash is the hash of a spec without its frontmatter and its log, which every
// move changes.
func TextHash(text string) string {
	_, body := splitFrontmatter(text)
	h := sha256.New()

	for _, p := range parts(body) {
		if p.name != logSection {
			_, _ = h.Write([]byte(strings.TrimRight(p.text, "\n") + "\n"))
		}
	}

	return hex.EncodeToString(h.Sum(nil))
}

func protectedParts(text string) []string {
	head, body := splitFrontmatter(text)
	out := []string{head}

	for _, p := range parts(body) {
		if slices.Contains(protected, p.name) {
			out = append(out, strings.TrimRight(p.text, "\n"))
		}
	}

	return out
}

func splitFrontmatter(text string) (head, body string) {
	_, body = Frontmatter(text)

	return strings.TrimSuffix(text, body), body
}

// part is a heading of the second level with the lines under it. What stands
// before the first one has no name.
type part struct{ name, text string }

func parts(body string) []part {
	var (
		out     []part
		now     part
		b       strings.Builder
		inFence bool
	)

	for line := range strings.Lines(body) {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
		}

		if name, ok := strings.CutPrefix(line, "## "); ok && !inFence {
			now.text = b.String()
			out = append(out, now)
			now = part{name: strings.TrimSpace(name)}

			b.Reset()
		}

		b.WriteString(line)
	}

	now.text = b.String()

	return append(out, now)
}
