package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

type ctxKey struct{}

// Middleware requires a valid `Authorization: Bearer <access token>` header. It answers 401 otherwise and
// stores the caller's user ID in the request context (read it with UserID).
func Middleware(tokens *Tokens) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scheme, token, ok := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") {
				unauthorized(w)
				return
			}
			id, err := tokens.Parse(strings.TrimSpace(token))
			if err != nil {
				unauthorized(w)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, id)))
		})
	}
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="petinvet"`)
	problem.Write(w, problem.New(http.StatusUnauthorized, "The access token is missing, invalid or expired."))
}

// WithUserID returns ctx carrying id as the authenticated user. Middleware does this for real requests;
// tests and other middleware can use it to set the caller.
func WithUserID(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// UserID returns the authenticated user stored by Middleware.
func UserID(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(ctxKey{}).(uuid.UUID)
	return id, ok
}
