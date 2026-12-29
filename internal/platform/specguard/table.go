package specguard

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

// PlaceLocal is the one place whose commands an agent runs.
const PlaceLocal = "local"

// Row is one line of a plan's gate table.
type Row struct {
	Line      int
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

// newRow reads the cells of a row; a row that is too short lacks the last ones.
func newRow(cells []string) Row {
	for len(cells) < len(gateHeader) {
		cells = append(cells, "")
	}

	return NewRow(cells[0], cells[1], cells[2], cells[3])
}

// NewRow is the row with these cells.
func NewRow(id, behaviour, where, command string) Row {
	place, _, _ := strings.Cut(where, ",")

	return Row{
		ID: id, Behaviour: behaviour, Where: where, Place: strings.TrimSpace(place),
		Command: command, Run: inBackticks(command),
	}
}

// GateRow is the row that every spec has: the project's own verification.
func GateRow(command string) Row {
	r := NewRow(RowGate, "The project's own verification passes", PlaceLocal, command)
	r.Run = command

	return r
}

func isHeader(cells, header []string) bool {
	return slices.EqualFunc(cells, header, strings.EqualFold)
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
