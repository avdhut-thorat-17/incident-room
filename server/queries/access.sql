-- name: CreateParticipant :one
INSERT INTO participants (id, incident_id, display_name, org, role, callsign, joined_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, incident_id, display_name, org, role, callsign, joined_at, left_at, removed_at;

-- name: CreateSession :one
INSERT INTO sessions (id, participant_id, token_hash, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING id, participant_id, expires_at, revoked_at;

-- name: GetSessionWithParticipant :one
SELECT
  s.id AS session_id,
  s.participant_id,
  s.expires_at,
  s.revoked_at,
  p.incident_id,
  p.display_name,
  p.org,
  p.role,
  p.callsign,
  p.left_at,
  p.removed_at,
  i.status AS incident_status
FROM sessions s
JOIN participants p ON p.id = s.participant_id
JOIN incidents i ON i.id = p.incident_id
WHERE s.token_hash = $1;

-- name: CreateInvite :one
INSERT INTO invites (id, incident_id, role, token_hash, expires_at, max_uses)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, incident_id, role, expires_at, max_uses, uses, revoked_at;

-- name: ListInvitesByIncident :many
SELECT id, incident_id, role, expires_at, max_uses, uses, revoked_at
FROM invites
WHERE incident_id = $1
ORDER BY expires_at DESC, id DESC;

-- name: RevokeInvite :one
UPDATE invites
SET revoked_at = $3
WHERE id = $1 AND incident_id = $2 AND revoked_at IS NULL
RETURNING id, incident_id, role, expires_at, max_uses, uses, revoked_at;
