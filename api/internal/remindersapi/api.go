// Package remindersapi serves the reminders HTTP API: list, dismiss and snooze.
package remindersapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/labajkrystian/pet-in-vet/api/internal/apigen"
	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

// The reminders API (BR-27, BR-28): each user lists, dismisses and snoozes their own reminders.

const (
	defaultLimit = 20
	maxLimit     = 100
	dateLayout   = "2006-01-02"
)

// ErrNotFound means the reminder is not the caller's (or does not exist).
var ErrNotFound = errors.New("reminders: not found")

// Reminder is a reminder as the API shows it.
type Reminder struct {
	ID           uuid.UUID
	PetID        uuid.UUID
	PetName      string
	Kind         string
	DueOn        time.Time
	Title        string
	Dismissed    bool
	SnoozedUntil *time.Time
	CreatedAt    time.Time
}

// Cursor is the keyset position of a list page.
type Cursor struct {
	On time.Time
	ID uuid.UUID
}

// Change is a requested dismiss or snooze. Snooze with a nil Until clears the snooze.
type Change struct {
	Dismiss bool
	Snooze  bool
	Until   *time.Time
}

// APIStore is what the API service needs from the database.
type APIStore interface {
	List(ctx context.Context, userID uuid.UUID, after *Cursor, limit int) ([]Reminder, error)
	Update(ctx context.Context, userID, id uuid.UUID, c Change) (Reminder, error)
}

// APIService lists and changes the caller's reminders.
type APIService struct {
	store APIStore
	now   func() time.Time
}

// NewAPIService builds the service.
func NewAPIService(store APIStore) *APIService { return &APIService{store: store, now: time.Now} }

// List returns one page and the cursor of the next page, if any.
func (s *APIService) List(ctx context.Context, userID uuid.UUID, after *Cursor, limit int) ([]Reminder, *Cursor, error) {
	rows, err := s.store.List(ctx, userID, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		next = &Cursor{On: rows[limit-1].DueOn, ID: rows[limit-1].ID}
	}
	return rows, next, nil
}

// Update dismisses or snoozes. A snooze must end in the future.
func (s *APIService) Update(ctx context.Context, userID, id uuid.UUID, c Change) (Reminder, error) {
	if c.Snooze && c.Until != nil && !c.Until.After(s.now()) {
		return Reminder{}, &validationError{field: "snoozedUntil", msg: "must be in the future"}
	}
	return s.store.Update(ctx, userID, id, c)
}

type validationError struct{ field, msg string }

func (e *validationError) Error() string { return "reminders: invalid " + e.field }

// PgAPIStore is the PostgreSQL APIStore.
type PgAPIStore struct{ q *repository.Queries }

// NewPgAPIStore builds the store.
func NewPgAPIStore(pool *pgxpool.Pool) *PgAPIStore { return &PgAPIStore{q: repository.New(pool)} }

