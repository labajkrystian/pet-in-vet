package pets

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	mailer "github.com/labajkrystian/pet-in-vet/api/internal/mail"
)

// InviteTTL is how long an invite link works (BR-11).
const InviteTTL = 7 * 24 * time.Hour

// Errors of the sharing use cases.
var (
	// ErrLastOwner: the change would leave the pet without an owner (BR-10).
	ErrLastOwner = errors.New("pets: last owner")
	// ErrAlreadyMember: the person is already a member of the pet.
	ErrAlreadyMember = errors.New("pets: already a member")
	// ErrInviteNotFound: no such invite, or it was meant for another account.
	ErrInviteNotFound = errors.New("pets: invite not found")
	// ErrInviteGone: the invite expired, was revoked or was already used.
	ErrInviteGone = errors.New("pets: invite gone")
)

// Member is a person who shares a pet.
type Member struct {
	UserID      uuid.UUID
	Email       string
	DisplayName string
	Role        Role
	CreatedAt   time.Time
}

// Invite is a pending invitation to join a pet.
type Invite struct {
	ID        uuid.UUID
	PetID     uuid.UUID
	Email     string
	Role      Role
	ExpiresAt time.Time
	CreatedAt time.Time
}

// NewInvite is what the store persists for an invite. TokenHash is the SHA-256 of the emailed token.
type NewInvite struct {
	PetID     uuid.UUID
	Email     string
	Role      Role
	TokenHash []byte
	ExpiresAt time.Time
	CreatedBy uuid.UUID
}

// MemberStore is the persistence of members and invites.
type MemberStore interface {
	ListMembers(ctx context.Context, petID uuid.UUID) ([]Member, error)
	IsMemberEmail(ctx context.Context, petID uuid.UUID, email string) (bool, error)
	// CreateInvite revokes earlier pending invites for the same email, then inserts the new one.
	CreateInvite(ctx context.Context, n NewInvite, now time.Time) (Invite, error)
	ListPendingInvites(ctx context.Context, petID uuid.UUID, now time.Time) ([]Invite, error)
	// RevokeInvite returns ErrInviteNotFound when no pending invite of that pet has the ID.
	RevokeInvite(ctx context.Context, petID, inviteID uuid.UUID, now time.Time) error
	// SetRole returns ErrNotFound for a non-member target and ErrLastOwner when it would demote the last owner.
	SetRole(ctx context.Context, petID, targetID uuid.UUID, role Role, actorID uuid.UUID) (Member, error)
	// RemoveMember returns ErrNotFound for a non-member target and ErrLastOwner when it is the last owner.
	RemoveMember(ctx context.Context, petID, targetID uuid.UUID) error
	// AcceptInvite adds userID with the invited role. It returns the pet ID and the errors ErrInviteNotFound,
	// ErrInviteGone and ErrAlreadyMember.
	AcceptInvite(ctx context.Context, tokenHash []byte, userID uuid.UUID, now time.Time) (uuid.UUID, error)
}

// MemberService implements sharing: members, roles and invites (BR-08, BR-10, BR-11).
type MemberService struct {
	pets    *Service
	store   MemberStore
	mailer  mailer.Sender
	baseURL string
	log     *slog.Logger
	now     func() time.Time
}

// MemberOption configures a MemberService.
type MemberOption func(*MemberService)

// WithMailer enables invite emails. baseURL is the web app origin used in the link.
func WithMailer(sender mailer.Sender, baseURL string) MemberOption {
	return func(s *MemberService) { s.mailer, s.baseURL = sender, strings.TrimRight(baseURL, "/") }
}

// WithLogger sets the logger for mails that could not be sent.
func WithLogger(l *slog.Logger) MemberOption { return func(s *MemberService) { s.log = l } }

// WithClock overrides the clock (tests).
func WithClock(now func() time.Time) MemberOption { return func(s *MemberService) { s.now = now } }

