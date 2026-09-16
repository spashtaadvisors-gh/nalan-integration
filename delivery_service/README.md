# Delivery service

FastAPI service for creating, assigning, and progressing deliveries. It uses
PostgreSQL with SQLAlchemy async ORM, GeoAlchemy2 for PostGIS locations, a
transactional outbox, Nominatim for address geocoding, and Kafka for events.

## Configuration

The worker reads these environment variables:

```text
KAFKA_ENDPOINT=kafka:9092
KAFKA_CONSUMER_TOPIC=delivery.requested.v1
KAFKA_CONSUMER_GROUP=delivery-service
KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt
KAFKA_SASL_USERNAME=delivery-service
KAFKA_SASL_PASSWORD=******
DATABASE_URL=postgresql+asyncpg://appuser:routerunneruser@postgres:5432/routerunner
```

Kafka access uses `SASL_SSL` with `SCRAM-SHA-512`. The broker certificate is
used for TLS server authentication; the delivery service authenticates with
`KAFKA_SASL_USERNAME` and `KAFKA_SASL_PASSWORD`. Mount only the CA certificate
at `KAFKA_SSL_CA_FILE`; no client certificate or client private key is needed.

Kafka authorization is deny-by-default. After Kafka starts, use an
administrator SCRAM user to grant the delivery service only the permissions
it needs:

```sh
kafka-acls.sh --bootstrap-server kafka:9092 \
  --command-config /etc/kafka/secrets/admin-client.properties \
  --add --allow-principal User:delivery-service \
  --operation READ --operation DESCRIBE \
  --topic delivery.requested.v1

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

The Kafka broker uses the mounted
`/etc/kafka/secrets/broker.keystore.jks` file. Set
`KAFKA_KEYSTORE_PASSWORD`, `KAFKA_KEY_PASSWORD`,
`KAFKA_BROKER_SASL_USERNAME`, `KAFKA_BROKER_SASL_PASSWORD`, and
`KAFKA_ADMIN_SASL_USERNAME` in the Kafka container environment. The broker
certificate must include `kafka` in its subject alternative names.

SCRAM credentials must exist in the KRaft metadata before clients connect.
When initializing a new cluster, format the storage with the broker
credential, then create the delivery-service credential with
`kafka-configs.sh`. Keep the passwords in your secret manager:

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

This is a strict background processor. It has no delivery command endpoints;
delivery requests and status commands must be published to Kafka by upstream
services. The `/health` endpoint is retained for container health checks.

## Run locally

```sh
pip install -r requirements.txt
uvicorn main:app --reload
```

## API

```text
POST  /deliveries
POST  /deliveries/{delivery_id}/accept
PATCH /deliveries/{delivery_id}/status
GET   /health
```

Events are published from `outbox_events` and retried when Kafka is
unavailable. In production, add authentication and authorization at the edge,
use a properly authenticated geocoder/proxy, enforce TLS and network policies,
and use a migration tool for schema changes.
