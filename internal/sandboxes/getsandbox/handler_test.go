package getsandbox_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mkubasz/agentink/internal/sandboxes/conformance"
	"github.com/mkubasz/agentink/internal/sandboxes/domain"
	"github.com/mkubasz/agentink/internal/sandboxes/getsandbox"
	"github.com/mkubasz/agentink/internal/sandboxes/statestore/memory"
)

func TestGetSandbox_ViewAndETag(t *testing.T) {
	t.Parallel()

	st := memory.New()

	in, err := conformance.CreateIntent("sb-00000000000000000000000001", "op-00000000000000000000000001", "", conformance.Plan(), conformance.T0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.CommitIntent(context.Background(), in); err != nil {
		t.Fatal(err)
	}

	h := getsandbox.New(st)

	v, etag, err := h.Handle(context.Background(), getsandbox.Query{SandboxID: in.Sandbox.ID})
	if err != nil || v.ID != in.Sandbox.ID || etag != `"1"` || v.Status.Phase != domain.PhasePending {
		t.Fatalf("view %+v etag %s err %v", v, etag, err)
	}

	op, err := h.Operation(context.Background(), getsandbox.OperationQuery{OperationID: in.OperationID})
	if err != nil || op.Action != domain.ActionCreate {
		t.Fatalf("operation %+v err %v", op, err)
	}

	if _, _, err := h.Handle(context.Background(), getsandbox.Query{SandboxID: "sb-missing"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: err = %v", err)
	}
}
