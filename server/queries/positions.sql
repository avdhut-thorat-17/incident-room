-- name: InsertPosition :exec
INSERT INTO positions (
  incident_id, participant_id, observed_at, received_at,
  geom, accuracy_m, heading_deg, source
) VALUES (
  $1, $2, $3, $4,
  ST_SetSRID(ST_MakePoint($5::float8, $6::float8), 4326),
  $7, $8, $9
);

-- name: LatestPositionsByIncident :many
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
WHERE incident_id = $1
ORDER BY participant_id, observed_at DESC;
