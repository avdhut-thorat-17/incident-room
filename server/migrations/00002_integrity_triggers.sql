-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reject_events_mutation()
RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'events table is append-only; % is not allowed', TG_OP
    USING ERRCODE = '55000';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER trg_events_no_update_delete
  BEFORE UPDATE OR DELETE ON events
  FOR EACH ROW
  EXECUTE FUNCTION reject_events_mutation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION guard_closed_incident_row()
RETURNS trigger AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'incidents cannot be deleted'
      USING ERRCODE = '55000';
  END IF;
  IF OLD.status = 'closed' THEN
    RAISE EXCEPTION 'incident % is closed and read-only', OLD.id
      USING ERRCODE = '55000';
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER trg_incidents_closed_readonly
  BEFORE UPDATE OR DELETE ON incidents
  FOR EACH ROW
  EXECUTE FUNCTION guard_closed_incident_row();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION assert_incident_open(target_incident_id uuid, tbl text)
RETURNS void AS $$
DECLARE
  inc_status text;
BEGIN
  SELECT status INTO inc_status FROM incidents WHERE id = target_incident_id;
  IF inc_status = 'closed' THEN
    RAISE EXCEPTION 'incident % is closed; % on % is not allowed', target_incident_id, 'mutation', tbl
      USING ERRCODE = '55000';
  END IF;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION guard_closed_incident_child()
RETURNS trigger AS $$
BEGIN
  IF TG_OP IN ('INSERT', 'UPDATE') THEN
    PERFORM assert_incident_open(NEW.incident_id, TG_TABLE_NAME);
  END IF;
  IF TG_OP IN ('UPDATE', 'DELETE') THEN
    PERFORM assert_incident_open(OLD.incident_id, TG_TABLE_NAME);
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION guard_closed_receipt()
RETURNS trigger AS $$
DECLARE
  inc_id uuid;
BEGIN
  IF TG_OP IN ('INSERT', 'UPDATE') THEN
    SELECT incident_id INTO inc_id FROM events WHERE id = NEW.event_id;
    PERFORM assert_incident_open(inc_id, TG_TABLE_NAME);
  END IF;
  IF TG_OP IN ('UPDATE', 'DELETE') THEN
    SELECT incident_id INTO inc_id FROM events WHERE id = OLD.event_id;
    PERFORM assert_incident_open(inc_id, TG_TABLE_NAME);
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION guard_closed_group_member()
RETURNS trigger AS $$
DECLARE
  inc_id uuid;
BEGIN
  IF TG_OP IN ('INSERT', 'UPDATE') THEN
    SELECT incident_id INTO inc_id FROM groups WHERE id = NEW.group_id;
    PERFORM assert_incident_open(inc_id, TG_TABLE_NAME);
  END IF;
  IF TG_OP IN ('UPDATE', 'DELETE') THEN
    SELECT incident_id INTO inc_id FROM groups WHERE id = OLD.group_id;
    PERFORM assert_incident_open(inc_id, TG_TABLE_NAME);
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER trg_participants_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON participants
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

CREATE TRIGGER trg_events_closed_readonly
  BEFORE INSERT ON events
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

CREATE TRIGGER trg_groups_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON groups
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

CREATE TRIGGER trg_group_members_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON group_members
  FOR EACH ROW EXECUTE FUNCTION guard_closed_group_member();

CREATE TRIGGER trg_map_features_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON map_features
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

CREATE TRIGGER trg_receipts_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON receipts
  FOR EACH ROW EXECUTE FUNCTION guard_closed_receipt();

CREATE TRIGGER trg_delivery_cursors_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON delivery_cursors
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

CREATE TRIGGER trg_drones_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON drones
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

CREATE TRIGGER trg_requests_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON requests
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

CREATE TRIGGER trg_media_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON media
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

CREATE TRIGGER trg_telemetry_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON telemetry
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

CREATE TRIGGER trg_positions_closed_readonly
  BEFORE INSERT OR UPDATE OR DELETE ON positions
  FOR EACH ROW EXECUTE FUNCTION guard_closed_incident_child();

-- +goose Down
DROP TRIGGER IF EXISTS trg_positions_closed_readonly ON positions;
DROP TRIGGER IF EXISTS trg_telemetry_closed_readonly ON telemetry;
DROP TRIGGER IF EXISTS trg_media_closed_readonly ON media;
DROP TRIGGER IF EXISTS trg_requests_closed_readonly ON requests;
DROP TRIGGER IF EXISTS trg_drones_closed_readonly ON drones;
DROP TRIGGER IF EXISTS trg_delivery_cursors_closed_readonly ON delivery_cursors;
DROP TRIGGER IF EXISTS trg_receipts_closed_readonly ON receipts;
DROP TRIGGER IF EXISTS trg_map_features_closed_readonly ON map_features;
DROP TRIGGER IF EXISTS trg_group_members_closed_readonly ON group_members;
DROP TRIGGER IF EXISTS trg_groups_closed_readonly ON groups;
DROP TRIGGER IF EXISTS trg_events_closed_readonly ON events;
DROP TRIGGER IF EXISTS trg_participants_closed_readonly ON participants;
DROP TRIGGER IF EXISTS trg_incidents_closed_readonly ON incidents;
DROP TRIGGER IF EXISTS trg_events_no_update_delete ON events;

DROP FUNCTION IF EXISTS guard_closed_group_member();
DROP FUNCTION IF EXISTS guard_closed_receipt();
DROP FUNCTION IF EXISTS guard_closed_incident_child();
DROP FUNCTION IF EXISTS assert_incident_open(uuid, text);
DROP FUNCTION IF EXISTS guard_closed_incident_row();
DROP FUNCTION IF EXISTS reject_events_mutation();
