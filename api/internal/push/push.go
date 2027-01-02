// Package push registers the devices of a user and sends push notifications to them through FCM (Android)
// and APNs (iOS) (BR-29). Device tokens that the providers report as invalid are deleted.
package push

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Platforms of a registered device.
const (
	PlatformIOS     = "ios"
	PlatformAndroid = "android"
)

// MaxTokenLen is the longest accepted device token.
const MaxTokenLen = 4096

var (
	// ErrNotFound means the device does not exist or belongs to another user.
	ErrNotFound = errors.New("push: device not found")
	// ErrInvalidToken is returned by a Sender when the provider says the device token is no longer valid
	// (unregistered, malformed or for another app). The device is then removed.
	ErrInvalidToken = errors.New("push: invalid device token")
	// ErrNotConfigured is returned by a Sender that has no credentials for the device's platform.
	ErrNotConfigured = errors.New("push: platform not configured")
)

// FieldError describes one invalid input field.
type FieldError struct{ Field, Message string }

// ValidationError lists the invalid fields of a request.
type ValidationError struct{ Fields []FieldError }

func (e *ValidationError) Error() string { return "push: invalid input" }

// Device is a registered push device.
type Device struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Platform  string
	Token     string
	CreatedAt time.Time
}

// Message is what is pushed. It must not carry more than the reminder text (BR-31).
type Message struct {
	Title string
	Body  string
	// PetID, when set, is sent as the "petId" data field so the app opens that pet on tap.
	PetID string
}

// Sender delivers one message to one device.
type Sender interface {
	// Send returns ErrInvalidToken when the provider rejects the token for good,
	// ErrNotConfigured when the device's platform has no credentials, or another error for a transient failure.
	Send(ctx context.Context, d Device, m Message) error
}

// Store is what the Service needs from the database.
type Store interface {
	Upsert(ctx context.Context, userID uuid.UUID, platform, token string) (Device, error)
	DeleteForUser(ctx context.Context, userID, id uuid.UUID) error
	ListByUser(ctx context.Context, userID uuid.UUID) ([]Device, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// Service registers devices and sends pushes.
type Service struct {
	store  Store
	sender Sender
	log    *slog.Logger
}

// NewService builds a Service. sender may be nil (the API server only registers devices).
func NewService(store Store, sender Sender, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{store: store, sender: sender, log: log}
}

// Register stores the token for the caller. Registering an existing token moves it to the caller.
func (s *Service) Register(ctx context.Context, userID uuid.UUID, platform, token string) (Device, error) {
	token = strings.TrimSpace(token)
	var errs []FieldError
	if platform != PlatformIOS && platform != PlatformAndroid {
		errs = append(errs, FieldError{"platform", "must be ios or android"})
	}
	switch {
	case token == "":
		errs = append(errs, FieldError{"token", "is required"})
	case len(token) > MaxTokenLen:
		errs = append(errs, FieldError{"token", fmt.Sprintf("must be at most %d characters", MaxTokenLen)})
	}
	if len(errs) > 0 {
		return Device{}, &ValidationError{Fields: errs}
	}
	return s.store.Upsert(ctx, userID, platform, token)
}

// Unregister removes one of the caller's devices.
func (s *Service) Unregister(ctx context.Context, userID, id uuid.UUID) error {
	return s.store.DeleteForUser(ctx, userID, id)
}

// NotifyText adapts Notify to the reminders.Notifier interface.
func (s *Service) NotifyText(ctx context.Context, userID, petID uuid.UUID, title, body string) error {
	return s.Notify(ctx, userID, Message{Title: title, Body: body, PetID: petID.String()})
}

// Notify pushes m to every device of the user. Devices whose token the provider reports invalid are deleted
// (BR-29). A failure on one device does not stop the others; the returned error joins the transient failures.
// Logs carry only device IDs, never tokens or message text (BR-31).
func (s *Service) Notify(ctx context.Context, userID uuid.UUID, m Message) error {
	if s.sender == nil {
		return nil
	}
	devices, err := s.store.ListByUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("push: list devices: %w", err)
	}
	var errs []error
	for _, d := range devices {
		err := s.sender.Send(ctx, d, m)
		switch {
		case err == nil:
		case errors.Is(err, ErrInvalidToken):
			if derr := s.store.Delete(context.WithoutCancel(ctx), d.ID); derr != nil {
				errs = append(errs, fmt.Errorf("push: delete invalid device: %w", derr))
				continue
			}
			s.log.Info("removed invalid push device", slog.String("device_id", d.ID.String()), slog.String("platform", d.Platform))
		case errors.Is(err, ErrNotConfigured):
			s.log.Debug("push skipped: platform not configured", slog.String("platform", d.Platform))
		default:
			s.log.Warn("push failed", slog.String("device_id", d.ID.String()), slog.String("platform", d.Platform))
			errs = append(errs, fmt.Errorf("push: send to device %s: %w", d.ID, err))
		}
	}
	return errors.Join(errs...)
}
