package listsandboxes

import (
	"context"

	"github.com/mkubasz/agentink/internal/sandboxes/domain"
)

// Handler lists sandboxes.
type Handler struct{ reader domain.SandboxReader }

// New wires the slice.
func New(reader domain.SandboxReader) *Handler { return &Handler{reader: reader} }

// Handle answers with one page of views.
func (h *Handler) Handle(ctx context.Context, q Query) (domain.ListView, error) {
	items, next, err := h.reader.List(ctx, domain.ListQuery{Owner: q.Owner, Phase: q.Phase, Limit: q.Limit, Cursor: q.Cursor})
	if err != nil {
		return domain.ListView{}, err
	}

	out := domain.ListView{Items: make([]domain.SandboxView, 0, len(items)), NextCursor: next}
	for _, s := range items {
		out.Items = append(out.Items, domain.View(s))
	}

	return out, nil
}
