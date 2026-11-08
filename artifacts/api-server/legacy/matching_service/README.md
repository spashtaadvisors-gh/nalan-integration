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
restarts; it is not local device state. Redis persistence/backups must be enabled
by the deployment to retain it across Redis data loss. An absent member defaults
to unavailable. Matching rechecks the set under a partner row lock before writing
offers; availability writes take the same lock. Other services must not write
this set directly. The gateway also suppresses queued offer notifications while
unavailable. Existing offers remain accept-able until expiry; active deliveries,
account activation, ratings, and location sharing are not changed by this control.
If matching availability cannot be checked, the gateway acknowledges and discards
the offer notification with an operational log rather than blocking the ordered
notification consumer. Delivery-progress notifications bypass availability checks.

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
