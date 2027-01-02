package push

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/labajkrystian/pet-in-vet/api/internal/apigen"
	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

const maxRequestBodyBytes = 1 << 20

// Handler serves the /api/v1/push-devices endpoints described in openapi/openapi.yaml.
type Handler struct {
	svc    *Service
	tokens *auth.Tokens
}

// NewHandler returns the HTTP handler. tokens verifies the bearer access tokens.
func NewHandler(svc *Service, tokens *auth.Tokens) *Handler {
	return &Handler{svc: svc, tokens: tokens}
}

// Routes mounts the endpoints. All of them need an access token.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/api/v1/push-devices", func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		r.Post("/", h.register)
		r.Delete("/{deviceId}", h.unregister)
	})
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserID(r.Context())
	if !ok {
		problem.Write(w, problem.New(http.StatusUnauthorized, "The access token is missing, invalid or expired."))
		return
	}
	var body struct {
		Platform string `json:"platform"`
		Token    string `json:"token"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		problem.Write(w, problem.New(http.StatusBadRequest, "The request body is not valid JSON."))
		return
	}
	d, err := h.svc.Register(r.Context(), userID, body.Platform, body.Token)
	if err != nil {
		var ve *ValidationError
		if errors.As(err, &ve) {
			fields := make([]problem.FieldError, len(ve.Fields))
			for i, f := range ve.Fields {
				fields[i] = problem.FieldError{Field: f.Field, Message: f.Message}
			}
			problem.Write(w, problem.Validation(fields...))
			return
		}
		problem.Internal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(apigen.PushDevice{
		Id: d.ID, Platform: apigen.PushDevicePlatform(d.Platform), CreatedAt: d.CreatedAt,
	})
}

func (h *Handler) unregister(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserID(r.Context())
	if !ok {
		problem.Write(w, problem.New(http.StatusUnauthorized, "The access token is missing, invalid or expired."))
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "deviceId"))
	if err != nil {
		problem.NotFound(w, r)
		return
	}
	if err := h.svc.Unregister(r.Context(), userID, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			problem.NotFound(w, r)
			return
		}
		problem.Internal(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
