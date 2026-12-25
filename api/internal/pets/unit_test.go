package pets

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoleAllows(t *testing.T) {
	tests := []struct {
		role Role
		perm Permission
		want bool
	}{
		{RoleOwner, PermRead, true}, {RoleOwner, PermWrite, true}, {RoleOwner, PermManage, true},
		{RoleEditor, PermRead, true}, {RoleEditor, PermWrite, true}, {RoleEditor, PermManage, false},
		{RoleViewer, PermRead, true}, {RoleViewer, PermWrite, false}, {RoleViewer, PermManage, false},
		{Role("stranger"), PermRead, false},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, tt.role.Allows(tt.perm), "%s / %d", tt.role, tt.perm)
	}
}

// fakeStore keeps one pet and the roles of its members.
type fakeStore struct {
	pet      Pet
	roles    map[uuid.UUID]Role
	archived bool
	updated  *Fields
}

func (f *fakeStore) Create(context.Context, uuid.UUID, Fields) (Pet, error) { return Pet{}, nil }
func (f *fakeStore) GetForMember(_ context.Context, userID, _ uuid.UUID) (Pet, error) {
	role, ok := f.roles[userID]
	if !ok {
		return Pet{}, ErrNotFound
	}
	p := f.pet
	p.Role = role
	return p, nil
}
func (f *fakeStore) List(context.Context, uuid.UUID, bool, *PageCursor, int) ([]Pet, error) {
	return nil, nil
}
func (f *fakeStore) Update(_ context.Context, _, _ uuid.UUID, fl Fields) error {
	f.updated = &fl
	return nil
}
func (f *fakeStore) Archive(context.Context, uuid.UUID, uuid.UUID) error {
	f.archived = true
	return nil
}

func TestPermissionsPerRole(t *testing.T) {
	owner, editor, viewer, stranger := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	name := "Rex"
	tests := []struct {
		name    string
		user    uuid.UUID
		act     func(*Service, uuid.UUID) error
		wantErr error
	}{
		{"owner reads", owner, func(s *Service, u uuid.UUID) error { _, err := s.Get(context.Background(), u, uuid.New()); return err }, nil},
		{"editor reads", editor, func(s *Service, u uuid.UUID) error { _, err := s.Get(context.Background(), u, uuid.New()); return err }, nil},
		{"viewer reads", viewer, func(s *Service, u uuid.UUID) error { _, err := s.Get(context.Background(), u, uuid.New()); return err }, nil},
		{"stranger reads", stranger, func(s *Service, u uuid.UUID) error { _, err := s.Get(context.Background(), u, uuid.New()); return err }, ErrNotFound},
		{"owner updates", owner, func(s *Service, u uuid.UUID) error {
			_, err := s.Update(context.Background(), u, uuid.New(), Update{Name: &name})
			return err
		}, nil},
		{"editor updates", editor, func(s *Service, u uuid.UUID) error {
			_, err := s.Update(context.Background(), u, uuid.New(), Update{Name: &name})
			return err
		}, nil},
		{"viewer cannot update", viewer, func(s *Service, u uuid.UUID) error {
			_, err := s.Update(context.Background(), u, uuid.New(), Update{Name: &name})
			return err
		}, ErrForbidden},
		{"stranger update is 404", stranger, func(s *Service, u uuid.UUID) error {
			_, err := s.Update(context.Background(), u, uuid.New(), Update{Name: &name})
			return err
		}, ErrNotFound},
		{"owner archives", owner, func(s *Service, u uuid.UUID) error { return s.Archive(context.Background(), u, uuid.New()) }, nil},
		{"editor cannot archive", editor, func(s *Service, u uuid.UUID) error { return s.Archive(context.Background(), u, uuid.New()) }, ErrForbidden},
		{"viewer cannot archive", viewer, func(s *Service, u uuid.UUID) error { return s.Archive(context.Background(), u, uuid.New()) }, ErrForbidden},
		{"stranger archive is 404", stranger, func(s *Service, u uuid.UUID) error { return s.Archive(context.Background(), u, uuid.New()) }, ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{
				pet:   Pet{Name: "Old", Species: "dog", Sex: "unknown"},
				roles: map[uuid.UUID]Role{owner: RoleOwner, editor: RoleEditor, viewer: RoleViewer},
			}
			err := tt.act(NewService(store), tt.user)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Nil(t, store.updated, "a denied call must not write")
				assert.False(t, store.archived, "a denied call must not archive")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestValidation(t *testing.T) {
	future := time.Now().Add(48 * time.Hour)
	tests := []struct {
		name  string
		f     Fields
		field string
	}{
		{"blank name", Fields{Name: "  ", Species: "dog"}, "name"},
		{"missing species", Fields{Name: "Rex"}, "species"},
		{"long name", Fields{Name: string(make([]rune, 101)), Species: "dog"}, "name"},
		{"bad sex", Fields{Name: "Rex", Species: "dog", Sex: "robot"}, "sex"},
		{"future birth", Fields{Name: "Rex", Species: "dog", BirthOn: &future}, "birthOn"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewService(&fakeStore{}).Create(context.Background(), uuid.New(), tt.f)
			var verr *ValidationError
			require.ErrorAs(t, err, &verr)
			assert.Equal(t, tt.field, verr.Fields[0].Field)
		})
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := PageCursor{CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC), ID: uuid.New()}
	got, ok := decodeCursor(encodeCursor(c))
	require.True(t, ok)
	assert.True(t, c.CreatedAt.Equal(got.CreatedAt))
	assert.Equal(t, c.ID, got.ID)
	_, ok = decodeCursor("not a cursor")
	assert.False(t, ok)
}
