# Architecture Decisions

Short records for decisions made beyond or refining `IMPLEMENTATION_GUIDE.md`.

## ADR-001: Database constraints and dual runtime roles

- **Context:** The schema snippet in §5 omits several foreign key constraints and a `CHECK` constraint on `participants.role`, and requires that the app DB role not own tables or have `UPDATE`/`DELETE` on `events`.
- **Decision:** Add explicit foreign keys across incident-scoped tables (keeping `requests.target_feature_id` as a logical reference to a versioned `map_features.id`), add `CHECK (role IN ('owner','operator','responder','observer'))` on `participants.role`, and configure separate `MIGRATE_DATABASE_URL` (table owner) and `DATABASE_URL` (least-privilege `incident_app` role).
- **Rejected:** Running the API as the database owner/superuser (defeats privilege-level immutability on `events`).
- **Cost:** Local setup and tests run migrations under the owner role before connecting as `incident_app`.

## ADR-002: Go tooling and frontend package manager

- **Context:** `goose`, `sqlc`, and `golangci-lint` are not installed globally, and `npm` (not `pnpm`) is available locally. Go 1.26 is installed.
- **Decision:** Use `npm` with a committed `package-lock.json` for `web/`. Use Go module-pinned tool versions (via `go run` with pinned versions or `go.mod` `tool` directives) and standard `Makefile` targets so builds stay reproducible.
- **Rejected:** Requiring unpinned global installs.
- **Cost:** Slightly slower first tool invocation before Go module cache warms up.

## ADR-003: Multi-arch PostGIS container image

- **Context:** The official `postgis/postgis:17-3.5` image only publishes `linux/amd64` manifests and fails on Apple Silicon (`linux/arm64/v8`) without emulation.
- **Decision:** Use `imresamu/postgis:17-3.5` (multi-arch `linux/amd64` + `linux/arm64/v8`, PostgreSQL 17 + PostGIS 3.5) in both `deploy/docker-compose.yml` and `testcontainers` tests.
- **Rejected:** Requiring `platform: linux/amd64` emulation (slower and fragile for local `testcontainers` runs on ARM64).
- **Cost:** Relies on a community multi-arch build instead of the official amd64-only image.

