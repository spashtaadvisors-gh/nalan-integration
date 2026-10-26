# Location Service

The Location Service consumes location events from the `partner-location`
Kafka topic and maintains each delivery partner's latest position in Redis GEO.
It uses the Kafka record key as `delivery_partner_id` and expects each JSON
value to contain `partnerId`, `latitude`, `longitude`, and an RFC3339
`timestamp`. The Kafka key and payload `partnerId` must identify the same
partner.

The GEO index key defaults to `routerunner:partners:locations`, with the
partner UUID as its member and longitude/latitude as its coordinates. The
service also writes the latest timestamp to the Redis hash
`partner-location-updated-at`. These two writes are atomic. The timestamp is
stored as a fixed-precision UTC RFC3339 string so out-of-order messages,
including timestamps within the same millisecond, cannot move a location
backward. Messages are acknowledged in Kafka only after the Redis operation
succeeds; equal or older timestamps are ignored and safely acknowledged.
Existing freshness entries stored as Unix milliseconds are compared in their
original millisecond format before being upgraded to the precise timestamp.

The service also accepts `POST /location` on its private HTTP listener
(`LISTEN_ADDR`, default `:8081`). The public mobile route is
`POST /api/partners/me/location` on the WebSocket Gateway, with a JSON body
containing `latitude` and `longitude`. The gateway forwards the bearer token;
the Location Service hashes it and validates the active session, trusted
device, and `driver` profile in PostgreSQL. Partner identity and the update
timestamp are derived by the service, not accepted from the client. HTTP pings
use the same atomic Redis upsert and timestamp ordering as Kafka events.

## Configuration

Required:

```text
DATABASE_URL
KAFKA_LOCATION_SERVICE_USERNAME
KAFKA_LOCATION_SERVICE_PASSWORD
```

Optional:

```text
LISTEN_ADDR=:8081
REDIS_URL=redis://redis:6379/0
REDIS_PARTNER_GEO_KEY=routerunner:partners:locations
REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY=partner-location-updated-at
KAFKA_ENDPOINT=kafka:9092
KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt
KAFKA_LOCATION_CONSUMER_GROUP=location-service
```

Kafka connections use SASL_SSL with SCRAM-SHA-512. The worker runs continuously:
temporary Redis write, Kafka fetch, and Kafka commit failures are logged and
retried with bounded exponential backoff. A valid event is not committed until
its Redis upsert succeeds. Invalid events are logged with their topic,
partition, and offset, then committed so one poison message cannot block later
partners' updates. Shutdown via SIGINT or SIGTERM cancels retries and closes
the worker cleanly.

## Build and run

```sh
docker build --tag location-service:latest --file Docker/location-service.Dockerfile location_service
```

Use `scripts/start-location-service.sh` to launch the service in the
`routerunner-net` Docker network.
