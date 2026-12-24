package specguard

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// PlaceLocal is the one place whose commands an agent runs.
const PlaceLocal = "local"

// Row is one line of a plan's gate table.
type Row struct {
	ID        string
	Behaviour string
	Where     string
	// Place is where the row is checked: Where before its first comma.
	Place string
	// Command is the cell as written; Run is the command in it, empty for a row by hand.
	Command string
	Run     string
}

// Runnable reports whether an agent runs the row's command here.
func (r Row) Runnable() bool {
	return r.Place == PlaceLocal && r.Run != "" && idPattern.MatchString(r.ID)
}

// Identity names what the row promises: a result belongs to it, so an edited row has none.
func (r Row) Identity() string {
	h := sha256.New()

	for _, cell := range []string{r.ID, r.Behaviour, r.Where, r.Command} {
		h.Write([]byte(strings.Join(strings.Fields(cell), " ") + "\x00"))
	}

	return hex.EncodeToString(h.Sum(nil))
}

var gateHeader = []string{"#", "behaviour", "where", "command", "result"}

// Rows reads the gate table of a plan's text.
func Rows(plan string) []Row {
	var rows []Row

	inFence, inTable := false, false

	for line := range strings.SplitSeq(plan, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			inFence = !inFence
		}

		if inFence || !strings.HasPrefix(line, "|") {
			inTable = false

			continue
		}

		cells := splitCells(line)

		switch {
		case isGateHeader(cells):
			inTable = true
		case inTable && len(cells) >= len(gateHeader)-1 && !isRule(cells):
			rows = append(rows, newRow(cells))
		}
	}

	return rows
}

func newRow(cells []string) Row {
	r := Row{ID: cells[0], Behaviour: cells[1], Where: cells[2], Command: cells[3], Run: inBackticks(cells[3])}
	place, _, _ := strings.Cut(r.Where, ",")
	r.Place = strings.TrimSpace(place)

	return r
}

func isGateHeader(cells []string) bool {
	if len(cells) != len(gateHeader) {
		return false
	}

	for i, want := range gateHeader {
		if !strings.EqualFold(cells[i], want) {
			return false
		}
	}

	return true
}

// isRule is the line under a table's header.
func isRule(cells []string) bool {
	return strings.Trim(strings.Join(cells, ""), "-: ") == ""
}

// splitCells splits a table line at its bars; a bar written \| belongs to its cell.
func splitCells(line string) []string {
	line = strings.TrimPrefix(line, "|")

	var (
		cells []string
		cell  strings.Builder
	)

	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && line[i+1] == '|':
			cell.WriteByte('|')

			i++
		case line[i] == '|':
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(line[i])
		}
	}

	if rest := strings.TrimSpace(cell.String()); rest != "" {
		cells = append(cells, rest)
	}

	return cells
}

// inBackticks is the text of a cell that is one code span and nothing else.
func inBackticks(cell string) string {
	inner := strings.TrimLeft(cell, "`")

	fence := cell[:len(cell)-len(inner)]
	if fence == "" {
		return ""
	}

	inner, ok := strings.CutSuffix(inner, fence)
	if !ok || strings.HasSuffix(inner, "`") || strings.Contains(inner, fence) {
		return ""
	}

	return strings.TrimSpace(inner)
}
