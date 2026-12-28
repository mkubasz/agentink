package tenancy

import (
	"fmt"
	"net/http"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// ProfileHeader names the profile a request works in (ADR 0064, INK-66 Q2).
// The shell sets it; a request without it goes to the default profile, so
// existing clients keep working.
const ProfileHeader = "X-AgentInk-Profile"

// Middleware puts a Scope in the request context. The user is the one an
// earlier authenticator already put there, or the default user; the header can
// only pick a profile of that user, never another user. A name that is not a
// slug is answered with 400 and never reaches next.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, ok := FromContext(r.Context())
		if !ok {
			scope = DefaultScope()
		}

		if name := r.Header.Get(ProfileHeader); name != "" {
			scope.Profile = name
		} else {
			scope.Profile = DefaultProfile
		}

		if err := scope.Validate(); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("bad %s header: %w", ProfileHeader, err))

			return
		}

		next.ServeHTTP(w, r.WithContext(WithScope(r.Context(), scope)))
	})
}
