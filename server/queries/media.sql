-- name: InsertMedia :one
INSERT INTO media (
  id, incident_id, uploader_id, kind, mime, bytes, sha256,
  storage_key, thumb_key, captured_at, location, heading_deg, audience
) VALUES (
  $1, $2, $3, $4, $5, $6, $7,
  $8, $9, $10, NULL, $11, $12
)
RETURNING id, incident_id, uploader_id, kind, mime, bytes, sha256,
  storage_key, thumb_key, captured_at, heading_deg, audience;

-- name: InsertMediaWithLocation :one
INSERT INTO media (
  id, incident_id, uploader_id, kind, mime, bytes, sha256,
  storage_key, thumb_key, captured_at, location, heading_deg, audience
) VALUES (
  $1, $2, $3, $4, $5, $6, $7,
  $8, $9, $10, ST_SetSRID(ST_MakePoint($11::float8, $12::float8), 4326), $13, $14
)
RETURNING id, incident_id, uploader_id, kind, mime, bytes, sha256,
  storage_key, thumb_key, captured_at, heading_deg, audience;

-- name: GetMediaByID :one
SELECT id, incident_id, uploader_id, kind, mime, bytes, sha256,
  storage_key, thumb_key, captured_at, heading_deg, audience
FROM media
WHERE id = $1 AND incident_id = $2;
