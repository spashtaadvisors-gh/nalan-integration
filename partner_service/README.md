# Partner service

The partner service consumes JSON location events from `partner.location.v1`,
validates the coordinates and event fields, derives an H3 cell, then uses its
SQLAlchemy ORM mapping and an async session to upsert the latest location into
PostgreSQL's `delivery_partner_locations` table. The upsert ignores events
older than the stored `captured_at` value. The required database `sequence`
column is populated from the event timestamp in microseconds.

## Event fields

Each Kafka message value must be a JSON object with:

```json
{
  "partner_id": "uuid",
  "latitude": 37.7749,
  "longitude": -122.4194,
  "captured_at": "2026-09-26T12:00:00Z",
  "is_available": true
}
```

Invalid events are logged and skipped. A valid event is committed to Kafka
only after its database upsert succeeds; database failures leave the message
uncommitted for retry.

## Configuration

The worker reads `DATABASE_URL`, `KAFKA_PARTNER_SERVICE_USERNAME`, and
`KAFKA_PARTNER_SERVICE_PASSWORD`. Optional settings include `KAFKA_ENDPOINT`
(default `kafka:9092`), `KAFKA_CONSUMER_TOPIC` (default
`partner.location.v1`), `KAFKA_CONSUMER_GROUP` (default `partner-service`),
`KAFKA_SSL_CA_FILE` (default `/run/secrets/kafka/ca.crt`), and
`H3_RESOLUTION` (default `7`). H3 uses discrete resolutions rather than mile
units; resolution 7 has an average cell-edge length of about 1.22 km
(0.76 miles), the closest resolution to a one-mile cell edge. Keep this
setting the same in `partner_service` and `matching_service`. Matching's
one-mile radius remains an exact distance filter, independent of H3 cell size.

Kafka authentication uses SASL_SSL with SCRAM-SHA-512. The partner-service
principal requires READ and DESCRIBE access to `partner.location.v1` and
consumer-group access to `partner-service`; configure it with
`scripts/configure-kafka-acls.sh`.
