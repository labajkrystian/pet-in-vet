package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/labajkrystian/pet-in-vet/api/internal/apigen"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

// Cookie and header names (BR-04, BR-39).
const (
	RefreshCookieName   = "refresh_token"
	RefreshCookiePath   = "/api/v1/auth"
	PlatformHeader      = "X-Client-Platform"
	PlatformMobile      = "mobile"
	RefreshTokenHeader  = "X-Refresh-Token"
	maxRequestBodyBytes = 1 << 20
)

// Handler serves the /api/v1/auth endpoints described in openapi/openapi.yaml.
type Handler struct {
	svc          *Service
	cookieSecure bool
	prot         *Protection // nil disables rate limiting and lockout
}

// NewHandler returns the HTTP handler. cookieSecure sets the Secure flag on the refresh cookie.
func NewHandler(svc *Service, cookieSecure bool, opts ...HandlerOption) *Handler {
	h := &Handler{svc: svc, cookieSecure: cookieSecure}
	for _, o := range opts {
		o(h)
	}
	return h
}

// Routes mounts the auth endpoints under /api/v1/auth.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/api/v1/auth", func(r chi.Router) {
		r.Use(h.ipMiddleware)
		r.Post("/register", h.register)
		r.Post("/login", h.login)
		r.Post("/refresh", h.refresh)
		r.Post("/logout", h.logout)
		r.Post("/verify-email", h.verifyEmail)
		r.Post("/resend-verification", h.resendVerification)
		r.Post("/forgot-password", h.forgotPassword)
		r.Post("/reset-password", h.resetPassword)
	})
}

type tokenBody struct {
	Token string `json:"token"`
}

type emailBody struct {
	Email string `json:"email"`
}

type resetBody struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

func (h *Handler) verifyEmail(w http.ResponseWriter, r *http.Request) {
	var body tokenBody
	if !decode(w, r, &body) {
		return
	}
	if err := h.svc.VerifyEmail(r.Context(), body.Token); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) resendVerification(w http.ResponseWriter, r *http.Request) {
	var body emailBody
	if !decode(w, r, &body) {
		return
	}
	if err := h.svc.SendVerification(r.Context(), body.Email); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var body emailBody
	if !decode(w, r, &body) {
		return
	}
	if err := h.svc.ForgotPassword(r.Context(), body.Email); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) resetPassword(w http.ResponseWriter, r *http.Request) {
	var body resetBody
	if !decode(w, r, &body) {
		return
	}
	if err := h.svc.ResetPassword(r.Context(), body.Token, body.Password); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Request bodies use plain strings so every input problem is reported as a 422 by the service.
type registerBody struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
}

type loginBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var body registerBody
	if !decode(w, r, &body) {
		return
	}
	if !h.allowEmail(w, body.Email) {
		return
	}
	sess, err := h.svc.Register(r.Context(), body.Email, body.Password, body.DisplayName)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.writeSession(w, r, http.StatusCreated, sess)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var body loginBody
	if !decode(w, r, &body) {
		return
	}
	if !h.allowEmail(w, body.Email) {
		return
	}
	key := normalizeEmail(body.Email)
	if h.prot != nil {
		if locked, wait := h.prot.lockout.Locked(key); locked {
			tooMany(w, wait)
			return
		}
	}
	sess, err := h.svc.Login(r.Context(), body.Email, body.Password)
	if err != nil {
		if h.prot != nil && errors.Is(err, ErrInvalidCredentials) {
			h.prot.lockout.Fail(key)
		}
		h.fail(w, r, err)
		return
	}
	if h.prot != nil {
		h.prot.lockout.Reset(key)
	}
	h.writeSession(w, r, http.StatusOK, sess)
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	sess, err := h.svc.Refresh(r.Context(), presentedRefreshToken(r))
	if err != nil {
		if errors.Is(err, ErrInvalidRefreshToken) {
			h.clearCookie(w) // the cookie is useless now
		}
		h.fail(w, r, err)
		return
	}
	h.writeSession(w, r, http.StatusOK, sess)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	err := h.svc.Logout(r.Context(), presentedRefreshToken(r))
	h.clearCookie(w)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// presentedRefreshToken returns the refresh token from the cookie (web) or the header (mobile); the cookie wins.
func presentedRefreshToken(r *http.Request) string {
	if c, err := r.Cookie(RefreshCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	return strings.TrimSpace(r.Header.Get(RefreshTokenHeader))
}

func isMobile(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get(PlatformHeader)), PlatformMobile)
}

func (h *Handler) writeSession(w http.ResponseWriter, r *http.Request, status int, sess Session) {
	out := apigen.AuthSession{
		AccessToken: sess.AccessToken,
		ExpiresIn:   int32(sess.ExpiresIn.Seconds()),
		User: apigen.User{
			Id:          sess.User.ID,
			Email:       openapi_types.Email(sess.User.Email),
			DisplayName: sess.User.DisplayName,
		},
	}
	if isMobile(r) {
		out.RefreshToken = &sess.RefreshToken
	} else {
		http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure is configurable (BR-46); HttpOnly and SameSite=Strict are set
			Name:     RefreshCookieName,
			Value:    sess.RefreshToken,
			Path:     RefreshCookiePath,
			MaxAge:   int(RefreshTokenTTL.Seconds()),
			HttpOnly: true,
			Secure:   h.cookieSecure,
			SameSite: http.SameSiteStrictMode,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out) //nolint:gosec // the access token is the intended response body
}

func (h *Handler) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure is configurable (BR-46); HttpOnly and SameSite=Strict are set
		Name:     RefreshCookieName,
		Path:     RefreshCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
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
	case errors.Is(err, ErrEmailTaken):
		problem.Write(w, problem.New(http.StatusConflict, "An account with this email already exists."))
	case errors.Is(err, ErrInvalidCredentials):
		problem.Write(w, problem.New(http.StatusUnauthorized, "Email or password is incorrect."))
	case errors.Is(err, ErrInvalidRefreshToken):
		problem.Write(w, problem.New(http.StatusUnauthorized, "The refresh token is invalid, expired or already used."))
	case errors.Is(err, ErrInvalidToken):
		problem.Write(w, problem.New(http.StatusBadRequest, "The link is invalid, expired or already used."))
	default:
		problem.Internal(w, r, err)
	}
}

// decode reads a JSON body of at most 1 MiB. It writes a 400 problem and returns false on failure.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		problem.Write(w, problem.New(http.StatusBadRequest, "The request body is not valid JSON."))
		return false
	}
	return true
}
