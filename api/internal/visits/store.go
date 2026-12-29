package visits

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/labajkrystian/pet-in-vet/api/internal/repository"
)

// PgStore is the PostgreSQL implementation of Store.
type PgStore struct{ q *repository.Queries }

// NewPgStore returns a store on pool.
func NewPgStore(pool *pgxpool.Pool) *PgStore { return &PgStore{q: repository.New(pool)} }

var _ Store = (*PgStore)(nil)

func mapErr(op string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("visits: %s: %w", op, err)
}

func visitFromRow(v repository.Visit) Visit {
	out := Visit{
		ID: v.ID, PetID: v.PetID, VisitedOn: v.VisitedOn, ClinicID: v.ClinicID, VetID: v.VetID, Reason: v.Reason,
		Type: v.Type, Diagnosis: v.Diagnosis, Notes: v.Notes, FollowUpOn: v.FollowUpOn,
		CreatedBy: v.CreatedBy, UpdatedBy: v.UpdatedBy, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.CostMinor.Valid {
		m := v.CostMinor.Int64
		out.CostMinor = &m
	}
	if v.CostCurrency.Valid {
		c := v.CostCurrency.String
		out.CostCurrency = &c
	}
	return out
}

func treatmentFromRow(t repository.Treatment) Treatment {
	return Treatment{
		ID: t.ID, VisitID: t.VisitID, Medication: t.Medication, Dosage: t.Dosage, Frequency: t.Frequency,
		StartOn: t.StartOn, EndOn: t.EndOn, Instructions: t.Instructions,
		CreatedBy: t.CreatedBy, UpdatedBy: t.UpdatedBy, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

func cost(f VisitFields) (pgtype.Int8, pgtype.Text) {
	var m pgtype.Int8
	var c pgtype.Text
	if f.CostMinor != nil {
		m = pgtype.Int8{Int64: *f.CostMinor, Valid: true}
	}
	if f.CostCurrency != nil {
		c = pgtype.Text{String: *f.CostCurrency, Valid: true}
	}
	return m, c
}

// CreateVisit inserts a visit.
func (s *PgStore) CreateVisit(ctx context.Context, userID, petID uuid.UUID, f VisitFields) (Visit, error) {
	m, c := cost(f)
	row, err := s.q.InsertVisit(ctx, repository.InsertVisitParams{
		PetID: petID, VisitedOn: f.VisitedOn, ClinicID: f.ClinicID, VetID: f.VetID, Reason: f.Reason, Type: f.Type,
		Diagnosis: f.Diagnosis, Notes: f.Notes, CostMinor: m, CostCurrency: c, FollowUpOn: f.FollowUpOn, UserID: userID,
	})
	if err != nil {
		return Visit{}, mapErr("insert visit", err)
	}
	return visitFromRow(row), nil
}

// GetVisit returns the visit if it belongs to the pet.
func (s *PgStore) GetVisit(ctx context.Context, petID, id uuid.UUID) (Visit, error) {
	row, err := s.q.GetVisitForPet(ctx, repository.GetVisitForPetParams{ID: id, PetID: petID})
	if err != nil {
		return Visit{}, mapErr("get visit", err)
	}
	return visitFromRow(row), nil
}

// ListVisits lists the pet's visits, newest first.
func (s *PgStore) ListVisits(ctx context.Context, petID uuid.UUID, after *Cursor, limit int) ([]Visit, error) {
	arg := repository.ListVisitsForPetParams{PetID: petID, RowLimit: int32(limit)} //nolint:gosec // limit is capped by the handler
	if after != nil {
		arg.AfterVisitedOn = &after.T
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListVisitsForPet(ctx, arg)
	if err != nil {
		return nil, mapErr("list visits", err)
	}
	out := make([]Visit, len(rows))
	for i, r := range rows {
		out[i] = visitFromRow(r)
	}
	return out, nil
}

// UpdateVisit writes the editable fields.
func (s *PgStore) UpdateVisit(ctx context.Context, userID, petID, id uuid.UUID, f VisitFields) (Visit, error) {
	m, c := cost(f)
	row, err := s.q.UpdateVisit(ctx, repository.UpdateVisitParams{
		ID: id, PetID: petID, VisitedOn: f.VisitedOn, ClinicID: f.ClinicID, VetID: f.VetID, Reason: f.Reason, Type: f.Type,
		Diagnosis: f.Diagnosis, Notes: f.Notes, CostMinor: m, CostCurrency: c, FollowUpOn: f.FollowUpOn, UserID: userID,
	})
	if err != nil {
		return Visit{}, mapErr("update visit", err)
	}
	return visitFromRow(row), nil
}

// DeleteVisit deletes the visit (its treatments cascade).
func (s *PgStore) DeleteVisit(ctx context.Context, petID, id uuid.UUID) error {
	n, err := s.q.DeleteVisit(ctx, repository.DeleteVisitParams{ID: id, PetID: petID})
	if err != nil {
		return mapErr("delete visit", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// OwnsClinic reports whether userID owns the clinic.
func (s *PgStore) OwnsClinic(ctx context.Context, userID, clinicID uuid.UUID) (bool, error) {
	_, err := s.q.GetClinicForOwner(ctx, repository.GetClinicForOwnerParams{ID: clinicID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapErr("get clinic", err)
	}
	return true, nil
}

// VetClinic returns the clinic of the vet if userID owns the vet.
func (s *PgStore) VetClinic(ctx context.Context, userID, vetID uuid.UUID) (uuid.UUID, bool, error) {
	v, err := s.q.GetVetForOwner(ctx, repository.GetVetForOwnerParams{ID: vetID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, mapErr("get vet", err)
	}
	return v.ClinicID, true, nil
}

// CreateTreatment inserts a treatment.
func (s *PgStore) CreateTreatment(ctx context.Context, userID, visitID uuid.UUID, f TreatmentFields) (Treatment, error) {
	row, err := s.q.InsertTreatment(ctx, repository.InsertTreatmentParams{
		VisitID: visitID, Medication: f.Medication, Dosage: f.Dosage, Frequency: f.Frequency,
		StartOn: f.StartOn, EndOn: f.EndOn, Instructions: f.Instructions, UserID: userID,
	})
	if err != nil {
		return Treatment{}, mapErr("insert treatment", err)
	}
	return treatmentFromRow(row), nil
}

// GetTreatment returns the treatment if it belongs to the visit.
func (s *PgStore) GetTreatment(ctx context.Context, visitID, id uuid.UUID) (Treatment, error) {
	row, err := s.q.GetTreatmentForVisit(ctx, repository.GetTreatmentForVisitParams{ID: id, VisitID: visitID})
	if err != nil {
		return Treatment{}, mapErr("get treatment", err)
	}
	return treatmentFromRow(row), nil
}

// ListTreatments lists the visit's treatments, oldest first.
func (s *PgStore) ListTreatments(ctx context.Context, visitID uuid.UUID, after *Cursor, limit int) ([]Treatment, error) {
	arg := repository.ListTreatmentsForVisitParams{VisitID: visitID, RowLimit: int32(limit)} //nolint:gosec // limit is capped by the handler
	if after != nil {
		arg.AfterCreatedAt = &after.T
		arg.AfterID = &after.ID
	}
	rows, err := s.q.ListTreatmentsForVisit(ctx, arg)
	if err != nil {
		return nil, mapErr("list treatments", err)
	}
	out := make([]Treatment, len(rows))
	for i, r := range rows {
		out[i] = treatmentFromRow(r)
	}
	return out, nil
}

// UpdateTreatment writes the editable fields.
func (s *PgStore) UpdateTreatment(ctx context.Context, userID, visitID, id uuid.UUID, f TreatmentFields) (Treatment, error) {
	row, err := s.q.UpdateTreatment(ctx, repository.UpdateTreatmentParams{
		ID: id, VisitID: visitID, Medication: f.Medication, Dosage: f.Dosage, Frequency: f.Frequency,
		StartOn: f.StartOn, EndOn: f.EndOn, Instructions: f.Instructions, UserID: userID,
	})
	if err != nil {
		return Treatment{}, mapErr("update treatment", err)
	}
	return treatmentFromRow(row), nil
}

// DeleteTreatment deletes the treatment.
func (s *PgStore) DeleteTreatment(ctx context.Context, visitID, id uuid.UUID) error {
	n, err := s.q.DeleteTreatment(ctx, repository.DeleteTreatmentParams{ID: id, VisitID: visitID})
	if err != nil {
		return mapErr("delete treatment", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
