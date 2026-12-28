-- name: CreateParticipant :one
INSERT INTO participants (id, incident_id, display_name, org, role, callsign, joined_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, incident_id, display_name, org, role, callsign, joined_at, left_at, removed_at;

-- name: CreateSession :one
INSERT INTO sessions (id, participant_id, token_hash, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING id, participant_id, expires_at, revoked_at;
