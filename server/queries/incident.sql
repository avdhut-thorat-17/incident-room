-- name: UpdateIncidentStatus :one
UPDATE incidents
SET status = $2
WHERE id = $1 AND status <> 'closed'
RETURNING id, title, kind, site_id, status, started_at, ended_at, last_seq, last_hash;

-- name: CloseIncident :one
UPDATE incidents
SET status = 'closed', ended_at = $2
WHERE id = $1 AND status <> 'closed'
RETURNING id, title, kind, site_id, status, started_at, ended_at, last_seq, last_hash;

-- name: RevokeAllSessionsForIncident :exec
UPDATE sessions
SET revoked_at = $2
WHERE revoked_at IS NULL
  AND participant_id IN (SELECT id FROM participants WHERE incident_id = $1);

-- name: RevokeAllInvitesForIncident :exec
UPDATE invites
SET revoked_at = $2
WHERE incident_id = $1 AND revoked_at IS NULL;

-- name: CountActiveParticipantsForIncident :one
SELECT COUNT(*)::bigint
FROM participants
WHERE incident_id = $1 AND left_at IS NULL AND removed_at IS NULL;
