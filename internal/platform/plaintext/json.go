package plaintext

import (
	"bytes"
	"encoding/json"
)

// JSON is Clean over the values of an encoded document. The names of its members,
// its numbers and its order stay as they are.
func JSON(doc []byte) []byte {
	var (
		out  []byte
		kept int // doc up to here is in out
	)

	for at := 0; at < len(doc); {
		if doc[at] != '"' {
			at++

			continue
		}

		end := literalEnd(doc, at)
		if value, changed := cleanLiteral(doc[at:end]); changed && !isName(doc[end:]) {
			out = append(append(out, doc[kept:at]...), value...)
			kept = end
		}

		at = end
	}

	if kept == 0 {
		return doc
	}

	return append(out, doc[kept:]...)
}

// literalEnd is where the string that begins at start ends, its quote included.
func literalEnd(doc []byte, start int) int {
	for i := start + 1; i < len(doc); i++ {
		switch doc[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}

	return len(doc)
}

func isName(rest []byte) bool {
	return bytes.HasPrefix(bytes.TrimLeft(rest, " \t\r\n"), []byte(":"))
}

func cleanLiteral(literal []byte) ([]byte, bool) {
	if !bytes.ContainsFunc(literal, func(r rune) bool { return r == '\\' || special(r) }) {
		return nil, false
	}

	var s string
	if json.Unmarshal(literal, &s) != nil {
		return nil, false
	}

	cleaned := Clean(s)
	if cleaned == s {
		return nil, false
	}

	value, err := json.Marshal(cleaned)

	return value, err == nil
}
