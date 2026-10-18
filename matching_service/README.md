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

The Location Service owns location state in Redis, while partner-status
consumers own availability state. The matching service only reads that state
and never updates Redis partner state. The Location Service and status
consumer maintain:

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

`POST /offers` accepts requests only over mutual TLS from the websocket
gateway. The gateway client certificate must chain to
`/run/secrets/gateway-cert`.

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
PARTNER_LOCATION_MAX_AGE=2m
OFFER_TTL=60s
```

At startup, the service loads its server certificate from
`/run/secrets/tls-cert`, its private key from `/run/secrets/tls-key`, and the
gateway client CA certificate from `/run/secrets/gateway-cert`. These files
must be mounted into the container; they are not packaged in the image. The
`scripts/start-matching-service.sh` launcher mounts the locally generated
certificates there and accepts host paths through
`MATCHING_TLS_CERTIFICATE_PATH`, `MATCHING_TLS_PRIVATE_KEY_PATH`, and
`MATCHING_GATEWAY_CERTIFICATE_PATH`.

The consumer uses the `delivery-matching` group for `delivery-events`. Kafka
connections use SASL_SSL with SCRAM-SHA-512.

## Build and run

Generate the local self-signed certificates before starting the stack:

```sh
./scripts/generate-mtls-certs.sh
```

This writes certificates to `/home/settiy` with the names expected by the service startup scripts, and adds the gateway and notification CA certificates to the host trust store when `update-ca-certificates` is available.

Build from the repository root:

```sh
docker build \
  --tag matching-service:latest \
  --file Docker/matching-service.Dockerfile \
  matching_service
```

Use `scripts/start-matching-service.sh` to run the worker and HTTPS API
together. The deployment must provide the Redis key contract described above.
The database schema is managed externally. Fresh schema creation includes a
unique `(delivery_id, partner_user_id)` constraint and the `CANCELLED` offer
status. Existing databases must apply
`Docker/postgres-matching-migration.sql` before deployment.
