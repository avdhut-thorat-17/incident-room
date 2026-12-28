-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'incident_app') THEN
    GRANT USAGE ON SCHEMA public TO incident_app;

    -- Access tables: mutable even after close so invites/sessions can be revoked.
    GRANT SELECT, INSERT, UPDATE ON invites, sessions TO incident_app;

    -- Append-only event log: no UPDATE, DELETE, or TRUNCATE.
    GRANT SELECT, INSERT ON events TO incident_app;
    REVOKE UPDATE, DELETE, TRUNCATE ON events FROM incident_app;

    -- Append-only time-series tables.
    GRANT SELECT, INSERT ON telemetry, positions TO incident_app;

    -- Record/projection tables (guarded by closed-incident triggers; no DELETE).
    GRANT SELECT, INSERT, UPDATE ON
      incidents,
      participants,
      groups,
      group_members,
      map_features,
      receipts,
      delivery_cursors,
      drones,
      requests,
      media
    TO incident_app;
  END IF;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'incident_app') THEN
    REVOKE ALL PRIVILEGES ON
      incidents, invites, participants, sessions, events,
      groups, group_members, map_features, receipts, delivery_cursors,
      drones, requests, media, telemetry, positions
    FROM incident_app;
  END IF;
END;
$$;
-- +goose StatementEnd
