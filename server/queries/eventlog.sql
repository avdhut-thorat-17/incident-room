-- name: LockIncidentForAppend :one
SELECT status, last_seq, last_hash
FROM incidents
WHERE id = $1
FOR UPDATE;

-- name: UpdateIncidentSequenceAndHash :exec
UPDATE incidents
SET last_seq = $2, last_hash = $3
WHERE id = $1;

-- name: InsertEvent :one
INSERT INTO events (
  incident_id, seq, id, type, actor_id, audience,
  occurred_at, recorded_at, client_msg_id, body, prev_hash, hash
) VALUES (
  $1, $2, $3, $4, $5, $6,
  $7, $8, $9, $10, $11, $12
)
RETURNING incident_id, seq, id, type, actor_id, audience,
  occurred_at, recorded_at, client_msg_id, body, prev_hash, hash;

-- name: GetEventByClientMsgID :one
SELECT incident_id, seq, id, type, actor_id, audience,
  occurred_at, recorded_at, client_msg_id, body, prev_hash, hash
FROM events
WHERE incident_id = $1 AND actor_id = $2 AND client_msg_id = $3;

-- name: ListEventsAfterSeq :many
SELECT incident_id, seq, id, type, actor_id, audience,
  occurred_at, recorded_at, client_msg_id, body, prev_hash, hash
FROM events
WHERE incident_id = $1 AND seq > $2
ORDER BY seq ASC
LIMIT $3;

-- name: ListAllEventsForIncident :many
SELECT incident_id, seq, id, type, actor_id, audience,
  occurred_at, recorded_at, client_msg_id, body, prev_hash, hash
FROM events
WHERE incident_id = $1
ORDER BY seq ASC;

-- name: RecordDeliveryCursor :exec
INSERT INTO delivery_cursors (incident_id, participant_id, up_to_seq, at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (incident_id, participant_id, up_to_seq) DO NOTHING;
