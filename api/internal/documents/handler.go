package documents

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/labajkrystian/pet-in-vet/api/internal/apigen"
	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

const (
	maxRequestBodyBytes = 1 << 20
	defaultLimit        = 20
	maxLimit            = 100
)

// Handler serves the /api/v1/pets/{petId}/documents endpoints described in openapi/openapi.yaml.
type Handler struct {
	svc    *Service
	authz  pets.Authorizer
	tokens *auth.Tokens
}

// NewHandler returns the HTTP handler. authz is the pet role check (ADR-009).
func NewHandler(svc *Service, authz pets.Authorizer, tokens *auth.Tokens) *Handler {
	return &Handler{svc: svc, authz: authz, tokens: tokens}
}

// Routes mounts the endpoints: any member reads, owners and editors write, non-members get 404.
func (h *Handler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		read := pets.RequirePet(h.authz, pets.PermRead)
		write := pets.RequirePet(h.authz, pets.PermWrite)
		const base = "/api/v1/pets/{petId}/documents"
		r.With(write).Post(base+"/upload-url", h.uploadURL)
		r.With(write).Post(base, h.confirm)
		r.With(read).Get(base, h.list)
		r.With(read).Get(base+"/{documentId}/download-url", h.downloadURL)
	})
}

func petParam(r *http.Request) uuid.UUID {
	id, _ := uuid.Parse(chi.URLParam(r, "petId"))
	return id
}

func (h *Handler) uploadURL(w http.ResponseWriter, r *http.Request) {
	var b apigen.DocumentUploadRequest
	if !decode(w, r, &b) {
		return
	}
	id, signed, err := h.svc.UploadURL(petParam(r), Upload{Filename: b.Filename, ContentType: b.ContentType, SizeBytes: b.SizeBytes})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.DocumentUploadUrl{DocumentId: id, UploadUrl: signed.URL, Headers: signed.Headers, ExpiresAt: signed.ExpiresAt})
}

func (h *Handler) confirm(w http.ResponseWriter, r *http.Request) {
	var b apigen.DocumentConfirm
	if !decode(w, r, &b) {
		return
	}
	userID, _ := auth.UserID(r.Context())
	d, err := h.svc.Confirm(r.Context(), userID, petParam(r), Confirm{
		DocumentID: b.DocumentId, Kind: string(b.Kind), VisitID: b.VisitId,
		Upload: Upload{Filename: b.Filename, ContentType: b.ContentType, SizeBytes: b.SizeBytes},
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAPI(d))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := defaultLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			problem.Write(w, problem.New(http.StatusBadRequest, "limit must be between 1 and 100."))
			return
		}
		limit = n
	}
	var after *Cursor
	if v := q.Get("cursor"); v != "" {
		c, ok := decodeCursor(v)
		if !ok {
			problem.Write(w, problem.New(http.StatusBadRequest, "The cursor is invalid."))
			return
		}
		after = &c
	}
	items, next, err := h.svc.List(r.Context(), petParam(r), after, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := apigen.DocumentList{Items: make([]apigen.Document, len(items)), Page: apigen.PageInfo{Limit: int32(limit)}} //nolint:gosec // limit <= 100
	if next != nil {
		c := encodeCursor(*next)
		out.Page.NextCursor = &c
	}
	for i, d := range items {
		out.Items[i] = toAPI(d)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) downloadURL(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "documentId"))
	if err != nil {
		problem.NotFound(w, r)
		return
	}
	signed, err := h.svc.DownloadURL(r.Context(), petParam(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.DocumentDownloadUrl{Url: signed.URL, ExpiresAt: signed.ExpiresAt})
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		fields := make([]problem.FieldError, len(verr.Fields))
		for i, f := range verr.Fields {
			fields[i] = problem.FieldError{Field: f.Field, Message: f.Message}
		}
		problem.Write(w, problem.Validation(fields...))
	case errors.Is(err, ErrNotFound):
		problem.NotFound(w, r)
	case errors.Is(err, ErrConflict):
		problem.Write(w, problem.New(http.StatusConflict, "This document was already confirmed."))
	default:
		problem.Internal(w, r, err)
	}
}

func toAPI(d Document) apigen.Document {
	return apigen.Document{
		Id: d.ID, PetId: d.PetID, VisitId: d.VisitID, Kind: apigen.DocumentKind(d.Kind), Filename: d.Filename,
		ContentType: d.ContentType, SizeBytes: d.SizeBytes, CreatedBy: d.CreatedBy, UpdatedBy: d.UpdatedBy,
		CreatedAt: d.CreatedAt.UTC(), UpdatedAt: d.UpdatedAt.UTC(),
	}
}

func encodeCursor(c Cursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.T.UTC().Format(time.RFC3339Nano) + "|" + c.ID.String()))
}

func decodeCursor(s string) (Cursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, false
	}
	ts, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return Cursor{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return Cursor{}, false
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return Cursor{}, false
	}
	return Cursor{T: t, ID: u}, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		problem.Write(w, problem.New(http.StatusBadRequest, "The request body is not valid JSON."))
		return false
	}
	return true
}
