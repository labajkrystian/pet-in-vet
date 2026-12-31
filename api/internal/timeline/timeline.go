// Package timeline serves a pet's merged history, newest first (BR-21). Today it holds visits; vaccinations,
// weights and documents join it in later tasks. Role checks happen through pets.RequirePet (ADR-009).
package timeline

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/labajkrystian/pet-in-vet/api/internal/apigen"
	"github.com/labajkrystian/pet-in-vet/api/internal/auth"
	"github.com/labajkrystian/pet-in-vet/api/internal/pets"
	"github.com/labajkrystian/pet-in-vet/api/internal/problem"
	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

const (
	defaultLimit = 20
	maxLimit     = 100
	maxQueryLen  = 100
	dateLayout   = "2006-01-02"
	typeVisit    = "visit"
	typeDocument = "document"
	typeWeight   = "weight"

	typeVaccination = "vaccination"
)

// Item is one event on the timeline.
type Item struct {
	ID         uuid.UUID
	Type       string
	OccurredOn time.Time
	Title      string
	Summary    string
	VisitType  string
	// WeightGrams is set for weight items.
	WeightGrams int32
	CreatedBy   uuid.UUID
}

// Cursor is the keyset position after the last item of a page.
type Cursor struct {
	On time.Time
	ID uuid.UUID
}

// Filter narrows the timeline. Types empty means all types. Query is plain text, not a pattern.
type Filter struct {
	Types    []string
	From, To *time.Time
	Query    string
}

func (f Filter) wants(t string) bool {
	if len(f.Types) == 0 {
		return true
	}
	for _, x := range f.Types {
		if x == t {
			return true
		}
	}
	return false
}

// Store reads the timeline sources.
type Store interface {
	Visits(ctx context.Context, petID uuid.UUID, f Filter, after *Cursor, limit int) ([]Item, error)
	Documents(ctx context.Context, petID uuid.UUID, f Filter, after *Cursor, limit int) ([]Item, error)
	Vaccinations(ctx context.Context, petID uuid.UUID, f Filter, after *Cursor, limit int) ([]Item, error)
	Weights(ctx context.Context, petID uuid.UUID, f Filter, after *Cursor, limit int) ([]Item, error)
}

// Service builds timeline pages.
type Service struct{ store Store }

// NewService returns a service on store.
func NewService(store Store) *Service { return &Service{store: store} }

// List returns up to limit items, newest first, and the next cursor (nil on the last page).
func (s *Service) List(ctx context.Context, petID uuid.UUID, f Filter, after *Cursor, limit int) ([]Item, *Cursor, error) {
	var items []Item
	if f.wants(typeVisit) {
		v, err := s.store.Visits(ctx, petID, f, after, limit+1)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, v...)
	}
	if f.wants(typeDocument) {
		d, err := s.store.Documents(ctx, petID, f, after, limit+1)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, d...)
	}
	if f.wants(typeVaccination) {
		v, err := s.store.Vaccinations(ctx, petID, f, after, limit+1)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, v...)
	}
	if f.wants(typeWeight) {
		w, err := s.store.Weights(ctx, petID, f, after, limit+1)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, w...)
	}
	// Each source is already newest first; merge them by date, then id descending (BR-79).
	sort.SliceStable(items, func(i, j int) bool {
		if !items[i].OccurredOn.Equal(items[j].OccurredOn) {
			return items[i].OccurredOn.After(items[j].OccurredOn)
		}
		return items[i].ID.String() > items[j].ID.String()
	})
	var next *Cursor
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = &Cursor{On: last.OccurredOn, ID: last.ID}
	}
	return items, next, nil
}

// PgStore is the PostgreSQL Store.
type PgStore struct{ q *repository.Queries }

