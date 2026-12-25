package pets

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

// Authorizer is the reusable role check (ADR-009). Packages with pet-scoped routes depend on it, not on
// the whole pets service.
type Authorizer interface {
	Authorize(ctx context.Context, userID, petID uuid.UUID, need Permission) (Pet, error)
}

var _ Authorizer = (*Service)(nil)

type petCtxKey struct{}

// FromContext returns the pet (with the caller's role) that RequirePet authorized for this request.
func FromContext(ctx context.Context) (Pet, bool) {
	p, ok := ctx.Value(petCtxKey{}).(Pet)
	return p, ok
}

// RequirePet is chi middleware for routes with a {petId} path parameter. It checks the caller's role before
// the handler runs: non-members and malformed IDs get 404 (BR-09), members with a too-weak role get 403.
// It must run after auth.Middleware. Every pet-scoped route, in any package, mounts it.
func RequirePet(authz Authorizer, need Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			petID, err := uuid.Parse(chi.URLParam(r, "petId"))
			userID, ok := auth.UserID(r.Context())
			if err != nil || !ok {
				problem.NotFound(w, r)
				return
			}
			p, err := authz.Authorize(r.Context(), userID, petID, need)
			switch {
			case err == nil:
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), petCtxKey{}, p)))
			case errors.Is(err, ErrNotFound):
				problem.NotFound(w, r)
			case errors.Is(err, ErrForbidden):
				problem.Write(w, problem.New(http.StatusForbidden, "Your role on this pet does not allow this action."))
			default:
				problem.Internal(w, r, err)
			}
		})
	}
}
