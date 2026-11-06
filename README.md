# RouteRunner

RouteRunner is currently a backend-only product. Its existing Go services have
been preserved in [`artifacts/api-server/legacy/`](artifacts/api-server/legacy/).
There was no existing web frontend to migrate; the Canvas artifact is a separate
scaffold, not the RouteRunner app.

## Existing backend

See the [original backend setup guide](artifacts/api-server/legacy/README.md)
and [local mode documentation](artifacts/api-server/legacy/docs/local-docker-mode.md).
All original service sources, Go module files, tests, SQL, configuration,
Dockerfiles, and launch scripts retain their relative layout.

For commands in those guides, use this directory as the repository root:

```sh
cd artifacts/api-server/legacy
```

The existing deployment/setup procedure still requires an external environment
with Docker, host PostgreSQL, Redis, Kafka, and the configured certificates and
credentials. This migration does not provision or replace those dependencies.
Do not run the Docker setup inside the Replit workspace.

To run an individual service's existing unit tests:

```sh
cd artifacts/api-server/legacy/notification_service
go test ./...
```

Two checked-in compiled Go executables were not copied; the original build
instructions rebuild them from the preserved source.

## Workspace scaffold

- `artifacts/api-server/src/` is the pre-existing Express scaffold. Its
  `/api/healthz` endpoint checks that scaffold only, **not** the Go services.
  It does not implement or proxy RouteRunner authentication, deliveries,
  matching, or location behavior.
- `lib/db/src/schema/` retains the legacy TypeScript schema and auth models.
  The Go backend's original SQL remains in
  `artifacts/api-server/legacy/sql/postgres-ddl.sql`.
- `lib/api-spec/`, `lib/api-client-react/`, and `lib/api-zod/` are the existing
  workspace scaffold packages, not replacements for the Go APIs.

No database push was performed: the existing SQL and database ownership were
preserved rather than applying the scaffold's schema to a live database.

## Migration verification

- All 78 copied backend source, configuration, and documentation files were
  compared byte-for-byte with the backup.
- All copied shell scripts pass `bash -n`.
- `go test ./...` passes for `notification_service`.
- Tests for the other six services cannot compile because the package security
  policy blocks the pre-existing `github.com/jackc/pgx/v5 v5.5.5` dependency
  for a critical vulnerability. No security-policy bypass or dependency upgrade
  was performed as part of this behavior-preserving port.
- End-to-end startup with the external database, message broker, certificates,
  and credentials has not been verified.
