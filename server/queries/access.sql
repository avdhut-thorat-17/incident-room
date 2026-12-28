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

-- name: GetInviteForJoin :one
SELECT
  inv.id,
  inv.incident_id,
  inv.role,
  inv.expires_at,
  inv.max_uses,
  inv.uses,
  inv.revoked_at,
  inc.title AS incident_title,
  inc.kind AS incident_kind,
  inc.site_id AS incident_site_id,
  inc.status AS incident_status,
  inc.started_at AS incident_started_at,
  inc.ended_at AS incident_ended_at
FROM invites inv
JOIN incidents inc ON inc.id = inv.incident_id
WHERE inv.token_hash = $1;

-- name: ConsumeInviteUse :one
UPDATE invites
SET uses = uses + 1
WHERE id = $1
  AND revoked_at IS NULL
  AND expires_at > $2
  AND (max_uses IS NULL OR uses < max_uses)
RETURNING id, uses;

-- name: CountParticipantsByOrgPrefix :one
SELECT count(*)::int
FROM participants
WHERE incident_id = $1 AND callsign LIKE $2;

-- name: ListParticipantsByIncident :many
SELECT id, incident_id, display_name, org, role, callsign, joined_at, left_at, removed_at
FROM participants
WHERE incident_id = $1
ORDER BY joined_at ASC, id ASC;

-- name: MarkParticipantLeft :one
UPDATE participants
SET left_at = $3
WHERE id = $1 AND incident_id = $2 AND left_at IS NULL AND removed_at IS NULL
RETURNING id, incident_id, display_name, org, role, callsign, joined_at, left_at, removed_at;

-- name: MarkParticipantRemoved :one
UPDATE participants
SET removed_at = $3
WHERE id = $1 AND incident_id = $2 AND removed_at IS NULL
RETURNING id, incident_id, display_name, org, role, callsign, joined_at, left_at, removed_at;

-- name: RevokeParticipantSessions :exec
UPDATE sessions
SET revoked_at = $2
WHERE participant_id = $1 AND revoked_at IS NULL;

-- name: UpdateParticipantRole :one
UPDATE participants
SET role = $3
WHERE id = $1 AND incident_id = $2 AND left_at IS NULL AND removed_at IS NULL
RETURNING id, incident_id, display_name, org, role, callsign, joined_at, left_at, removed_at;
