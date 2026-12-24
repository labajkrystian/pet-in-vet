package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	appmail "github.com/labajkrystian/pet-in-vet/api/internal/mail"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

// RefreshTokenTTL is the lifetime of a refresh token (BR-02).
const RefreshTokenTTL = 30 * 24 * time.Hour

// Input limits.
const (
	MinPasswordLen = 10
	MaxPasswordLen = 128
	MaxDisplayName = 100
	MaxEmailLen    = 254
)

// Errors returned by Service. Handlers map them to problem responses.
var (
	ErrEmailTaken          = errors.New("auth: email already registered")
	ErrInvalidCredentials  = errors.New("auth: invalid credentials")
	ErrInvalidRefreshToken = errors.New("auth: invalid refresh token")
)

// FieldError is one invalid input field.
type FieldError struct{ Field, Message string }

// ValidationError lists invalid input fields.
type ValidationError struct{ Fields []FieldError }

func (e *ValidationError) Error() string { return "auth: invalid input" }

// Store is the part of the repository the service needs.
type Store interface {
	CreateUser(ctx context.Context, arg repository.CreateUserParams) (repository.User, error)
	GetUserByEmail(ctx context.Context, email string) (repository.User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (repository.User, error)
	CreateRefreshToken(ctx context.Context, arg repository.CreateRefreshTokenParams) (repository.RefreshToken, error)
	GetRefreshTokenByHash(ctx context.Context, tokenHash []byte) (repository.RefreshToken, error)
	RevokeRefreshToken(ctx context.Context, arg repository.RevokeRefreshTokenParams) (repository.RefreshToken, error)
	RevokeRefreshTokenFamily(ctx context.Context, familyID uuid.UUID) (int64, error)
	EmailStore
}

// Session is the result of register, login and refresh.
type Session struct {
	AccessToken  string
	ExpiresIn    time.Duration
	RefreshToken string // opaque, only returned here; the database keeps its SHA-256 hash
	User         repository.User
}

// Service holds the account and session rules.
type Service struct {
	store  Store
	tokens *Tokens
	now    func() time.Time
	mailer appmail.Sender // nil disables emails
	// baseURL is the web app origin used in email links.
	baseURL string
	log     *slog.Logger
	// dummyHash is verified when the email is unknown, so login timing does not reveal accounts.
	dummyHash string
}

// NewService builds a Service.
func NewService(store Store, tokens *Tokens, opts ...Option) (*Service, error) {
	dummy, err := HashPassword("not-a-real-password")
	if err != nil {
		return nil, err
	}
	s := &Service{store: store, tokens: tokens, now: time.Now, dummyHash: dummy, log: slog.Default()}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}

// Tokens returns the access token signer/verifier.
func (s *Service) Tokens() *Tokens { return s.tokens }

// Register creates an account and signs it in.
func (s *Service) Register(ctx context.Context, email, password, displayName string) (Session, error) {
	email = normalizeEmail(email)
	displayName = strings.TrimSpace(displayName)
	var fields []FieldError
	if !validEmail(email) {
		fields = append(fields, FieldError{"email", "must be a valid email address"})
	}
	if n := utf8.RuneCountInString(password); n < MinPasswordLen || n > MaxPasswordLen {
		fields = append(fields, FieldError{"password", fmt.Sprintf("must be %d-%d characters", MinPasswordLen, MaxPasswordLen)})
	}
	if utf8.RuneCountInString(displayName) > MaxDisplayName {
		fields = append(fields, FieldError{"displayName", fmt.Sprintf("must be at most %d characters", MaxDisplayName)})
	}
	if len(fields) > 0 {
		return Session{}, &ValidationError{Fields: fields}
	}

	hash, err := HashPassword(password)
	if err != nil {
		return Session{}, err
	}
	user, err := s.store.CreateUser(ctx, repository.CreateUserParams{Email: email, PasswordHash: hash, DisplayName: displayName})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Session{}, ErrEmailTaken
		}
		return Session{}, fmt.Errorf("create user: %w", err)
	}
	s.sendToken(ctx, user, purposeVerify)
	return s.startSession(ctx, user, uuid.New())
}

