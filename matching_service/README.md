# Matching Service

The matching service consumes `DeliveryRequested` events from
`delivery-events` and assigns the partner mapped to the pickup state in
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
`REQUESTED`. The compacted `delivery-matching-retry-state` Kafka topic
persists a retry time; the matching service retries the original
`DeliveryRequested` event every three minutes. Operational monitoring should
alert on requests that remain unassigned.

## Database setup

Fresh databases include `delivery_state_partners` in
`sql/postgres-ddl.sql`. Apply this migration to existing databases:

```sh
psql "$PSQL_DATABASE_URL" -f sql/migrations/001_delivery_state_partners.sql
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
mapping performs assignment directly.

## Configuration

Required:

```text
DATABASE_URL
KAFKA_MATCHING_SERVICE_USERNAME
KAFKA_MATCHING_SERVICE_PASSWORD
```

Optional:

```text
KAFKA_ENDPOINT=kafka:9092
KAFKA_SSL_CA_FILE=/path/to/kafka-broker_pubk.crt
LISTEN_ADDR=:8443
```

The Kafka consumer uses group `delivery-matching` for `delivery-events`.
`delivery-matching-retry-state` must be a one-partition compacted topic;
`scripts/setup-kafka.sh` provisions it. Kafka connections use SASL_SSL with
SCRAM-SHA-512.

The startup script mounts the matching service server certificate and key
from `/run/secrets/tls-cert` and `/run/secrets/tls-key`.

## Build and run

```sh
docker build \
  --tag matching-service:latest \
  --file Docker/matching-service.Dockerfile \
  matching_service
./scripts/start-matching-service.sh
```
