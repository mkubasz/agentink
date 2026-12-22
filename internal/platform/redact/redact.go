// Package redact masks secrets in text an agent's activity carries (ADR 0016):
// the exact values the hub handed the agent, and the shapes of common
// credentials. The `agentink-cli hook` adapter masks both before a record leaves the
// agent; agentink-service repeats the same rules (Patterns: the shapes and the named
// values, without the exact values it no longer knows) before it writes the
// record.
package redact

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Mask replaces a secret.
const Mask = "[redacted]"

// minValue is the shortest exact value worth masking: a shorter one would
// mask ordinary words and flags.
const minValue = 8

// A tool's output reaches here as JSON, and a file's JSON inside it is
// escaped once more (DQ2 A): a JSON text is decoded and each of its strings
// masked as plain text, down to maxDepth documents, so the meaning of a
// backslash or a quote is never guessed. A value whose name says it is
// secret is masked whole. Text that is not JSON (a raw output, a cut piece)
// gets the plain-text rules below: a quoted value to its closing quote at
// the same depth of escaping, an unquoted one to whitespace, a separator or
// an unescaped quote. On escaped text they fail closed: a backslash and
// what it escapes stay inside a value.

// maxDepth is how many JSON documents inside one another are decoded.
const maxDepth = 3

// nameEnd closes a secret name, shared so the rules never differ: a
// quote of either kind at any depth of escaping, then = or :.
const nameEnd = `(?:\\*["'])?[ \t]*[:=][ \t]*`

// authName and secretName end where a value begins: NAME=, NAME:,
// "name": at any depth of escaping.
var (
	authName   = regexp.MustCompile(`(?i)authorization` + nameEnd)
	secretName = regexp.MustCompile(`(?i)[a-z0-9_.-]*(?:key|token|secret|password|passwd|pwd|credentials?)` + nameEnd)
	// secretKey is a JSON key whose value is masked whole: any key that ends
	// in a secret word ("API Key", "aws:secretAccessKey").
	secretKey = regexp.MustCompile(`(?i)(?:key|token|secret|password|passwd|pwd|credentials?|authorization)$`)
	authKey   = regexp.MustCompile(`(?i)authorization$`)
	// opener is a value's opening quote at any depth of escaping, after an
	// optional string prefix (Python b'', r'', f'', u'', rb'').
	opener = regexp.MustCompile(`^(?:[bBfFrRuU]{1,2})?(\\*["'])`)
	scheme = regexp.MustCompile(`(?i)^(?:bearer|basic|token)[ \t]+`)
)

// edge is a word boundary in plain text or in JSON-escaped text, where a
// shape may follow an escaped line break or tab (a cut piece). It is kept.
const edge = `(^|[^A-Za-z0-9_]|\\[nrt])`

// The shapes of credentials recognisable by themselves; a shape that starts at
// a word boundary keeps that boundary (group 1).
var (
	privateKey   = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`)
	apiKey       = regexp.MustCompile(edge + `sk-(?:ant-)?[A-Za-z0-9_-]{16,}`)
	githubToken  = regexp.MustCompile(`(?:ghp|gho|ghs|ghu|ghr)_[A-Za-z0-9]{20,}`)
	githubPAT    = regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`)
	gitlabToken  = regexp.MustCompile(`glpat-[A-Za-z0-9_-]{16,}`)
	slackToken   = regexp.MustCompile(`xox[abprs]-[A-Za-z0-9-]{10,}`)
	awsKey       = regexp.MustCompile(edge + `(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	googleKey    = regexp.MustCompile(`AIza[0-9A-Za-z_-]{30,}`)
	tavilyKey    = regexp.MustCompile(`tvly-[A-Za-z0-9_-]{12,}`)
	jsonWebToken = regexp.MustCompile(edge + `eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)
)

// shapes are what masking replaces.
var shapes = []*regexp.Regexp{
	privateKey, apiKey, githubToken, githubPAT, gitlabToken, slackToken, awsKey, googleKey, tavilyKey, jsonWebToken,
}

// KeyShape is a shape of a key that holds a push (INK-19, D17 A): the shapes
// masking knows, and the header of a private key alone, since its end may be in
// a later commit. A shape says which rule it is, never the value it found.
type KeyShape struct {
	Rule string
	re   *regexp.Regexp
}

