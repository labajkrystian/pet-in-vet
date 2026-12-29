package pets

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

var _ MemberStore = (*PgStore)(nil)

func inviteFromRow(r repository.PetInvite) Invite {
	return Invite{ID: r.ID, PetID: r.PetID, Email: r.Email, Role: Role(r.Role), ExpiresAt: r.ExpiresAt, CreatedAt: r.CreatedAt}
}

// ListMembers returns the members of a pet, oldest first.
func (s *PgStore) ListMembers(ctx context.Context, petID uuid.UUID) ([]Member, error) {
	rows, err := s.q.ListPetMembers(ctx, petID)
	if err != nil {
		return nil, fmt.Errorf("pets: list members: %w", err)
	}
	out := make([]Member, len(rows))
	for i, r := range rows {
		out[i] = Member{UserID: r.UserID, Email: r.Email, DisplayName: r.DisplayName, Role: Role(r.Role), CreatedAt: r.CreatedAt}
	}
	return out, nil
}

// IsMemberEmail reports whether a member of the pet has this (lower-case) email.
func (s *PgStore) IsMemberEmail(ctx context.Context, petID uuid.UUID, email string) (bool, error) {
	ok, err := s.q.PetMemberEmailExists(ctx, repository.PetMemberEmailExistsParams{PetID: petID, Email: email})
	if err != nil {
		return false, fmt.Errorf("pets: member email: %w", err)
	}
	return ok, nil
}

// CreateInvite replaces any pending invite for the same email with a new one.
func (s *PgStore) CreateInvite(ctx context.Context, n NewInvite, now time.Time) (Invite, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Invite{}, fmt.Errorf("pets: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	if err := q.RevokePendingPetInvitesForEmail(ctx, repository.RevokePendingPetInvitesForEmailParams{PetID: n.PetID, Email: n.Email, Now: &now}); err != nil {
		return Invite{}, fmt.Errorf("pets: revoke old invites: %w", err)
	}
	row, err := q.InsertPetInvite(ctx, repository.InsertPetInviteParams{
		PetID: n.PetID, Email: n.Email, Role: string(n.Role), TokenHash: n.TokenHash, ExpiresAt: n.ExpiresAt, CreatedBy: n.CreatedBy,
	})
	if err != nil {
		return Invite{}, fmt.Errorf("pets: insert invite: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Invite{}, fmt.Errorf("pets: commit: %w", err)
	}
	return inviteFromRow(row), nil
}

// ListPendingInvites returns invites that are not accepted, revoked or expired.
func (s *PgStore) ListPendingInvites(ctx context.Context, petID uuid.UUID, now time.Time) ([]Invite, error) {
	rows, err := s.q.ListPendingPetInvites(ctx, repository.ListPendingPetInvitesParams{PetID: petID, Now: now})
	if err != nil {
		return nil, fmt.Errorf("pets: list invites: %w", err)
	}
	out := make([]Invite, len(rows))
	for i, r := range rows {
		out[i] = inviteFromRow(r)
	}
	return out, nil
}

// RevokeInvite marks a pending invite revoked.
func (s *PgStore) RevokeInvite(ctx context.Context, petID, inviteID uuid.UUID, now time.Time) error {
	n, err := s.q.RevokePetInvite(ctx, repository.RevokePetInviteParams{ID: inviteID, PetID: petID, Now: &now})
	if err != nil {
		return fmt.Errorf("pets: revoke invite: %w", err)
	}
	if n == 0 {
		return ErrInviteNotFound
	}
	return nil
}

// lockOwners locks the owner rows of the pet so concurrent role changes and removals serialize, and
// reports whether targetID is the only owner.
func lockOwners(ctx context.Context, q *repository.Queries, petID, targetID uuid.UUID) (isOnlyOwner bool, err error) {
	owners, err := q.LockPetOwners(ctx, petID)
	if err != nil {
		return false, fmt.Errorf("pets: lock owners: %w", err)
	}
	return len(owners) == 1 && owners[0] == targetID, nil
}

// SetRole changes a role in one transaction that keeps at least one owner (BR-10).
func (s *PgStore) SetRole(ctx context.Context, petID, targetID uuid.UUID, role Role, actorID uuid.UUID) (Member, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Member{}, fmt.Errorf("pets: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	only, err := lockOwners(ctx, q, petID, targetID)
	if err != nil {
		return Member{}, err
	}
	if only && role != RoleOwner {
		return Member{}, ErrLastOwner
	}
	n, err := q.UpdatePetMemberRole(ctx, repository.UpdatePetMemberRoleParams{PetID: petID, UserID: targetID, Role: string(role), ActorID: actorID})
	if err != nil {
		return Member{}, fmt.Errorf("pets: set role: %w", err)
	}
	if n == 0 {
		return Member{}, ErrNotFound
	}
	row, err := q.GetPetMemberView(ctx, repository.GetPetMemberViewParams{PetID: petID, UserID: targetID})
	if err != nil {
		return Member{}, fmt.Errorf("pets: get member: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Member{}, fmt.Errorf("pets: commit: %w", err)
	}
	return Member{UserID: row.UserID, Email: row.Email, DisplayName: row.DisplayName, Role: Role(row.Role), CreatedAt: row.CreatedAt}, nil
}

// RemoveMember deletes a membership in one transaction that keeps at least one owner (BR-10).
func (s *PgStore) RemoveMember(ctx context.Context, petID, targetID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pets: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	only, err := lockOwners(ctx, q, petID, targetID)
	if err != nil {
		return err
	}
	if only {
		return ErrLastOwner
	}
	n, err := q.DeletePetMember(ctx, repository.DeletePetMemberParams{PetID: petID, UserID: targetID})
	if err != nil {
		return fmt.Errorf("pets: remove member: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pets: commit: %w", err)
	}
	return nil
}

// AcceptInvite consumes the invite and adds the member in one transaction. The invite only works for the
// account whose email it was sent to; for anyone else it looks like an unknown token.
func (s *PgStore) AcceptInvite(ctx context.Context, tokenHash []byte, userID uuid.UUID, now time.Time) (uuid.UUID, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("pets: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)

	inv, err := q.GetPetInviteByTokenHashForUpdate(ctx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrInviteNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("pets: get invite: %w", err)
	}
	user, err := q.GetUserByID(ctx, userID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("pets: get user: %w", err)
	}
	if strings.ToLower(strings.TrimSpace(user.Email)) != inv.Email {
		return uuid.Nil, ErrInviteNotFound
	}
	if inv.AcceptedAt != nil || inv.RevokedAt != nil || !inv.ExpiresAt.After(now) {
		return uuid.Nil, ErrInviteGone
	}
	n, err := q.InsertPetMemberIfAbsent(ctx, repository.InsertPetMemberIfAbsentParams{
		PetID: inv.PetID, UserID: userID, Role: inv.Role, ActorID: inv.CreatedBy,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("pets: add member: %w", err)
	}
	if n == 0 {
		return uuid.Nil, ErrAlreadyMember
	}
	if err := q.MarkPetInviteAccepted(ctx, repository.MarkPetInviteAcceptedParams{ID: inv.ID, UserID: &userID, Now: &now}); err != nil {
		return uuid.Nil, fmt.Errorf("pets: mark accepted: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, fmt.Errorf("pets: commit: %w", err)
	}
	return inv.PetID, nil
}
