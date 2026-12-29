// Package profilesapi serves GET and POST /v1/profiles (INK-69 slice H5): list the profiles of the
// request's user and create one. Both are instance routes: they use no profile runtime. The user
// is always the scope's, which the credential or the default names, so a body can never create a
// profile for another user.
package profilesapi

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/mkubasz/agentink/internal/accounts"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

// Handler serves the profile routes over an accounts.Service.
type Handler struct{ Accounts *accounts.Service }

// Register mounts the two routes. guard (nil: none) wraps the creation.
func (h Handler) Register(mux *http.ServeMux, guard func(http.Handler) http.Handler) {
	mux.HandleFunc("GET /v1/profiles", h.list)

	create := http.Handler(http.HandlerFunc(h.create))
	if guard != nil {
		create = guard(create)
	}

	mux.Handle("POST /v1/profiles", create)
}

func (h Handler) list(w http.ResponseWriter, r *http.Request) {
	scope, _ := tenancy.FromContext(r.Context())
	if scope.User == "" {
		scope = tenancy.DefaultScope()
	}

	profiles, err := h.Accounts.List(scope.User)
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)

		return
	}

	out := api.ProfileList{Profiles: make([]api.Profile, 0, len(profiles))}

	for _, p := range profiles {
		if tenancy.IsBound(r.Context()) && p.Slug != scope.Profile {
			continue // a token bound to a profile sees that profile only (INK-69 H6)
		}

		out.Profiles = append(out.Profiles, view(p))
	}

	httpapi.WriteJSON(w, http.StatusOK, out)
}

func (h Handler) create(w http.ResponseWriter, r *http.Request) {
	scope, _ := tenancy.FromContext(r.Context())
	if scope.User == "" {
		scope = tenancy.DefaultScope()
	}

	var req api.CreateProfileRequest
	if err := httpapi.Decode(r, &req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)

		return
	}

	p, err := h.Accounts.Create(scope.User, req.Slug, req.World)

	switch {
	case err == nil:
		httpapi.WriteJSON(w, http.StatusCreated, view(p))
	case errors.Is(err, accounts.ErrExists):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, tenancy.ErrInvalidScope), errors.Is(err, accounts.ErrUnknownWorld):
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("profile %q: %w", req.Slug, err))
	default:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	}
}

func view(p accounts.Profile) api.Profile {
	return api.Profile{ID: p.ID, Slug: p.Slug, User: p.User, World: p.World, CreatedAt: p.CreatedAt, ArchivedAt: p.ArchivedAt}
}
