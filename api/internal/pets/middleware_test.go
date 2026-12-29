package pets

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
)

func asUser(id uuid.UUID) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithUserID(r.Context(), id)))
		})
	}
}

func TestRequirePet(t *testing.T) {
	owner, editor, viewer, stranger := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	roles := map[uuid.UUID]Role{owner: RoleOwner, editor: RoleEditor, viewer: RoleViewer}
	tests := []struct {
		name string
		user uuid.UUID
		need Permission
		want int
	}{
		{"owner read", owner, PermRead, 200}, {"owner write", owner, PermWrite, 200}, {"owner manage", owner, PermManage, 200},
		{"editor read", editor, PermRead, 200}, {"editor write", editor, PermWrite, 200}, {"editor manage", editor, PermManage, 403},
		{"viewer read", viewer, PermRead, 200}, {"viewer write", viewer, PermWrite, 403}, {"viewer manage", viewer, PermManage, 403},
		{"stranger read", stranger, PermRead, 404}, {"stranger write", stranger, PermWrite, 404}, {"stranger manage", stranger, PermManage, 404},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(&fakeStore{pet: Pet{Name: "Rex"}, roles: roles})
			called := false
			r := chi.NewRouter()
			r.Use(asUser(tt.user))
			r.With(RequirePet(svc, tt.need)).Get("/pets/{petId}", func(_ http.ResponseWriter, r *http.Request) {
				called = true
				p, ok := FromContext(r.Context())
				assert.True(t, ok)
				assert.Equal(t, roles[tt.user], p.Role)
			})
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/pets/"+uuid.NewString(), nil))
			assert.Equal(t, tt.want, rec.Code)
			assert.Equal(t, tt.want == 200, called, "handler runs only when allowed")
		})
	}
}

func TestRequirePetMalformedID(t *testing.T) {
	r := chi.NewRouter()
	r.Use(asUser(uuid.New()))
	r.With(RequirePet(NewService(&fakeStore{}), PermRead)).Get("/pets/{petId}", func(http.ResponseWriter, *http.Request) {})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/pets/nope", nil))
	assert.Equal(t, 404, rec.Code)
}
