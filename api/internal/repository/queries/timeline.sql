-- name: ListTimelineVisits :many
-- The visit part of a pet's timeline. Uses visits_pet_idx (pet_id, visited_on DESC, id DESC). The search text is
-- matched with ILIKE; the caller escapes the LIKE wildcards in it.
SELECT id, visited_on, type, reason, diagnosis, created_by FROM visits
WHERE pet_id = @pet_id
  AND (sqlc.narg('from_on')::date IS NULL OR visited_on >= sqlc.narg('from_on')::date)
  AND (sqlc.narg('to_on')::date IS NULL OR visited_on <= sqlc.narg('to_on')::date)
  AND (sqlc.narg('search')::text IS NULL
       OR reason ILIKE '%' || sqlc.narg('search')::text || '%'
       OR diagnosis ILIKE '%' || sqlc.narg('search')::text || '%'
       OR notes ILIKE '%' || sqlc.narg('search')::text || '%'
       OR type ILIKE '%' || sqlc.narg('search')::text || '%')
  AND (sqlc.narg('after_on')::date IS NULL
       OR (visited_on, id) < (sqlc.narg('after_on')::date, sqlc.narg('after_id')::uuid))
ORDER BY visited_on DESC, id DESC
LIMIT @row_limit;

-- name: ListTimelineWeights :many
-- The weight part of a pet's timeline. Uses weight_entries_pet_idx. A text search matches the word "weight" or the
-- gram value; the caller escapes the LIKE wildcards in it.
SELECT id, measured_on, weight_grams, created_by FROM weight_entries
WHERE pet_id = @pet_id
  AND (sqlc.narg('from_on')::date IS NULL OR measured_on >= sqlc.narg('from_on')::date)
  AND (sqlc.narg('to_on')::date IS NULL OR measured_on <= sqlc.narg('to_on')::date)
  AND (sqlc.narg('search')::text IS NULL
       OR 'weight' ILIKE '%' || sqlc.narg('search')::text || '%'
       OR weight_grams::text ILIKE '%' || sqlc.narg('search')::text || '%')
  AND (sqlc.narg('after_on')::date IS NULL
       OR (measured_on, id) < (sqlc.narg('after_on')::date, sqlc.narg('after_id')::uuid))
ORDER BY measured_on DESC, id DESC
LIMIT @row_limit;

-- name: ListTimelineVaccinations :many
-- The vaccination part of a pet's timeline. Uses vaccinations_pet_idx (pet_id, given_on DESC, id DESC). The search
-- text is matched with ILIKE against vaccine and batch number; the caller escapes the LIKE wildcards in it.
SELECT id, given_on, vaccine, next_due_on, created_by FROM vaccinations
WHERE pet_id = @pet_id
  AND (sqlc.narg('from_on')::date IS NULL OR given_on >= sqlc.narg('from_on')::date)
  AND (sqlc.narg('to_on')::date IS NULL OR given_on <= sqlc.narg('to_on')::date)
  AND (sqlc.narg('search')::text IS NULL
       OR vaccine ILIKE '%' || sqlc.narg('search')::text || '%'
       OR batch_number ILIKE '%' || sqlc.narg('search')::text || '%')
  AND (sqlc.narg('after_on')::date IS NULL
       OR (given_on, id) < (sqlc.narg('after_on')::date, sqlc.narg('after_id')::uuid))
ORDER BY given_on DESC, id DESC
LIMIT @row_limit;
