# RouteRunner

RouteRunner is backend-only, as confirmed by the user. There is no existing
website to recreate during the migration. Building the mobile client is separate
follow-up work.

## Preserve the existing backend

Keep the existing Go services as the backend. Do not replace or duplicate their
authentication, order, matching, delivery, or location behavior in Express.

The existing backend lives in `artifacts/api-server/legacy/`. Its original
relative layout is preserved so the existing Docker build contexts and startup
scripts continue to resolve. See the root `README.md` and the original setup
guide in that directory. Run commands from the original guide with
`artifacts/api-server/legacy/` as the working directory.

The Docker-based launch procedure is retained for the user's external backend
environment, not for execution inside Replit.

## Workspace scaffold

- `artifacts/api-server/src/` is the pre-existing Express scaffold.
- The managed workflow `artifacts/api-server: API Server` runs that scaffold.
- `/api/healthz` reports scaffold health only; it does not establish Go-service
  readiness and does not expose RouteRunner product APIs.
- `artifacts/mockup-sandbox/` is the pre-existing Canvas, not a product frontend.
- Shared packages remain under `lib/`; the copied TypeScript schema does not
  replace the Go backend's authoritative SQL or apply database migrations.

## Verification limitations

The existing pinned PostgreSQL Go driver is blocked by the dependency security
policy, preventing six services' test suites from compiling. Do not bypass the
policy. Dependency upgrades and full external-stack startup are separate work,
not behavior changes to make silently during the port.
