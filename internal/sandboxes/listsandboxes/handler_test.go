package listsandboxes_test

import (
	"context"
	"testing"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/listsandboxes"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
)

func TestListSandboxes_PagesInIDOrder(t *testing.T) {
	t.Parallel()

	st := memory.New()
	ids := conformance.IDs()

	for range 3 {
		in, err := conformance.CreateIntent(ids("sb"), ids("op"), "", conformance.Plan(), conformance.T0)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := st.CommitIntent(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}

	h := listsandboxes.New(st)

	first, err := h.Handle(context.Background(), listsandboxes.Query{Limit: 2})
	if err != nil || len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("first page %+v err %v", first, err)
	}

	rest, err := h.Handle(context.Background(), listsandboxes.Query{Limit: 2, Cursor: first.NextCursor})
	if err != nil || len(rest.Items) != 1 || rest.NextCursor != "" || rest.Items[0].ID <= first.Items[1].ID {
		t.Fatalf("second page %+v err %v", rest, err)
	}

	none, _ := h.Handle(context.Background(), listsandboxes.Query{Owner: "nobody/x"})
	if len(none.Items) != 0 {
		t.Fatalf("owner filter: %d", len(none.Items))
	}
}
