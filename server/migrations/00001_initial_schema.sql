-- +goose Up
CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE incidents (
  id uuid PRIMARY KEY,
  title text NOT NULL,
  kind text NOT NULL,
  site_id text NOT NULL,
  status text NOT NULL CHECK (status IN ('active', 'contained', 'closed')),
  started_at timestamptz NOT NULL,
  ended_at timestamptz,
  last_seq bigint NOT NULL DEFAULT 0,
  last_hash bytea NOT NULL DEFAULT ''
);

CREATE TABLE invites (
  id uuid PRIMARY KEY,
  incident_id uuid NOT NULL REFERENCES incidents(id),
  role text NOT NULL CHECK (role IN ('operator', 'responder', 'observer')),
  token_hash bytea NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL,
  max_uses int,
  uses int NOT NULL DEFAULT 0,
  revoked_at timestamptz
);

CREATE TABLE participants (
  id uuid PRIMARY KEY,
  incident_id uuid NOT NULL REFERENCES incidents(id),
  display_name text NOT NULL,
  org text NOT NULL,
  role text NOT NULL CHECK (role IN ('owner', 'operator', 'responder', 'observer')),
  callsign text NOT NULL,
  joined_at timestamptz NOT NULL,
  left_at timestamptz,
  removed_at timestamptz,
  UNIQUE (incident_id, callsign)
);

CREATE TABLE sessions (
  id uuid PRIMARY KEY,
  participant_id uuid NOT NULL REFERENCES participants(id),
  token_hash bytea NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz
);

CREATE TABLE events (
  incident_id uuid NOT NULL REFERENCES incidents(id),
  seq bigint NOT NULL,
  id uuid NOT NULL UNIQUE,
  type text NOT NULL,
  actor_id uuid REFERENCES participants(id),
  audience uuid[],
  occurred_at timestamptz NOT NULL,
  recorded_at timestamptz NOT NULL,
  client_msg_id text,
  body text NOT NULL,
  prev_hash bytea NOT NULL,
  hash bytea NOT NULL,
  PRIMARY KEY (incident_id, seq),
  UNIQUE (incident_id, actor_id, client_msg_id)
);

CREATE TABLE groups (
  id uuid PRIMARY KEY,
  incident_id uuid NOT NULL REFERENCES incidents(id),
  name text NOT NULL
);

CREATE TABLE group_members (
  group_id uuid NOT NULL REFERENCES groups(id),
  participant_id uuid NOT NULL REFERENCES participants(id),
  added_at timestamptz NOT NULL,
  removed_at timestamptz,
  PRIMARY KEY (group_id, participant_id, added_at)
);

CREATE TABLE map_features (
  id uuid NOT NULL,
  version int NOT NULL,
  incident_id uuid NOT NULL REFERENCES incidents(id),
  kind text NOT NULL,
  callsign text NOT NULL,
  label text NOT NULL,
  geom geometry(Geometry, 4326) NOT NULL,
  status text,
  assigned_group uuid REFERENCES groups(id),
  created_by uuid REFERENCES participants(id),
  created_at timestamptz NOT NULL,
  superseded_at timestamptz,
  PRIMARY KEY (id, version)
);

CREATE TABLE receipts (
  event_id uuid NOT NULL REFERENCES events(id),
  participant_id uuid NOT NULL REFERENCES participants(id),
  delivered_at timestamptz,
  seen_at timestamptz,
  acked_at timestamptz,
  ack_response text,
  PRIMARY KEY (event_id, participant_id)
);

CREATE TABLE delivery_cursors (
  incident_id uuid NOT NULL REFERENCES incidents(id),
  participant_id uuid NOT NULL REFERENCES participants(id),
  up_to_seq bigint NOT NULL,
  at timestamptz NOT NULL,
  PRIMARY KEY (incident_id, participant_id, up_to_seq)
);

CREATE TABLE drones (
  id uuid PRIMARY KEY,
  incident_id uuid NOT NULL REFERENCES incidents(id),
  external_id text NOT NULL,
  name text NOT NULL,
  descriptors jsonb NOT NULL,
  attached_at timestamptz NOT NULL,
  detached_at timestamptz
);

CREATE TABLE requests (
  id uuid PRIMARY KEY,
  incident_id uuid NOT NULL REFERENCES incidents(id),
  requester_id uuid NOT NULL REFERENCES participants(id),
  kind text NOT NULL,
  target geometry(Geometry, 4326),
  target_feature_id uuid,
  status text NOT NULL,
  drone_id uuid REFERENCES drones(id),
  updated_at timestamptz NOT NULL
);

CREATE TABLE media (
  id uuid PRIMARY KEY,
  incident_id uuid NOT NULL REFERENCES incidents(id),
  uploader_id uuid REFERENCES participants(id),
  kind text NOT NULL,
  mime text NOT NULL,
  bytes bigint NOT NULL,
  sha256 bytea NOT NULL,
  storage_key text NOT NULL,
  thumb_key text,
  captured_at timestamptz NOT NULL,
  location geometry(Point, 4326),
  heading_deg real,
  audience uuid[]
);

CREATE TABLE telemetry (
  incident_id uuid NOT NULL REFERENCES incidents(id),
  drone_id uuid NOT NULL REFERENCES drones(id),
  observed_at timestamptz NOT NULL,
  received_at timestamptz NOT NULL,
  fields jsonb NOT NULL
);
CREATE INDEX idx_telemetry_incident_drone_observed
  ON telemetry (incident_id, drone_id, observed_at);

CREATE TABLE positions (
  incident_id uuid NOT NULL REFERENCES incidents(id),
  participant_id uuid NOT NULL REFERENCES participants(id),
  observed_at timestamptz NOT NULL,
  received_at timestamptz NOT NULL,
  geom geometry(Point, 4326) NOT NULL,
  accuracy_m real,
  heading_deg real,
  source text NOT NULL CHECK (source IN ('gps', 'manual'))
);
CREATE INDEX idx_positions_incident_participant_observed
  ON positions (incident_id, participant_id, observed_at);

-- +goose Down
DROP TABLE IF EXISTS positions;
DROP TABLE IF EXISTS telemetry;
DROP TABLE IF EXISTS media;
DROP TABLE IF EXISTS requests;
DROP TABLE IF EXISTS drones;
DROP TABLE IF EXISTS delivery_cursors;
DROP TABLE IF EXISTS receipts;
DROP TABLE IF EXISTS map_features;
DROP TABLE IF EXISTS group_members;
DROP TABLE IF EXISTS groups;
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS participants;
DROP TABLE IF EXISTS invites;
DROP TABLE IF EXISTS incidents;
