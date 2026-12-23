package redact

import (
	"strings"
	"unicode/utf8"
)

// maxReasonBytes caps a reason that goes into the log and onto a card.
const maxReasonBytes = 512

// Reason makes an error's words fit for events.jsonl and SSE: the shapes of
// secrets are masked and at most 512 bytes are kept, whole characters only.
func Reason(raw string) string {
	s := strings.TrimSpace(Patterns(raw))
	if len(s) <= maxReasonBytes {
		return s
	}

	cut := maxReasonBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}

	return strings.TrimSpace(s[:cut])
}
