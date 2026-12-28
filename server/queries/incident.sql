-- name: UpdateIncidentStatus :one
UPDATE incidents
SET status = $2
WHERE id = $1 AND status <> 'closed'
RETURNING id, title, kind, site_id, status, started_at, ended_at, last_seq, last_hash;
