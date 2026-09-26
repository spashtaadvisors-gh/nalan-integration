# Delivery service

Background delivery processor with a health check. It uses PostgreSQL with
SQLAlchemy async ORM, GeoAlchemy2 for PostGIS locations, a transactional
outbox, Nominatim for address geocoding, and Kafka for events.

## Configuration

The worker reads these environment variables:

```text
KAFKA_ENDPOINT=kafka:9092
KAFKA_CONSUMER_TOPIC=delivery.offer.created.v1
KAFKA_CONSUMER_GROUP=delivery-service
GEOCODER_URL=https://nominatim.openstreetmap.org/search
GEOCODER_USER_AGENT=routerunner-delivery-service/1.0
KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt
KAFKA_DELIVERY_SERVICE_USERNAME=delivery-service
KAFKA_DELIVERY_SERVICE_PASSWORD=******
DATABASE_URL=postgresql+asyncpg://appuser:routerunneruser@postgres:5432/routerunner
```

Kafka access uses `SASL_SSL` with `SCRAM-SHA-512`. The broker certificate is
used for TLS server authentication; the delivery service authenticates with
`KAFKA_DELIVERY_SERVICE_USERNAME` and `KAFKA_DELIVERY_SERVICE_PASSWORD`.
Mount only the CA certificate at `KAFKA_SSL_CA_FILE`; no client certificate or
client private key is needed.

Kafka authorization is deny-by-default. The
`scripts/start-kafka-container.sh` startup script uses the administrator SCRAM
user to grant the delivery service only the permissions it needs:

```sh
kafka-acls.sh --bootstrap-server kafka:9092 \
  --command-config /etc/kafka/secrets/admin-client.properties \
  --add --allow-principal User:delivery-service \
  --operation READ --operation DESCRIBE \
  --topic delivery.offer.created.v1

kafka-acls.sh --bootstrap-server kafka:9092 \
  --command-config /etc/kafka/secrets/admin-client.properties \
  --add --allow-principal User:delivery-service \
  --operation READ --operation DESCRIBE \
  --group delivery-service

kafka-acls.sh --bootstrap-server kafka:9092 \
  --command-config /etc/kafka/secrets/admin-client.properties \
  --add --allow-principal User:delivery-service \
  --operation WRITE --operation DESCRIBE \
  --topic delivery. --resource-pattern-type prefixed
```

The matching service uses a separate `matching-service` principal with READ
access to `delivery.requested.v1`, consumer-group access to
`delivery-matching`, and WRITE access to
`delivery.partner_notifications.v1`. Run
`scripts/configure-kafka-acls.sh` after creating both SCRAM users.

The Kafka broker uses the mounted
`/etc/kafka/secrets/broker.keystore.jks` file. Set
`KAFKA_KEYSTORE_PASSWORD`, `KAFKA_KEY_PASSWORD`,
`KAFKA_BROKER_SASL_USERNAME`, `KAFKA_BROKER_SASL_PASSWORD`, and
`KAFKA_ADMIN_SASL_USERNAME` in the Kafka container environment. The broker
certificate must include `kafka` in its subject alternative names.

SCRAM credentials must exist in the KRaft metadata before clients connect.
When initializing a new cluster, the Kafka entrypoint formats the storage
with the broker, admin, UI, and delivery-service credentials. Keep the
passwords in your secret manager:

```sh
kafka-storage.sh format --standalone \
  --config /mnt/shared/config/server.properties \
  --cluster-id "$(kafka-storage.sh random-uuid)" \
  --add-scram "SCRAM-SHA-512=[name=${KAFKA_BROKER_SASL_USERNAME},password=${KAFKA_BROKER_SASL_PASSWORD}]"

kafka-configs.sh --bootstrap-server kafka:9092 \
  --command-config /etc/kafka/secrets/admin-client.properties \
  --alter --add-config \
  'SCRAM-SHA-512=[password=delivery-service-password]' \
  --entity-type users --entity-name delivery-service
```

The Kafka consumer continuously waits for messages on
`KAFKA_CONSUMER_TOPIC`. It persists each valid, previously unprocessed event in
the ORM-managed `consumed_messages` table inside a database transaction, then
commits the Kafka offset. Duplicate event IDs are ignored safely.

This is a background processor, not a delivery Web API. It consumes
`delivery.offer.created.v1` messages containing `delivery_id`, `customer_id`,
`pickup_address`, and `dropoff_address`. For each new event it geocodes both
addresses with Nominatim, writes the delivery and its
`delivery.requested.v1` outbox event in one transaction, and records the
consumed event for idempotency. The background publisher then publishes the
outbox event to Kafka and marks the row as published.

Partner matching runs independently in `matching_service`. The delivery
worker only consumes offer-created events and publishes `delivery.requested.v1`.

## Matching service

Build and start the matching worker separately:

```sh
docker build -t matching-service:latest -f ../matching_service/Dockerfile ../matching_service
../scripts/start-matching-service-container.sh
```

The matching worker consumes `delivery.requested.v1` as group
`delivery-matching`, uses PostGIS to select available partners with a fresh
location within one mile. It first uses Uber H3 (`H3_RESOLUTION`, default 9)
and a configurable `grid_disk` search (`H3_SEARCH_K`, default 8) to generate
candidates, then uses PostGIS for the exact pickup distance check. It also
requires each partner's home address to be within two miles of the requestor's
home address. It persists notifications, and publishes
`delivery.partner_notifications.v1` through its outbox. It authenticates as
`KAFKA_MATCHING_SASL_USERNAME` (default `matching-service`), separate from the
delivery worker credentials.

## Run locally

```sh
pip install -r requirements.txt
python -m main
```

Events are published from `outbox_events` and retried when Kafka is
unavailable. In production, add authentication and authorization at the edge,
use a properly authenticated geocoder/proxy, enforce TLS and network policies,
and use a migration tool for schema changes.
