package reminders

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
)

type fakeNotifier struct {
	users  []uuid.UUID
	pets   []uuid.UUID
	titles []string
	bodies []string
	err    error
}

func (n *fakeNotifier) NotifyText(_ context.Context, userID, petID uuid.UUID, title, body string) error {
	n.users = append(n.users, userID)
	n.pets = append(n.pets, petID)
	n.titles = append(n.titles, title)
	n.bodies = append(n.bodies, body)
	return n.err
}

func TestRunnerPushesEmailedRemindersToTheirUser(t *testing.T) {
	user, pet := uuid.New(), uuid.New()
	store := &fakeStore{pending: []Pending{
		{ID: uuid.New(), UserID: user, PetID: pet, Kind: KindVaccination, Title: "Rabies", DueOn: day("2026-03-12"), Email: "a@example.com", PetName: "Rex"},
	}}
	n := &fakeNotifier{err: errors.New("push down")}
	res, err := NewRunner(store, &mail.Recorder{}, "https://app.example", nil, WithNotifier(n)).Run(context.Background(), day("2026-03-10"))
	require.NoError(t, err, "a push failure never fails the job")
	assert.Equal(t, 1, res.Sent)
	assert.Equal(t, []uuid.UUID{user}, n.users)
	assert.Equal(t, []uuid.UUID{pet}, n.pets, "the push names the pet so a tap can open it")
	assert.Equal(t, []string{"Rex: Rabies vaccination"}, n.titles)
	assert.Equal(t, []string{"Rabies vaccination for Rex is due in 2 days (2026-03-12)."}, n.bodies)
}

func TestRunnerDoesNotPushWhenTheEmailFailed(t *testing.T) {
	store := &fakeStore{pending: []Pending{{ID: uuid.New(), UserID: uuid.New(), Kind: KindFollowUp, DueOn: day("2026-03-11"), Email: "a@example.com", PetName: "Rex"}}}
	n := &fakeNotifier{}
	_, err := NewRunner(store, &mail.Recorder{Err: errors.New("smtp down")}, "https://app.example", nil, WithNotifier(n)).Run(context.Background(), day("2026-03-10"))
	require.NoError(t, err)
	assert.Empty(t, n.users, "the retry next run pushes it, so it is not pushed twice")
}
