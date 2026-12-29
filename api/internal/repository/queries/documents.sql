-- name: InsertDocument :one
INSERT INTO documents (id, pet_id, visit_id, kind, filename, content_type, size_bytes, storage_key, created_by, updated_by)
VALUES (@id, @pet_id, @visit_id, @kind, @filename, @content_type, @size_bytes, @storage_key, @user_id, @user_id)
RETURNING *;

-- name: GetDocumentForPet :one
SELECT * FROM documents WHERE id = @id AND pet_id = @pet_id;

-- name: ListDocumentsForPet :many
SELECT * FROM documents
WHERE pet_id = @pet_id
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @row_limit;

-- name: VisitBelongsToPet :one
SELECT EXISTS (SELECT 1 FROM visits WHERE id = @id AND pet_id = @pet_id);

-- name: ListTimelineDocuments :many
-- A document sits on the timeline on the UTC date it was added. The search text is matched with ILIKE;
-- the caller escapes the LIKE wildcards in it.
SELECT id, (created_at AT TIME ZONE 'UTC')::date AS occurred_on, filename, kind, created_by FROM documents
WHERE pet_id = @pet_id
  AND (sqlc.narg('from_on')::date IS NULL OR (created_at AT TIME ZONE 'UTC')::date >= sqlc.narg('from_on')::date)
  AND (sqlc.narg('to_on')::date IS NULL OR (created_at AT TIME ZONE 'UTC')::date <= sqlc.narg('to_on')::date)
  AND (sqlc.narg('search')::text IS NULL
       OR filename ILIKE '%' || sqlc.narg('search')::text || '%'
       OR kind ILIKE '%' || sqlc.narg('search')::text || '%')
  AND (sqlc.narg('after_on')::date IS NULL
       OR ((created_at AT TIME ZONE 'UTC')::date, id) < (sqlc.narg('after_on')::date, sqlc.narg('after_id')::uuid))
ORDER BY occurred_on DESC, id DESC
LIMIT @row_limit;
