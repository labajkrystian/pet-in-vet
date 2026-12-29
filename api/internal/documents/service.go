// Package documents handles PDFs and photos attached to a pet or a visit (BR-22 to BR-24). The API only signs URLs
// and stores metadata: bytes go straight to object storage (ADR-005). Role checks happen through pets.RequirePet.
package documents

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/labajkrystian/pet-in-vet/api/internal/storage"
)

const (
	// MaxSize is the largest allowed file, 20 MB (BR-22).
	MaxSize = 20 << 20
	// DownloadTTL is how long a download URL works (BR-23).
	DownloadTTL = 5 * time.Minute
	// UploadTTL is how long an upload URL works.
	UploadTTL   = 15 * time.Minute
	maxFilename = 255
)

// AllowedTypes are the accepted MIME types: PDF and images (BR-22).
var AllowedTypes = map[string]bool{
	"application/pdf": true, "image/jpeg": true, "image/png": true, "image/webp": true,
	"image/gif": true, "image/heic": true, "image/heif": true,
}

var kinds = map[string]bool{"invoice": true, "lab": true, "imaging": true, "other": true}

// Errors the handler maps to HTTP statuses.
var (
	ErrNotFound = errors.New("documents: not found")
	ErrConflict = errors.New("documents: already confirmed")
)

// FieldError describes one invalid input field.
type FieldError struct{ Field, Message string }

// ValidationError lists the invalid fields of a request.
type ValidationError struct{ Fields []FieldError }

func (e *ValidationError) Error() string { return "documents: invalid input" }

// Document is a stored document's metadata.
type Document struct {
	ID          uuid.UUID
	PetID       uuid.UUID
	VisitID     *uuid.UUID
	Kind        string
	Filename    string
	ContentType string
	SizeBytes   int64
	StorageKey  string
	CreatedBy   uuid.UUID
	UpdatedBy   uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Cursor is the keyset position after the last document of a page.
type Cursor struct {
	T  time.Time
	ID uuid.UUID
}

// Store persists document metadata.
type Store interface {
	Create(ctx context.Context, d Document) (Document, error) // ErrConflict when the ID or key exists
	Get(ctx context.Context, petID, id uuid.UUID) (Document, error)
	List(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Document, error)
	VisitInPet(ctx context.Context, petID, visitID uuid.UUID) (bool, error)
}

// Upload is what the client sends to ask for an upload URL.
type Upload struct {
	Filename    string
	ContentType string
	SizeBytes   int64
}

// Confirm is what the client sends after uploading.
type Confirm struct {
	DocumentID uuid.UUID
	Upload
	Kind    string
	VisitID *uuid.UUID
}

// Service implements the document flow.
type Service struct {
	store   Store
	storage storage.Storage
}

// NewService returns a service.
func NewService(store Store, st storage.Storage) *Service { return &Service{store: store, storage: st} }

func key(petID, id uuid.UUID) string { return fmt.Sprintf("pets/%s/documents/%s", petID, id) }

// baseType lower-cases a MIME type and drops its parameters.
func baseType(s string) string {
	t, _, err := mime.ParseMediaType(s)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(s))
	}
	return t
}

func (u *Upload) validate() []FieldError {
	var errs []FieldError
	u.Filename = strings.TrimSpace(u.Filename)
	if u.Filename == "" || utf8.RuneCountInString(u.Filename) > maxFilename {
		errs = append(errs, FieldError{"filename", "is required, at most 255 characters"})
	}
	u.ContentType = baseType(u.ContentType)
	if !AllowedTypes[u.ContentType] {
		errs = append(errs, FieldError{"contentType", "must be a PDF or an image (jpeg, png, webp, gif, heic, heif)"})
	}
	if u.SizeBytes < 1 || u.SizeBytes > MaxSize {
		errs = append(errs, FieldError{"sizeBytes", "must be between 1 byte and 20 MB"})
	}
	return errs
}

// UploadURL signs an upload for a new document ID. Nothing is stored yet.
func (s *Service) UploadURL(petID uuid.UUID, u Upload) (uuid.UUID, storage.Signed, error) {
	if errs := u.validate(); len(errs) > 0 {
		return uuid.Nil, storage.Signed{}, &ValidationError{Fields: errs}
	}
	id := uuid.New()
	return id, s.storage.PresignUpload(key(petID, id), u.ContentType, u.SizeBytes, UploadTTL), nil
}

// Confirm checks the uploaded object and stores the metadata.
func (s *Service) Confirm(ctx context.Context, userID, petID uuid.UUID, c Confirm) (Document, error) {
	errs := c.Upload.validate()
	if !kinds[c.Kind] {
		errs = append(errs, FieldError{"kind", "must be invoice, lab, imaging or other"})
	}
	if c.VisitID != nil {
		ok, err := s.store.VisitInPet(ctx, petID, *c.VisitID)
		if err != nil {
			return Document{}, err
		}
		if !ok {
			errs = append(errs, FieldError{"visitId", "must be a visit of this pet"})
		}
	}
	if len(errs) > 0 {
		return Document{}, &ValidationError{Fields: errs}
	}
	k := key(petID, c.DocumentID)
	obj, err := s.storage.Head(ctx, k)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return Document{}, &ValidationError{Fields: []FieldError{{"documentId", "no uploaded file found; upload it first"}}}
	case err != nil:
		return Document{}, err
	}
	if obj.Size != c.SizeBytes || baseType(obj.ContentType) != c.ContentType {
		return Document{}, &ValidationError{Fields: []FieldError{{"sizeBytes", "the uploaded file does not match the announced size and type"}}}
	}
	return s.store.Create(ctx, Document{
		ID: c.DocumentID, PetID: petID, VisitID: c.VisitID, Kind: c.Kind, Filename: c.Filename,
		ContentType: c.ContentType, SizeBytes: c.SizeBytes, StorageKey: k, CreatedBy: userID, UpdatedBy: userID,
	})
}

// DownloadURL signs a 5 minute download of the document.
func (s *Service) DownloadURL(ctx context.Context, petID, id uuid.UUID) (storage.Signed, error) {
	d, err := s.store.Get(ctx, petID, id)
	if err != nil {
		return storage.Signed{}, err
	}
	return s.storage.PresignDownload(d.StorageKey, DownloadTTL), nil
}

// List returns the pet's documents, newest first, and the next cursor (nil on the last page).
func (s *Service) List(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Document, *Cursor, error) {
	items, err := s.store.List(ctx, petID, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *Cursor
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = &Cursor{T: last.CreatedAt, ID: last.ID}
	}
	return items, next, nil
}
