// Package problem writes RFC 9457 problem details. Every error response of the API goes through it.
package problem

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// ContentType is the media type of problem detail responses (RFC 9457 section 3).
const ContentType = "application/problem+json"

// FieldError describes one invalid input field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Problem is an RFC 9457 problem details object.
type Problem struct {
	Type   string       `json:"type"`
	Title  string       `json:"title"`
	Status int          `json:"status"`
	Detail string       `json:"detail,omitempty"`
	Errors []FieldError `json:"errors,omitempty"`
}

// New builds a problem for status with the standard title and "about:blank" type
// (RFC 9457 section 4.2.1). detail is shown to the client, so it must be safe to expose.
func New(status int, detail string) Problem {
	title := http.StatusText(status)
	if title == "" {
		title = "Error"
	}
	return Problem{Type: "about:blank", Title: title, Status: status, Detail: detail}
}

// Validation builds a 422 problem listing invalid fields.
func Validation(errs ...FieldError) Problem {
	p := New(http.StatusUnprocessableEntity, "The request has invalid fields.")
	p.Errors = errs
	return p
}

// Write sends p as application/problem+json.
func Write(w http.ResponseWriter, p Problem) {
	if p.Status < 400 || p.Status > 599 {
		p = New(http.StatusInternalServerError, "")
	}
	w.Header().Set("Content-Type", ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// Internal logs err and sends a generic 500. The error text never reaches the client.
func Internal(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "internal error",
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.Any("error", err),
	)
	Write(w, New(http.StatusInternalServerError, "An unexpected error occurred."))
}

// NotFound sends a 404 problem. Also used for pets the caller is not a member of.
func NotFound(w http.ResponseWriter, _ *http.Request) {
	Write(w, New(http.StatusNotFound, "The requested resource was not found."))
}

// MethodNotAllowed sends a 405 problem.
func MethodNotAllowed(w http.ResponseWriter, _ *http.Request) {
	Write(w, New(http.StatusMethodNotAllowed, "The method is not allowed for this resource."))
}