// Login checks the credentials and starts a new session (a new token family).
// Wrong password and unknown email give the same error.
func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	email = normalizeEmail(email)
	var fields []FieldError
	if email == "" {
		fields = append(fields, FieldError{"email", "is required"})
	}
	if password == "" {
		fields = append(fields, FieldError{"password", "is required"})
	}
	if len(fields) > 0 {
		return Session{}, &ValidationError{Fields: fields}
	}
	if utf8.RuneCountInString(password) > MaxPasswordLen {
		return Session{}, ErrInvalidCredentials
	}

	user, err := s.store.GetUserByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		_, _ = VerifyPassword(password, s.dummyHash)
		return Session{}, ErrInvalidCredentials
	case err != nil:
		return Session{}, fmt.Errorf("get user: %w", err)
	}
	ok, err := VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return Session{}, ErrInvalidCredentials
	}
	return s.startSession(ctx, user, uuid.New())
}

// Refresh rotates a refresh token: the presented token is revoked and a new one in the same family is issued.
// A token that was already rotated or revoked is treated as stolen and its whole family is revoked.
func (s *Service) Refresh(ctx context.Context, token string) (Session, error) {
	old, err := s.store.GetRefreshTokenByHash(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return Session{}, fmt.Errorf("get refresh token: %w", err)
	}
	if old.RevokedAt != nil {
		return Session{}, s.revokeFamily(ctx, old.FamilyID)
	}
	if !old.ExpiresAt.After(s.now()) {
		return Session{}, ErrInvalidRefreshToken
	}
	user, err := s.store.GetUserByID(ctx, old.UserID)
	if err != nil {
		return Session{}, fmt.Errorf("get user: %w", err)
	}

	// Create the successor first, then claim the old token. Only one concurrent caller can claim it;
	// the loser has presented a token that was just used, which is reuse.
	sess, next, err := s.issue(ctx, user, old.FamilyID)
	if err != nil {
		return Session{}, err
	}
	if _, err := s.store.RevokeRefreshToken(ctx, repository.RevokeRefreshTokenParams{ID: old.ID, ReplacedBy: &next.ID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Session{}, s.revokeFamily(ctx, old.FamilyID)
		}
		return Session{}, fmt.Errorf("revoke refresh token: %w", err)
	}
	return sess, nil
}

// Logout revokes the whole session (token family) of the presented refresh token.
// It never reports an unknown or missing token.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	rt, err := s.store.GetRefreshTokenByHash(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get refresh token: %w", err)
	}
	if _, err := s.store.RevokeRefreshTokenFamily(ctx, rt.FamilyID); err != nil {
		return fmt.Errorf("revoke family: %w", err)
	}
	return nil
}

// revokeFamily revokes a family after reuse and returns ErrInvalidRefreshToken, or the storage error.
func (s *Service) revokeFamily(ctx context.Context, familyID uuid.UUID) error {
	if _, err := s.store.RevokeRefreshTokenFamily(ctx, familyID); err != nil {
		return fmt.Errorf("revoke family: %w", err)
	}
	return ErrInvalidRefreshToken
}

func (s *Service) startSession(ctx context.Context, user repository.User, family uuid.UUID) (Session, error) {
	sess, _, err := s.issue(ctx, user, family)
	return sess, err
}

func (s *Service) issue(ctx context.Context, user repository.User, family uuid.UUID) (Session, repository.RefreshToken, error) {
	access, err := s.tokens.Issue(user.ID)
	if err != nil {
		return Session{}, repository.RefreshToken{}, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Session{}, repository.RefreshToken{}, fmt.Errorf("read random: %w", err)
	}
	refresh := base64.RawURLEncoding.EncodeToString(raw)
	rt, err := s.store.CreateRefreshToken(ctx, repository.CreateRefreshTokenParams{
		UserID:    user.ID,
		FamilyID:  family,
		TokenHash: hashToken(refresh),
		ExpiresAt: s.now().UTC().Add(RefreshTokenTTL),
	})
	if err != nil {
		return Session{}, repository.RefreshToken{}, fmt.Errorf("create refresh token: %w", err)
	}
	return Session{AccessToken: access, ExpiresIn: AccessTokenTTL, RefreshToken: refresh, User: user}, rt, nil
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func validEmail(email string) bool {
	if email == "" || len(email) > MaxEmailLen {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email
}