// List lists the user's active reminders.
func (s *PgAPIStore) List(ctx context.Context, userID uuid.UUID, after *Cursor, limit int) ([]Reminder, error) {
	arg := repository.ListRemindersForUserParams{UserID: userID, RowLimit: int32(limit)} //nolint:gosec // capped by the handler
	if after != nil {
		arg.AfterDueOn = &after.On
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListRemindersForUser(ctx, arg)
	if err != nil {
		return nil, err
	}
	out := make([]Reminder, len(rows))
	for i, r := range rows {
		out[i] = Reminder{ID: r.ID, PetID: r.PetID, PetName: r.PetName, Kind: r.Kind, DueOn: r.DueOn, Title: r.Title,
			Dismissed: r.DismissedAt != nil, SnoozedUntil: r.SnoozedUntil, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

// Update applies the change to the user's own reminder.
func (s *PgAPIStore) Update(ctx context.Context, userID, id uuid.UUID, c Change) (Reminder, error) {
	r, err := s.q.UpdateReminderForUser(ctx, repository.UpdateReminderForUserParams{
		ID: id, UserID: userID, SetDismissed: c.Dismiss, SetSnooze: c.Snooze, SnoozedUntil: c.Until,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Reminder{}, ErrNotFound
	}
	if err != nil {
		return Reminder{}, err
	}
	return Reminder{ID: r.ID, PetID: r.PetID, PetName: r.PetName, Kind: r.Kind, DueOn: r.DueOn, Title: r.Title,
		Dismissed: r.DismissedAt != nil, SnoozedUntil: r.SnoozedUntil, CreatedAt: r.CreatedAt}, nil
}

// Handler serves /api/v1/reminders.
type Handler struct {
	svc    *APIService
	tokens *auth.Tokens
}

// NewHandler returns the HTTP handler.
func NewHandler(svc *APIService, tokens *auth.Tokens) *Handler {
	return &Handler{svc: svc, tokens: tokens}
}

// Routes mounts the endpoints; both need an access token.
func (h *Handler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		r.Get("/api/v1/reminders", h.list)
		r.Patch("/api/v1/reminders/{reminderId}", h.update)
	})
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
	userID, _ := auth.UserID(r.Context())
	items, next, err := h.svc.List(r.Context(), userID, after, limit)
	if err != nil {
		problem.Internal(w, r, err)
		return
	}
	out := apigen.ReminderList{Items: make([]apigen.Reminder, len(items)), Page: apigen.PageInfo{Limit: int32(limit)}} //nolint:gosec // limit <= 100
	if next != nil {
		c := encodeCursor(*next)
		out.Page.NextCursor = &c
	}
	for i, it := range items {
		out.Items[i] = toAPI(it)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "reminderId"))
	if err != nil {
		problem.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		problem.Write(w, problem.New(http.StatusBadRequest, "The request body is not valid JSON."))
		return
	}
	dis, hasDis := raw["dismissed"]
	snz, hasSnz := raw["snoozedUntil"]
	if hasDis == hasSnz {
		problem.Write(w, problem.Validation(problem.FieldError{Field: "dismissed", Message: "send exactly one of dismissed and snoozedUntil"}))
		return
	}
	var c Change
	if hasDis {
		var b bool
		if json.Unmarshal(dis, &b) != nil || !b {
			problem.Write(w, problem.Validation(problem.FieldError{Field: "dismissed", Message: "must be true"}))
			return
		}
		c.Dismiss = true
	} else {
		var t *time.Time
		if json.Unmarshal(snz, &t) != nil {
			problem.Write(w, problem.Validation(problem.FieldError{Field: "snoozedUntil", Message: "must be a date-time or null"}))
			return
		}
		c.Snooze, c.Until = true, t
	}
	userID, _ := auth.UserID(r.Context())
	rem, err := h.svc.Update(r.Context(), userID, id, c)
	var verr *validationError
	switch {
	case errors.As(err, &verr):
		problem.Write(w, problem.Validation(problem.FieldError{Field: verr.field, Message: verr.msg}))
	case errors.Is(err, ErrNotFound):
		problem.NotFound(w, r)
	case err != nil:
		problem.Internal(w, r, err)
	default:
		writeJSON(w, http.StatusOK, toAPI(rem))
	}
}

func toAPI(r Reminder) apigen.Reminder {
	return apigen.Reminder{
		Id: r.ID, PetId: r.PetID, PetName: r.PetName, Kind: apigen.ReminderKind(r.Kind),
		DueOn: openapi_types.Date{Time: r.DueOn}, Title: r.Title, Dismissed: r.Dismissed,
		SnoozedUntil: r.SnoozedUntil, CreatedAt: r.CreatedAt.UTC(),
	}
}

func encodeCursor(c Cursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.On.Format(dateLayout) + "|" + c.ID.String()))
}

func decodeCursor(s string) (Cursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, false
	}
	ds, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return Cursor{}, false
	}
	d, err := time.Parse(dateLayout, ds)
	if err != nil {
		return Cursor{}, false
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return Cursor{}, false
	}
	return Cursor{On: d, ID: u}, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
