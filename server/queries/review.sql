-- name: ListDeliveryCursorsByIncident :many
SELECT incident_id, participant_id, up_to_seq, at
FROM delivery_cursors
WHERE incident_id = $1
ORDER BY participant_id, up_to_seq ASC;

-- name: LatestPositionsAtTime :many
SELECT DISTINCT ON (participant_id)
  participant_id,
  observed_at,
  received_at,
  ST_Y(geom)::float8 AS lat,
  ST_X(geom)::float8 AS lon,
  accuracy_m,
  heading_deg,
  source
FROM positions
WHERE incident_id = $1 AND observed_at <= $2
ORDER BY participant_id, observed_at DESC;

-- name: ListReceiptsByIncident :many
SELECT r.event_id, r.participant_id, r.delivered_at, r.seen_at, r.acked_at, r.ack_response
FROM receipts r
JOIN events e ON e.id = r.event_id
WHERE e.incident_id = $1
ORDER BY e.seq ASC, r.participant_id ASC;
