# Matching service

The matching service runs a Kafka consumer and a Gin REST API. It consumes
`DeliveryRequested` messages from `delivery-events`, finds partners within one
mile of the pickup, and filters them to available partners with an `ACTIVE`
profile and a rating of at least 4.0. The five closest eligible partners
receive `SENT` offers. Each offer and its `OfferSentToPartner` outbox event are
written in one PostgreSQL transaction. The Kafka offset is committed only
after that transaction succeeds; outbox publication is handled by the
outbox-service.

## Redis data contract

The Location Service owns location state in Redis. Matching Service owns
availability writes through its authenticated API. These services maintain:

- A GEO set (default key `routerunner:partners:locations`) with partner UUIDs
  as members and their latest longitude/latitude as coordinates.
- A hash (default key `partner-location-updated-at`) mapping partner UUIDs to
  UTC RFC3339 timestamps (legacy Unix-millisecond values are also accepted).
  Locations older than `PARTNER_LOCATION_MAX_AGE` are ignored.
- An availability set (default key `available-partners`) containing currently
  available partner UUIDs.

These keys can be changed with `REDIS_PARTNER_GEO_KEY`,
`REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY`, and
`REDIS_AVAILABLE_PARTNERS_KEY`. `REDIS_URL` configures the Redis connection.

## API

`GET /partners/:partnerID/availability` and `PUT /partners/:partnerID/availability`
use the same gateway authentication as offer acceptance. PUT requires exactly
`{"isAvailable": true}` or `{"isAvailable": false}`; only ACTIVE partners can
become available. GET returns `isAvailable` and `isActive`. The mobile gateway
exposes these as `/api/partners/me/availability`, derives the partner ID from the
authenticated session, and requires a driver profile.

Availability persists in the shared Redis set across mobile sessions and service
restarts; it is not local device state. The Redis image enables append-only file
(AOF) persistence with `appendfsync everysec`, and both supported launch paths
mount the `routerunner-redis-data` Docker volume at `/data`:

- Compose mounts the named volume on its `redis` service.
- `scripts/start-redis-container.sh` mounts the same volume when recreating the
  standalone Redis container.

Replacing the Redis container preserves the volume. Do not remove
`routerunner-redis-data` or use `docker compose down --volumes` when retaining
availability is required. The volume does not protect against host or disk loss;
back up the volume or its Redis data using the deployment's backup process.

### Verify Redis recovery

Run this check in a staging environment with a synthetic partner UUID, not with a
real driver's ID. For Compose, seed the set, recreate Redis, and confirm the
member remains present:

```sh
TEST_PARTNER_ID=00000000-0000-4000-8000-000000000001
docker compose exec -T redis redis-cli CONFIG GET appendonly
docker compose exec -T redis redis-cli CONFIG GET appendfsync
docker compose exec -T redis redis-cli SADD available-partners "$TEST_PARTNER_ID"
docker compose up -d --force-recreate redis
docker compose exec -T redis redis-cli SISMEMBER available-partners "$TEST_PARTNER_ID"
docker compose exec -T redis redis-cli SREM available-partners "$TEST_PARTNER_ID"
```

The final `SISMEMBER` must return `1`; `appendonly` must be `yes` and
`appendfsync` must be `everysec`. For the standalone deployment, use
`docker exec redis redis-cli` for the Redis commands, remove/recreate the
container with `docker rm -f redis` followed by `scripts/start-redis-container.sh`,
then check `SISMEMBER` and remove the synthetic member.

If a volume is lost or AOF recovery cannot restore the set, availability is not
reconstructed from account/profile state: a missing set member is unavailable
until the driver explicitly opts in again. Matching excludes missing members
from new offers; availability reads or writes that cannot reach Redis fail
closed. The gateway acknowledges and discards queued offer notifications when
availability cannot be confirmed, with an operational log rather than blocking
the ordered notification consumer. Delivery-progress notifications bypass
availability checks.

Matching rechecks the set under a partner row lock before writing offers;
availability writes take the same lock. Other services must not write this set
directly. Existing offers remain acceptable until expiry; active deliveries,
account activation, ratings, and location sharing are not changed by this control.

`POST /offers` accepts requests only over mutual TLS from the websocket
gateway by default. The local Docker launcher uses plain HTTP on the private
Docker network; it does not publish the Matching Service port to the host. By
default it also requires `Authorization: Bearer $MATCHING_SERVICE_TOKEN`.
`AUTH_OFF_LOCAL_MODE=true` disables this service authentication for single-host
testing, while request and delivery-state validation remain enabled.

```http
POST /offers
Content-Type: application/json

{
  "eventType": "OfferAcceptedByPartner",
  "offerId": "<offer UUID>",
  "partnerUserId": "<partner user UUID>"
}
```

The service returns `200 OK` after a single transaction assigns the delivery
to that partner, marks the selected offer `ACCEPTED`, marks other outstanding
offers `CANCELLED`, and writes `OfferAcceptedByPartner` and `DeliveryAssigned`
rows to `outbox_events` and `delivery_event_audit`. Both events include their
event ID, delivery ID, customer ID, assigned partner ID, and occurrence
timestamp; the acceptance event also includes the offer ID. These changes are
committed atomically. An offer that is unknown, belongs to another partner,
or is no longer active returns `409 Conflict`.

`GET /healthz` checks PostgreSQL connectivity.

## Configuration

Required:

```text
DATABASE_URL
KAFKA_MATCHING_SERVICE_USERNAME
KAFKA_MATCHING_SERVICE_PASSWORD
```

Optional:

```text
REDIS_URL=redis://redis:6379/0
KAFKA_ENDPOINT=kafka:9092
KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt
LISTEN_ADDR=:8443
INTERNAL_MTLS_ENABLED=true
PARTNER_LOCATION_MAX_AGE=2m
OFFER_TTL=60s
```

When internal mTLS is enabled, the service loads its server certificate from
`/run/secrets/tls-cert`, its private key from `/run/secrets/tls-key`, and the
gateway client CA certificate from `/run/secrets/gateway-cert`. These files
must be mounted into the container; they are not packaged in the image. In
local Docker mode, the launcher sets `INTERNAL_MTLS_ENABLED=false` and uses HTTP
on port `8081`; the service remains reachable only on the private Docker
network. `MATCHING_SERVICE_TOKEN` is required unless
`AUTH_OFF_LOCAL_MODE=true`; auth-off mode requires `APP_ENV=development`. See
[local Docker service security](../docs/local-docker-mode.md).

The consumer uses the `delivery-matching` group for `delivery-events`. Kafka
connections use SASL_SSL with SCRAM-SHA-512.

## Build and run

Build from the repository root:

```sh
docker build \
  --tag matching-service:latest \
  --file Docker/matching-service.Dockerfile \
  matching_service
```

Use `scripts/start-matching-service.sh` to run the worker and HTTP API together.
The deployment must provide the Redis key contract described above.
The database schema is managed externally. Fresh schema creation includes a
unique `(delivery_id, partner_user_id)` constraint and the `CANCELLED` offer
status. Existing databases must apply
`Docker/postgres-matching-migration.sql` before deployment.
