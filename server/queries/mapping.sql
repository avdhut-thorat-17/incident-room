-- name: InsertMapFeature :one
INSERT INTO map_features (
  id, version, incident_id, kind, callsign, label,
  geom, status, assigned_group, created_by, created_at
) VALUES (
  $1, $2, $3, $4, $5, $6,
  ST_SetSRID(ST_GeomFromGeoJSON($7::text), 4326),
  $8, $9, $10, $11
)
RETURNING id, version, incident_id, kind, callsign, label,
  ST_AsGeoJSON(geom)::text AS geom_json,
  status, assigned_group, created_by, created_at, superseded_at;

-- name: GetLatestFeature :one
SELECT id, version, incident_id, kind, callsign, label,
  ST_AsGeoJSON(geom)::text AS geom_json,
  status, assigned_group, created_by, created_at, superseded_at
FROM map_features
WHERE id = $1 AND incident_id = $2 AND superseded_at IS NULL
ORDER BY version DESC
LIMIT 1;

-- name: SupersedeFeatureVersion :exec
UPDATE map_features
SET superseded_at = $3
WHERE id = $1 AND version = $2 AND incident_id = $4 AND superseded_at IS NULL;

-- name: ListActiveFeaturesByIncident :many
SELECT id, version, incident_id, kind, callsign, label,
  ST_AsGeoJSON(geom)::text AS geom_json,
  status, assigned_group, created_by, created_at, superseded_at
FROM map_features
WHERE incident_id = $1 AND superseded_at IS NULL
ORDER BY created_at ASC, id ASC;

-- name: ListRecentlySupersededFeatures :many
SELECT id, version, incident_id, kind, callsign, label,
  ST_AsGeoJSON(geom)::text AS geom_json,
  status, assigned_group, created_by, created_at, superseded_at
FROM map_features
WHERE incident_id = $1 AND superseded_at IS NOT NULL AND superseded_at >= $2
ORDER BY superseded_at DESC;

-- name: CountDistinctFeaturesByPrefix :one
SELECT count(DISTINCT id)::int
FROM map_features
WHERE incident_id = $1 AND callsign LIKE $2;

-- name: AssignFeatureGroup :one
UPDATE map_features
SET assigned_group = $3
WHERE id = $1 AND incident_id = $2 AND superseded_at IS NULL
RETURNING id, version, incident_id, kind, callsign, label,
  ST_AsGeoJSON(geom)::text AS geom_json,
  status, assigned_group, created_by, created_at, superseded_at;