var keyShapes = []KeyShape{
	{Rule: "private-key", re: regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----(?:[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----)?`)},
	{Rule: "api-key", re: apiKey},
	{Rule: "github-token", re: githubToken},
	{Rule: "github-pat", re: githubPAT},
	{Rule: "gitlab-token", re: gitlabToken},
	{Rule: "slack-token", re: slackToken},
	{Rule: "aws-access-key", re: awsKey},
	{Rule: "google-api-key", re: googleKey},
	{Rule: "tavily-key", re: tavilyKey},
	{Rule: "json-web-token", re: jsonWebToken},
}

// KeyShapes returns the shapes a push is held on.
func KeyShapes() []KeyShape { return slices.Clone(keyShapes) }

// KeyMatch is one key found in a text: where it starts and its text, which
// only ever goes into a hash.
type KeyMatch struct {
	At   int
	Text string
}

// Find returns every key of this shape in s, without the boundary before it.
func (k KeyShape) Find(s string) []KeyMatch {
	var out []KeyMatch

	for _, loc := range k.re.FindAllStringSubmatchIndex(s, -1) {
		start := loc[0]
		if len(loc) > 2 && loc[3] >= 0 {
			start = loc[3]
		}

		out = append(out, KeyMatch{At: start, Text: s[start:loc[1]]})
	}

	return out
}

// Redactor masks known values and the shapes of common secrets.
type Redactor struct {
	values []string
}

// New returns a Redactor that also masks each exact value (and its JSON
// string form) of at least eight bytes.
func New(values ...string) *Redactor {
	r := &Redactor{}

	for _, v := range values {
		if len(v) < minValue {
			continue
		}

		r.values = append(r.values, v)

		if b, err := json.Marshal(v); err == nil {
			if esc := string(b[1 : len(b)-1]); esc != v {
				r.values = append(r.values, esc)
			}
		}
	}

	// Longest first, so a value that contains another is masked whole.
	slices.SortFunc(r.values, func(a, b string) int { return len(b) - len(a) })

	return r
}

// String returns s with every secret masked.
func (r *Redactor) String(s string) string {
	return r.text(s, 0)
}

// text masks one text: the exact values and the shapes, then a JSON
// document by its fields or plain text by its names.
func (r *Redactor) text(s string, depth int) string {
	for _, v := range r.values {
		s = strings.ReplaceAll(s, v, Mask)
	}

	for _, re := range shapes {
		if re.NumSubexp() > 0 {
			s = re.ReplaceAllString(s, "${1}"+Mask)

			continue
		}

		s = re.ReplaceAllString(s, Mask)
	}

	if depth < maxDepth && isJSON(s) {
		return r.document(s, depth)
	}

	return named(s)
}

func isJSON(s string) bool {
	t := strings.TrimSpace(s)

	return t != "" && (t[0] == '{' || t[0] == '[') && json.Valid([]byte(t))
}

// document masks a valid JSON text field by field and keeps every byte it
// does not change: a key stays, a string is masked as text, and the value
// of a secret key is masked whole.
func (r *Redactor) document(s string, depth int) string {
	var b strings.Builder

	w := &walk{r: r, depth: depth}

	for i := 0; i < len(s); {
		var out string

		out, i = w.step(s, i)
		b.WriteString(out)
	}

	return b.String()
}

// walk is document's state: the last key, and whether the next value
// belongs to it.
type walk struct {
	r     *Redactor
	depth int
	key   string
	after bool
}

// step masks what starts at i and says where the next step starts.
func (w *walk) step(s string, i int) (string, int) {
	c := s[i]

	switch {
	case c == '"':
		return w.literal(s, i)
	case c == ':':
		w.after = true

		return ":", i + 1
	case w.after && secretKey.MatchString(w.key) && (c == '{' || c == '[' || c == '-' || (c >= '0' && c <= '9')):
		w.after = false

		return quote(Mask), valueEnd(s, i)
	}

	if !isSpace(c) {
		w.after = false // a container, a comma or a scalar ends the wait
	}

	return s[i : i+1], i + 1
}

// literal keeps a key and masks a string value.
func (w *walk) literal(s string, i int) (string, int) {
	end := stringEnd(s, i)
	lit := s[i:end]

	if j := skipSpace(s, end); !w.after && j < len(s) && s[j] == ':' {
		w.key = unquote(lit)

		return lit, end
	}

	key := ""
	if w.after {
		key = w.key
	}

	w.after = false

	return w.r.field(lit, key, w.depth), end
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

// field masks one JSON string literal: whole under a secret key (an
// authorization keeps its scheme), else its text.
func (r *Redactor) field(lit, key string, depth int) string {
	text := unquote(lit)

	var masked string

	switch {
	case secretKey.MatchString(key):
		masked = scheme.FindString(text) + Mask
		if !authKey.MatchString(key) {
			masked = Mask
		}
	default:
		masked = r.text(text, depth+1)
	}

	if masked == text {
		return lit
	}

	return quote(masked)
}

// named masks the value after each secret name in plain text.
func named(s string) string {
	s = after(s, authName, ",;}", true)

	return after(s, secretName, ",;&}", false)
}

// after masks the value that follows each match of name: a quoted value to
// its closing quote at the same depth of escaping (or the line's end), an
// unquoted one to whitespace, a quote or one of stop.
func after(s string, name *regexp.Regexp, stop string, withScheme bool) string {
	var (
		b    strings.Builder
		last int
	)

	for _, loc := range name.FindAllStringIndex(s, -1) {
		if loc[0] < last {
			continue
		}

		start := loc[1]

		var q string

		vs := start
		if m := opener.FindStringSubmatch(s[start:]); m != nil {
			q, vs = m[1], start+len(m[0])
		}

		if withScheme {
			vs += len(scheme.FindString(s[vs:]))
		}

		ve := unquotedEnd(s, vs, stop)
		if q != "" {
			ve = closingQuote(s, vs, q)
		}

		if ve <= vs || s[vs:ve] == Mask {
			continue
		}

		b.WriteString(s[last:vs])
		b.WriteString(Mask)

		last = ve
	}

	if last == 0 {
		return s
	}

	b.WriteString(s[last:])

	return b.String()
}

// closingQuote is where a value opened by q ends: the same quote behind the
// same number of backslashes, else the line's end.
func closingQuote(s string, from int, q string) int {
	want, mark := len(q)-1, q[len(q)-1]
	run := 0

	for i := from; i < len(s); i++ {
		switch s[i] {
		case '\\':
			run++

			continue
		case '\n':
			return i
		case mark:
			if run == want {
				return i - run
			}
		}

		run = 0
	}

	return len(s)
}

// unquotedEnd is where an unquoted value ends: at whitespace, one of stop,
// or a quote no backslash escapes. A backslash and what it escapes stay
// inside, so escaped text over-masks rather than leaks.
func unquotedEnd(s string, from int, stop string) int {
	for i := from; i < len(s); i++ {
		c := s[i]
		if c == '\\' {
			i++

			continue
		}

		if isSpace(c) || c == '"' || c == '\'' || strings.IndexByte(stop, c) >= 0 {
			return i
		}
	}

	return len(s)
}

// stringEnd is the index after the JSON string literal that starts at i.
func stringEnd(s string, i int) int {
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case '"':
			return j + 1
		}
	}

	return len(s)
}

// valueEnd is the index after the JSON number, object or array at i.
func valueEnd(s string, i int) int {
	if s[i] != '{' && s[i] != '[' {
		j := i
		for j < len(s) && !strings.ContainsRune(",}] \t\r\n", rune(s[j])) {
			j++
		}

		return j
	}

	depth := 0

	for j := i; j < len(s); j++ {
		switch s[j] {
		case '"':
			j = stringEnd(s, j) - 1
		case '{', '[':
			depth++
		case '}', ']':
			if depth--; depth == 0 {
				return j + 1
			}
		}
	}

	return len(s)
}

func skipSpace(s string, i int) int {
	for i < len(s) && isSpace(s[i]) {
		i++
	}

	return i
}

func unquote(lit string) string {
	var v string
	if err := json.Unmarshal([]byte(lit), &v); err != nil {
		return lit
	}

	return v
}

// quote encodes v as a JSON string, leaving <, > and & as they are.
func quote(v string) string {
	var b strings.Builder

	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v) // a string always encodes

	return strings.TrimSuffix(b.String(), "\n")
}

// Patterns masks the shapes and named values alone, for a caller that does
// not know the exact values (agentink-service).
func Patterns(s string) string {
	return (&Redactor{}).String(s)
}