// NewPgStore returns a store on pool.
func NewPgStore(pool *pgxpool.Pool) *PgStore { return &PgStore{q: repository.New(pool)} }

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Visits lists the pet's visits that match the filter.
func (s *PgStore) Visits(ctx context.Context, petID uuid.UUID, f Filter, after *Cursor, limit int) ([]Item, error) {
	arg := repository.ListTimelineVisitsParams{PetID: petID, FromOn: f.From, ToOn: f.To, RowLimit: int32(limit)} //nolint:gosec // limit <= 101
	if f.Query != "" {
		arg.Search = pgtype.Text{String: likeEscaper.Replace(f.Query), Valid: true}
	}
	if after != nil {
		arg.AfterOn = &after.On
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListTimelineVisits(ctx, arg)
	if err != nil {
		return nil, fmt.Errorf("timeline: list visits: %w", err)
	}
	out := make([]Item, len(rows))
	for i, r := range rows {
		title := r.Reason
		if title == "" {
			title = r.Type
		}
		out[i] = Item{ID: r.ID, Type: typeVisit, OccurredOn: r.VisitedOn, Title: title, Summary: r.Diagnosis, VisitType: r.Type, CreatedBy: r.CreatedBy}
	}
	return out, nil
}

// Documents lists the pet's documents that match the filter. A document sits on the UTC date it was added.
func (s *PgStore) Documents(ctx context.Context, petID uuid.UUID, f Filter, after *Cursor, limit int) ([]Item, error) {
	arg := repository.ListTimelineDocumentsParams{PetID: petID, FromOn: f.From, ToOn: f.To, RowLimit: int32(limit)} //nolint:gosec // limit <= 101
	if f.Query != "" {
		arg.Search = pgtype.Text{String: likeEscaper.Replace(f.Query), Valid: true}
	}
	if after != nil {
		arg.AfterOn = &after.On
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListTimelineDocuments(ctx, arg)
	if err != nil {
		return nil, fmt.Errorf("timeline: list documents: %w", err)
	}
	out := make([]Item, len(rows))
	for i, r := range rows {
		out[i] = Item{ID: r.ID, Type: typeDocument, OccurredOn: r.OccurredOn, Title: r.Filename, Summary: r.Kind, CreatedBy: r.CreatedBy}
	}
	return out, nil
}

// Vaccinations lists the pet's vaccinations that match the filter (BR-82).
func (s *PgStore) Vaccinations(ctx context.Context, petID uuid.UUID, f Filter, after *Cursor, limit int) ([]Item, error) {
	arg := repository.ListTimelineVaccinationsParams{PetID: petID, FromOn: f.From, ToOn: f.To, RowLimit: int32(limit)} //nolint:gosec // limit <= 101
	if f.Query != "" {
		arg.Search = pgtype.Text{String: likeEscaper.Replace(f.Query), Valid: true}
	}
	if after != nil {
		arg.AfterOn = &after.On
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListTimelineVaccinations(ctx, arg)
	if err != nil {
		return nil, fmt.Errorf("timeline: list vaccinations: %w", err)
	}
	out := make([]Item, len(rows))
	for i, r := range rows {
		summary := ""
		if r.NextDueOn != nil {
			summary = "Next due " + r.NextDueOn.Format(dateLayout)
		}
		out[i] = Item{ID: r.ID, Type: typeVaccination, OccurredOn: r.GivenOn, Title: r.Vaccine, Summary: summary, CreatedBy: r.CreatedBy}
	}
	return out, nil
}

// Weights lists the pet's weight entries that match the filter.
func (s *PgStore) Weights(ctx context.Context, petID uuid.UUID, f Filter, after *Cursor, limit int) ([]Item, error) {
	arg := repository.ListTimelineWeightsParams{PetID: petID, FromOn: f.From, ToOn: f.To, RowLimit: int32(limit)} //nolint:gosec // limit <= 101
	if f.Query != "" {
		arg.Search = pgtype.Text{String: likeEscaper.Replace(f.Query), Valid: true}
	}
	if after != nil {
		arg.AfterOn = &after.On
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListTimelineWeights(ctx, arg)
	if err != nil {
		return nil, fmt.Errorf("timeline: list weights: %w", err)
	}
	out := make([]Item, len(rows))
	for i, r := range rows {
		out[i] = Item{
			ID: r.ID, Type: typeWeight, OccurredOn: r.MeasuredOn, Title: "Weight",
			Summary: strconv.Itoa(int(r.WeightGrams)) + " g", WeightGrams: r.WeightGrams, CreatedBy: r.CreatedBy,
		}
	}
	return out, nil
}

// Handler serves GET /api/v1/pets/{petId}/timeline.
type Handler struct {
	svc    *Service
	authz  pets.Authorizer
	tokens *auth.Tokens
}

// NewHandler returns the HTTP handler.
func NewHandler(svc *Service, authz pets.Authorizer, tokens *auth.Tokens) *Handler {
	return &Handler{svc: svc, authz: authz, tokens: tokens}
}

// Routes mounts the endpoint: any member reads, non-members get 404.
func (h *Handler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(auth.Middleware(h.tokens))
		r.With(pets.RequirePet(h.authz, pets.PermRead)).Get("/api/v1/pets/{petId}/timeline", h.get)
	})
}

func badRequest(w http.ResponseWriter, msg string) {
	problem.Write(w, problem.New(http.StatusBadRequest, msg))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := defaultLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			badRequest(w, "limit must be between 1 and 100.")
			return
		}
		limit = n
	}
	var f Filter
	for _, v := range q["type"] {
		for _, t := range strings.Split(v, ",") {
			if t != typeVisit && t != typeVaccination && t != typeWeight && t != typeDocument {
				badRequest(w, "type must be one of: visit, vaccination, weight, document.")
				return
			}
			f.Types = append(f.Types, t)
		}
	}
	for _, p := range []struct {
		name string
		dst  **time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if v := q.Get(p.name); v != "" {
			d, err := time.Parse(dateLayout, v)
			if err != nil {
				badRequest(w, p.name+" must be a date like 2024-05-17.")
				return
			}
			*p.dst = &d
		}
	}
	if f.From != nil && f.To != nil && f.To.Before(*f.From) {
		badRequest(w, "to cannot be before from.")
		return
	}
	f.Query = strings.TrimSpace(q.Get("q"))
	if utf8.RuneCountInString(f.Query) > maxQueryLen {
		badRequest(w, "q is too long.")
		return
	}
	var after *Cursor
	if v := q.Get("cursor"); v != "" {
		c, ok := decodeCursor(v)
		if !ok {
			badRequest(w, "The cursor is invalid.")
			return
		}
		after = &c
	}
	petID, _ := uuid.Parse(chi.URLParam(r, "petId"))
	items, next, err := h.svc.List(r.Context(), petID, f, after, limit)
	if err != nil {
		problem.Internal(w, r, err)
		return
	}
	out := apigen.TimelineList{Items: make([]apigen.TimelineItem, len(items)), Page: apigen.PageInfo{Limit: int32(limit)}} //nolint:gosec // limit <= 100
	if next != nil {
		c := encodeCursor(*next)
		out.Page.NextCursor = &c
	}
	for i, it := range items {
		a := apigen.TimelineItem{
			Id: it.ID, Type: apigen.TimelineItemType(it.Type), OccurredOn: openapi_types.Date{Time: it.OccurredOn},
			Title: it.Title, CreatedBy: it.CreatedBy,
		}
		if it.Summary != "" {
			s := it.Summary
			a.Summary = &s
		}
		if it.VisitType != "" {
			vt := apigen.VisitType(it.VisitType)
			a.VisitType = &vt
		}
		if it.Type == typeWeight {
			g := it.WeightGrams
			a.WeightGrams = &g
		}
		out.Items[i] = a
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(out)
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
