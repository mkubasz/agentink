package app_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/platform/session"
)

// feedDenied is the explicit deny list: every inbox event type that is not announced on the
// session channel, each by a decision (the spec's table). A new inbox type must be added here or
// get a row in the session feed; the test below fails until it does.
var feedDenied = []string{
	"QuestionWithdrawn", "PageRendered", "PagePublished", "InkReceived", "AnswerRecognized",
	"ConfirmationRequested", "AnswerBatchConfirmed", "AnswerRejected", "AnswerDelivered", "DeliveryFailed",
}

// inboxEventTypes reads the Event* string constants of the inbox domain from its source, so a new
// constant cannot be missed.
func inboxEventTypes(t *testing.T) []string {
	t.Helper()

	files, err := filepath.Glob(filepath.Join("..", "inbox", "domain", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("inbox domain sources: %v, %v", files, err)
	}

	var out []string

	fset := token.NewFileSet()

	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}

		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}

		out = append(out, eventConsts(file)...)
	}

	slices.Sort(out)

	return out
}

// eventConsts returns the string values of the constants named Event* in one file.
func eventConsts(file *ast.File) []string {
	var out []string

	for _, d := range file.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}

		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}

			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, "Event") || i >= len(vs.Values) {
					continue
				}

				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					v, _ := strconv.Unquote(lit.Value)
					out = append(out, v)
				}
			}
		}
	}

	return out
}

func TestSessionFeed_EveryInboxEventTypeIsMappedOrDenied(t *testing.T) {
	t.Parallel()

	mapped := session.FeedTypes()
	denied := slices.Clone(feedDenied)

	for _, typ := range inboxEventTypes(t) {
		inMap, inDeny := slices.Contains(mapped, typ), slices.Contains(denied, typ)

		switch {
		case inMap && inDeny:
			t.Errorf("%s is both mapped and denied", typ)
		case !inMap && !inDeny:
			t.Errorf("inbox event type %s is neither in the session feed nor in the deny list: decide who may see it (INK-69 spec table) and add one row", typ)
		}
	}

	// Nothing mapped or denied may be a type that no longer exists.
	all := inboxEventTypes(t)
	for _, typ := range slices.Concat(mapped, denied) {
		if !slices.Contains(all, typ) {
			t.Errorf("%s is listed but is not an inbox event type", typ)
		}
	}
}
