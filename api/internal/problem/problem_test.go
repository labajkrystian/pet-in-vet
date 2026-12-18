package problem_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
)

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body
}

func TestNew(t *testing.T) {
	tests := []struct {
		name   string
		status int
		detail string
		want   problem.Problem
	}{
		{"not found", http.StatusNotFound, "gone", problem.Problem{Type: "about:blank", Title: "Not Found", Status: 404, Detail: "gone"}},
		{"conflict without detail", http.StatusConflict, "", problem.Problem{Type: "about:blank", Title: "Conflict", Status: 409}},
		{"unknown status gets a generic title", 599, "x", problem.Problem{Type: "about:blank", Title: "Error", Status: 599, Detail: "x"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, problem.New(tc.status, tc.detail))
		})
	}
}

func TestWrite(t *testing.T) {
	rec := httptest.NewRecorder()
	problem.Write(rec, problem.New(http.StatusBadRequest, "bad input"))

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
	assert.Equal(t, map[string]any{
		"type":   "about:blank",
		"title":  "Bad Request",
		"status": float64(400),
		"detail": "bad input",
	}, decode(t, rec), "empty errors must be omitted")
}

func TestWriteRejectsNonErrorStatus(t *testing.T) {
	for _, status := range []int{0, 200, 302, 600} {
		rec := httptest.NewRecorder()
		problem.Write(rec, problem.Problem{Type: "about:blank", Title: "OK", Status: status})
		assert.Equal(t, http.StatusInternalServerError, rec.Code, "status %d", status)
		assert.Equal(t, float64(500), decode(t, rec)["status"])
	}
}

func TestValidation(t *testing.T) {
	rec := httptest.NewRecorder()
	problem.Write(rec, problem.Validation(
		problem.FieldError{Field: "name", Message: "is required"},
		problem.FieldError{Field: "weightGrams", Message: "must be positive"},
	))

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	body := decode(t, rec)
	assert.Equal(t, "Unprocessable Entity", body["title"])
	assert.Equal(t, []any{
		map[string]any{"field": "name", "message": "is required"},
		map[string]any{"field": "weightGrams", "message": "must be positive"},
	}, body["errors"])
}

func TestInternalDoesNotLeakError(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/pets", nil)
	problem.Internal(rec, req, errors.New("pq: password authentication failed for user secret"))

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "password")
	assert.NotContains(t, rec.Body.String(), "secret")
	body := decode(t, rec)
	assert.Equal(t, "Internal Server Error", body["title"])
	assert.Equal(t, "An unexpected error occurred.", body["detail"])
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	rec := httptest.NewRecorder()
	problem.NotFound(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))

	rec = httptest.NewRecorder()
	problem.MethodNotAllowed(rec, req)
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
}
