# Outbox service

`outbox-service` runs as a background worker and continuously polls the
PostgreSQL `outbox_events` table for rows with
`published = false`. It publishes each event payload to its Kafka topic, using
`aggregate_id` as the Kafka key. Delivery lifecycle events (including
`DeliveryRequested`, assignment, and partner milestones) are published to
`delivery-events`; other event types are published to a topic of the same
name. A row is marked published and
receives `published_at` only after Kafka acknowledges the message. The publish
and database update use a row-locking transaction with `SKIP LOCKED` so
multiple worker instances can share the queue.
The worker immediately reads another batch when it publishes events, and waits
for `OUTBOX_POLL_INTERVAL` when there are no events or when a batch fails.
Transient database or Kafka failures are logged and retried until the worker
receives SIGINT or SIGTERM.

Delivery is at least once: if Kafka accepts an event but the database
transaction fails before it commits, that event may be published again.
Consumers should deduplicate using `event_id` in the payload.

## Configuration

Required:

```text
DATABASE_URL
KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME
KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD
```

Optional:

```text
KAFKA_ENDPOINT=kafka:9092
OUTBOX_POLL_INTERVAL=2s
OUTBOX_BATCH_SIZE=50
```

Kafka connections use SASL_SSL with SCRAM-SHA-512 and verify the broker
certificate using the CA file mounted at `/run/secrets/kafka-cert`. The
launcher mounts it there from `KAFKA_CA_CERTIFICATE_PATH` (default:
`/home/settiy/kafka-broker_pubk.crt`). The outbox principal is authorized to
write to and describe topics under the `delivery.` prefix and the
`delivery-events` topic. Configure broker credentials and ACLs with
`scripts/start-kafka-container.sh` and `scripts/configure-kafka-acls.sh`.
Pre-create the event topics with `scripts/create-kafka-topics.py` before
starting the worker.

Build from the repository root:

```sh
docker build \
  --tag outbox-service:latest \
  --file Docker/outbox-service.Dockerfile \
  outbox_service
```

Use `scripts/start-outbox-service.sh` to run the service with the read-only
Kafka CA mount and configured database URL.
