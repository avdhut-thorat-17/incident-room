-- name: CreateGroup :one
INSERT INTO groups (id, incident_id, name)
VALUES ($1, $2, $3)
RETURNING id, incident_id, name;

-- name: AddGroupMember :exec
INSERT INTO group_members (group_id, participant_id, added_at)
VALUES ($1, $2, $3);

-- name: ListGroupsByIncident :many
SELECT id, incident_id, name
FROM groups
WHERE incident_id = $1
ORDER BY name ASC, id ASC;

-- name: ListActiveGroupMemberIDs :many
SELECT gm.participant_id
FROM group_members gm
JOIN groups g ON g.id = gm.group_id
WHERE g.id = $1 AND g.incident_id = $2 AND gm.removed_at IS NULL;

-- name: UpsertReceiptDelivered :exec
INSERT INTO receipts (event_id, participant_id, delivered_at)
VALUES ($1, $2, $3)
ON CONFLICT (event_id, participant_id) DO UPDATE
SET delivered_at = COALESCE(receipts.delivered_at, EXCLUDED.delivered_at);

-- name: UpsertReceiptSeen :exec
INSERT INTO receipts (event_id, participant_id, seen_at)
VALUES ($1, $2, $3)
ON CONFLICT (event_id, participant_id) DO UPDATE
SET seen_at = COALESCE(receipts.seen_at, EXCLUDED.seen_at);

-- name: UpsertReceiptAcked :exec
INSERT INTO receipts (event_id, participant_id, acked_at, ack_response)
VALUES ($1, $2, $3, $4)
ON CONFLICT (event_id, participant_id) DO UPDATE
SET acked_at = COALESCE(receipts.acked_at, EXCLUDED.acked_at),
    ack_response = COALESCE(receipts.ack_response, EXCLUDED.ack_response);

-- name: ListReceiptsByEvent :many
SELECT event_id, participant_id, delivered_at, seen_at, acked_at, ack_response
FROM receipts
WHERE event_id = $1;

-- name: GetEventByID :one
SELECT incident_id, seq, id, type, actor_id, audience,
  occurred_at, recorded_at, client_msg_id, body, prev_hash, hash
FROM events
WHERE id = $1 AND incident_id = $2;

-- name: CreateRequest :one
INSERT INTO requests (
  id, incident_id, requester_id, kind, target, target_feature_id, status, drone_id, updated_at
) VALUES (
  $1, $2, $3, $4,
  CASE WHEN $5::float8 IS NOT NULL AND $6::float8 IS NOT NULL
    THEN ST_SetSRID(ST_MakePoint($6::float8, $5::float8), 4326)
    ELSE NULL END,
  $7, 'open', $8, $9
)
RETURNING id, incident_id, requester_id, kind, target_feature_id, status, drone_id, updated_at;

-- name: UpdateRequestStatus :one
UPDATE requests
SET status = $3, drone_id = COALESCE($4, drone_id), updated_at = $5
WHERE id = $1 AND incident_id = $2
RETURNING id, incident_id, requester_id, kind, target_feature_id, status, drone_id, updated_at;

-- name: ListRequestsByIncident :many
SELECT id, incident_id, requester_id, kind, target_feature_id, status, drone_id, updated_at
FROM requests
WHERE incident_id = $1
ORDER BY updated_at DESC;
