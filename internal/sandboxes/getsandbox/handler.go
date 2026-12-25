package getsandbox

import (
	"context"
	"strconv"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// Handler reads sandboxes and operations.
type Handler struct{ reader domain.SandboxReader }

// New wires the slice.
func New(reader domain.SandboxReader) *Handler { return &Handler{reader: reader} }

// Handle answers with the view and the ETag value.
func (h *Handler) Handle(ctx context.Context, q Query) (domain.SandboxView, string, error) {
	s, err := h.reader.Get(ctx, q.SandboxID)
	if err != nil {
		return domain.SandboxView{}, "", err
	}

	v := domain.View(s)

	return v, strconv.Quote(strconv.FormatUint(v.ResourceVersion, 10)), nil
}

// Operation answers with one operation.
func (h *Handler) Operation(ctx context.Context, q OperationQuery) (domain.Operation, error) {
	return h.reader.GetOperation(ctx, q.OperationID)
}
