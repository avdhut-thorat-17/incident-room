-- name: InsertDrone :one
INSERT INTO drones (id, incident_id, external_id, name, descriptors, attached_at)
VALUES ($1, $2, $3, $4, $5::jsonb, $6)
RETURNING id, incident_id, external_id, name, descriptors, attached_at, detached_at;

-- name: DetachDrone :one
UPDATE drones
SET detached_at = $3
WHERE id = $1 AND incident_id = $2 AND detached_at IS NULL
RETURNING id, incident_id, external_id, name, descriptors, attached_at, detached_at;

-- name: ListDronesByIncident :many
SELECT id, incident_id, external_id, name, descriptors, attached_at, detached_at
FROM drones
WHERE incident_id = $1
ORDER BY attached_at ASC, id ASC;

-- name: InsertTelemetry :exec
INSERT INTO telemetry (incident_id, drone_id, observed_at, received_at, fields)
VALUES ($1, $2, $3, $4, $5::jsonb);
