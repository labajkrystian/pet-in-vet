package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/labajkrystian/pet-in-vet/api/internal/mail"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

// Token lifetimes (BR-05 leaves them open; these are proposed rules).
const (
	VerifyEmailTTL   = 24 * time.Hour
	ResetPasswordTTL = time.Hour
)

// Token purposes stored in email_tokens.purpose.
const (
	purposeVerify = "verify_email"
	purposeReset  = "reset_password"
)

// ErrInvalidToken means a verification or reset token is unknown, expired or already used.
var ErrInvalidToken = errors.New("auth: invalid or expired token")

// EmailStore is the part of the repository the email flows need.
type EmailStore interface {
	CreateEmailToken(ctx context.Context, arg repository.CreateEmailTokenParams) (repository.EmailToken, error)
	ConsumeEmailToken(ctx context.Context, arg repository.ConsumeEmailTokenParams) (repository.EmailToken, error)
	InvalidateEmailTokens(ctx context.Context, arg repository.InvalidateEmailTokensParams) (int64, error)
	MarkUserEmailVerified(ctx context.Context, arg repository.MarkUserEmailVerifiedParams) error
	UpdateUserPassword(ctx context.Context, arg repository.UpdateUserPasswordParams) error
	RevokeUserRefreshTokens(ctx context.Context, userID uuid.UUID) (int64, error)
}

// Option configures a Service.
type Option func(*Service)

// WithMailer enables verification and reset emails. baseURL is the web app origin used in links.
func WithMailer(sender mail.Sender, baseURL string) Option {
	return func(s *Service) { s.mailer, s.baseURL = sender, baseURL }
}

// WithLogger sets the logger for non-fatal failures such as a mail that could not be sent.
func WithLogger(l *slog.Logger) Option { return func(s *Service) { s.log = l } }

// WithClock overrides the clock (tests).
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// SendVerification emails a fresh verification link, replacing earlier unused ones.
// It does nothing for an unknown or already verified address and never reveals which.
func (s *Service) SendVerification(ctx context.Context, email string) error {
	email = normalizeEmail(email)
	if !validEmail(email) {
		return &ValidationError{Fields: []FieldError{{"email", "must be a valid email address"}}}
	}
	user, err := s.store.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get user: %w", err)
	}
	if user.EmailVerifiedAt != nil {
		return nil
	}
	s.sendToken(ctx, user, purposeVerify)
	return nil
}

// ForgotPassword emails a reset link when the address has an account. It never reveals whether it does.
func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	email = normalizeEmail(email)
	if !validEmail(email) {
		return &ValidationError{Fields: []FieldError{{"email", "must be a valid email address"}}}
	}
	user, err := s.store.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get user: %w", err)
	}
	s.sendToken(ctx, user, purposeReset)
	return nil
}

// VerifyEmail consumes a verification token and marks the address verified.
func (s *Service) VerifyEmail(ctx context.Context, token string) error {
	t, err := s.consume(ctx, token, purposeVerify)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	if err := s.store.MarkUserEmailVerified(ctx, repository.MarkUserEmailVerifiedParams{ID: t.UserID, VerifiedAt: &now}); err != nil {
		return fmt.Errorf("mark verified: %w", err)
	}
	return nil
}

// ResetPassword consumes a reset token, sets the new password and signs the user out everywhere.
func (s *Service) ResetPassword(ctx context.Context, token, password string) error {
	if n := utf8.RuneCountInString(password); n < MinPasswordLen || n > MaxPasswordLen {
		return &ValidationError{Fields: []FieldError{{"password", fmt.Sprintf("must be %d-%d characters", MinPasswordLen, MaxPasswordLen)}}}
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	t, err := s.consume(ctx, token, purposeReset)
	if err != nil {
		return err
	}
	if err := s.store.UpdateUserPassword(ctx, repository.UpdateUserPasswordParams{ID: t.UserID, PasswordHash: hash}); err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	if _, err := s.store.RevokeUserRefreshTokens(ctx, t.UserID); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	// Whoever held the mailbox also proved ownership of the address.
	now := s.now().UTC()
	if err := s.store.MarkUserEmailVerified(ctx, repository.MarkUserEmailVerifiedParams{ID: t.UserID, VerifiedAt: &now}); err != nil {
		return fmt.Errorf("mark verified: %w", err)
	}
	return nil
}

func (s *Service) consume(ctx context.Context, token, purpose string) (repository.EmailToken, error) {
	if token == "" || len(token) > 256 {
		return repository.EmailToken{}, ErrInvalidToken
	}
	t, err := s.store.ConsumeEmailToken(ctx, repository.ConsumeEmailTokenParams{
		TokenHash: hashToken(token), Purpose: purpose, Now: s.now().UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return repository.EmailToken{}, ErrInvalidToken
	}
	if err != nil {
		return repository.EmailToken{}, fmt.Errorf("consume token: %w", err)
	}
	return t, nil
}

// sendToken issues a token and mails the link. Failures are logged, not returned: the caller's
// response must not depend on whether the account exists or the mail server is up.
// The log carries no token, link or address.
func (s *Service) sendToken(ctx context.Context, user repository.User, purpose string) {
	if s.mailer == nil {
		return
	}
	if err := s.issueAndSend(ctx, user, purpose); err != nil {
		s.log.WarnContext(ctx, "email token not sent", slog.String("purpose", purpose), slog.String("user_id", user.ID.String()), slog.String("error", err.Error()))
	}
}

func (s *Service) issueAndSend(ctx context.Context, user repository.User, purpose string) error {
	ttl, page, subject, intro := VerifyEmailTTL, "verify-email", "Verify your petInVet email", "Confirm your email address to finish setting up your petInVet account."
	if purpose == purposeReset {
		ttl, page, subject, intro = ResetPasswordTTL, "reset-password", "Reset your petInVet password", "We received a request to reset your petInVet password."
	}
	now := s.now().UTC()
	if _, err := s.store.InvalidateEmailTokens(ctx, repository.InvalidateEmailTokensParams{UserID: user.ID, Purpose: purpose, Now: now}); err != nil {
		return fmt.Errorf("invalidate: %w", err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("read random: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if _, err := s.store.CreateEmailToken(ctx, repository.CreateEmailTokenParams{
		UserID: user.ID, Purpose: purpose, TokenHash: hashToken(token), ExpiresAt: now.Add(ttl),
	}); err != nil {
		return fmt.Errorf("create token: %w", err)
	}
	link := fmt.Sprintf("%s/%s?token=%s", s.baseURL, page, url.QueryEscape(token))
	body := fmt.Sprintf("%s\n\n%s\n\nThis link works once and expires in %s. If you did not ask for it, ignore this email.\n", intro, link, humanDuration(ttl))
	if err := s.mailer.Send(ctx, mail.Message{To: user.Email, Subject: subject, Body: body}); err != nil {
		return fmt.Errorf("send: %w", err)
	}
	return nil
}

func humanDuration(d time.Duration) string {
	h := int(d.Hours())
	switch {
	case h == 1:
		return "1 hour"
	case h > 1:
		return fmt.Sprintf("%d hours", h)
	default:
		return fmt.Sprintf("%d minutes", int(d.Minutes()))
	}
}
