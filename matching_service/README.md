# Matching Service

The matching service receives Azure Event Grid Basic push notifications at
`POST /api/events` and assigns the partner mapped to the pickup state in
PostgreSQL. There is no location lookup, Redis GEO index, location freshness
check, availability lookup, candidate radius, or offer acceptance step.

The `delivery_state_partners` table maps one normalized state value to a
delivery partner. The assignment updates
`deliveries.partner_user_id`, status, and `assigned_at`, then writes the
`DeliveryAssigned` event and audit record in the same PostgreSQL transaction.
The row lock and conditional update make duplicate event delivery safe.

After assignment, the service looks up the partner's email and creates a 6-digit
email challenge in PostgreSQL. With `APP_ENV=dev` or `APP_ENV=development`, it
logs the code and does not attempt SMTP, even if `SMTP_HOST` is configured. In
other environments, it sends the code and Admin webpage link through SMTP.
The SMTP settings are `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`,
`SMTP_PASSWORD`, `SMTP_FROM`, and `ADMIN_URL`. Production requires `SMTP_HOST`.

When a state has no configured partner, the request remains
`REQUESTED`. The `matching_event_retries` PostgreSQL table persists the
original event and retry time; the matching service retries the state mapping
every three minutes. Operational monitoring should alert on requests that
remain unassigned.

## Database setup

Fresh databases include `delivery_state_partners` in
`sql/postgres-ddl.sql`. Apply this migration to existing databases:

```sh
psql "$PSQL_DATABASE_URL" -f sql/migrations/001_delivery_state_partners.sql
psql "$PSQL_DATABASE_URL" -f sql/migrations/003_matching_event_retries.sql
```

Provision partners directly in PostgreSQL, then map state codes:

```sql
INSERT INTO delivery_state_partners (state_code, partner_user_id)
VALUES ('CA', '<partner-user-uuid>');
```

State keys must be uppercase and unique; one partner may serve multiple
states. The pickup state in the request is trimmed and compared
case-insensitively.

## API

`GET /healthz` checks PostgreSQL. There is no offer-acceptance API; state
mapping performs assignment directly. `POST /api/events` accepts Event Grid
schema batches, processes lifecycle events, and answers Event Grid's
subscription-validation handshake. Configure the subscription endpoint with
the `webhook-token` query parameter matching the service secret.

## Configuration

Required:

```text
DATABASE_URL
EVENT_GRID_WEBHOOK_TOKEN
```

Optional:

```text
LISTEN_ADDR=:8443
```

The matching service requires a publicly reachable HTTPS endpoint and a
publicly trusted TLS certificate for Azure Event Grid delivery. Its startup
script mounts the server certificate and key from `/run/secrets/tls-cert` and
`/run/secrets/tls-key`.

## Build and run

```sh
docker build \
  --tag matching-service:latest \
  --file Docker/matching-service.Dockerfile \
  matching_service
./scripts/start-matching-service.sh
```