// NewMemberService returns the sharing service. pets does the role checks.
func NewMemberService(pets *Service, store MemberStore, opts ...MemberOption) *MemberService {
	s := &MemberService{pets: pets, store: store, log: slog.Default(), now: time.Now}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Members lists the members of a pet. Any member may.
func (s *MemberService) Members(ctx context.Context, userID, petID uuid.UUID) ([]Member, error) {
	if _, err := s.pets.Authorize(ctx, userID, petID, PermRead); err != nil {
		return nil, err
	}
	return s.store.ListMembers(ctx, petID)
}

// Invites lists pending invites. Owners only.
func (s *MemberService) Invites(ctx context.Context, userID, petID uuid.UUID) ([]Invite, error) {
	if _, err := s.pets.Authorize(ctx, userID, petID, PermManage); err != nil {
		return nil, err
	}
	return s.store.ListPendingInvites(ctx, petID, s.now().UTC())
}

// Invite creates an invite and emails the link. Owners only.
func (s *MemberService) Invite(ctx context.Context, userID, petID uuid.UUID, email string, role Role) (Invite, error) {
	p, err := s.pets.Authorize(ctx, userID, petID, PermManage)
	if err != nil {
		return Invite{}, err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	var errs []FieldError
	if !validEmail(email) {
		errs = append(errs, FieldError{"email", "must be a valid email address"})
	}
	switch role {
	case RoleOwner, RoleEditor, RoleViewer:
	default:
		errs = append(errs, FieldError{"role", "must be owner, editor or viewer"})
	}
	if len(errs) > 0 {
		return Invite{}, &ValidationError{Fields: errs}
	}
	isMember, err := s.store.IsMemberEmail(ctx, petID, email)
	if err != nil {
		return Invite{}, err
	}
	if isMember {
		return Invite{}, ErrAlreadyMember
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Invite{}, fmt.Errorf("pets: random token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now().UTC()
	inv, err := s.store.CreateInvite(ctx, NewInvite{
		PetID: petID, Email: email, Role: role, TokenHash: HashInviteToken(token),
		ExpiresAt: now.Add(InviteTTL), CreatedBy: userID,
	}, now)
	if err != nil {
		return Invite{}, err
	}
	s.sendInvite(ctx, inv, p.Name, token)
	return inv, nil
}

// sendInvite mails the link. A failure is logged without the token or address and does not fail the call:
// the owner can see the pending invite and send a new one.
func (s *MemberService) sendInvite(ctx context.Context, inv Invite, petName, token string) {
	if s.mailer == nil {
		return
	}
	link := fmt.Sprintf("%s/accept-invite?token=%s", s.baseURL, url.QueryEscape(token))
	body := fmt.Sprintf("You were invited to share %s on petInVet as %s.\n\nLog in (or sign up with this email address) and open this link to accept:\n%s\n\nThe link works for 7 days. If you did not expect this invite, ignore this email.\n",
		sanitizeLine(petName), inv.Role, link)
	err := s.mailer.Send(ctx, mailer.Message{To: inv.Email, Subject: "You were invited to a pet on petInVet", Body: body})
	if err != nil {
		s.log.WarnContext(ctx, "invite email not sent", slog.String("invite_id", inv.ID.String()), slog.String("error", err.Error()))
	}
}

// RevokeInvite revokes a pending invite. Owners only.
func (s *MemberService) RevokeInvite(ctx context.Context, userID, petID, inviteID uuid.UUID) error {
	if _, err := s.pets.Authorize(ctx, userID, petID, PermManage); err != nil {
		return err
	}
	if err := s.store.RevokeInvite(ctx, petID, inviteID, s.now().UTC()); err != nil {
		if errors.Is(err, ErrInviteNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// ChangeRole sets a member's role. Owners only; the last owner cannot be demoted (BR-10).
func (s *MemberService) ChangeRole(ctx context.Context, userID, petID, targetID uuid.UUID, role Role) (Member, error) {
	if _, err := s.pets.Authorize(ctx, userID, petID, PermManage); err != nil {
		return Member{}, err
	}
	switch role {
	case RoleOwner, RoleEditor, RoleViewer:
	default:
		return Member{}, &ValidationError{Fields: []FieldError{{"role", "must be owner, editor or viewer"}}}
	}
	return s.store.SetRole(ctx, petID, targetID, role, userID)
}

// Remove removes a member. Owners may remove anyone; any member may remove themselves (leave).
// The last owner cannot be removed or leave (BR-10).
func (s *MemberService) Remove(ctx context.Context, userID, petID, targetID uuid.UUID) error {
	need := PermManage
	if userID == targetID {
		need = PermRead
	}
	if _, err := s.pets.Authorize(ctx, userID, petID, need); err != nil {
		return err
	}
	return s.store.RemoveMember(ctx, petID, targetID)
}

// Accept lets the logged-in user join the pet of the invite (BR-11) and returns the pet.
func (s *MemberService) Accept(ctx context.Context, userID uuid.UUID, token string) (Pet, error) {
	if token == "" || len(token) > 256 {
		return Pet{}, ErrInviteNotFound
	}
	petID, err := s.store.AcceptInvite(ctx, HashInviteToken(token), userID, s.now().UTC())
	if err != nil {
		return Pet{}, err
	}
	return s.pets.Get(ctx, userID, petID)
}

// HashInviteToken is the SHA-256 stored in pet_invites.token_hash.
func HashInviteToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func validEmail(email string) bool {
	if email == "" || len(email) > 254 {
		return false
	}
	a, err := mail.ParseAddress(email)
	return err == nil && a.Address == email && a.Name == ""
}

// sanitizeLine keeps user text on one line of the mail body.
func sanitizeLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
