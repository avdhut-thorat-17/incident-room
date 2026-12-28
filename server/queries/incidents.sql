-- name: GetIncident :one
SELECT id, title, kind, site_id, status, started_at, ended_at, last_seq, last_hash
FROM incidents
WHERE id = $1;

-- name: CreateIncident :one
INSERT INTO incidents (id, title, kind, site_id, status, started_at)
VALUES ($1, $2, $3, $4, 'active', $5)
RETURNING id, title, kind, site_id, status, started_at, ended_at, last_seq, last_hash;
