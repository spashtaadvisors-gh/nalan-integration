# Notification Service

The notification worker consumes `delivery-events` with the
`delivery-notifications` consumer group. It routes these event types to the
user's currently connected mobile WebSocket sessions:

| Event | Recipient | Gateway endpoint |
| --- | --- | --- |
| `OfferSentToPartner` | `partnerUserId` from the event | `POST /offers` |
| `DeliveryAssigned` | `partnerUserId` from the event | `POST /delivery` |
| `ItemPickedUp` | Delivery customer | `POST /delivery` |
| `PartnerArrivedAtDropoff` | Delivery customer | `POST /delivery` |
| `ItemDelivered` | Delivery customer | `POST /delivery` |
| `DeliveryCancelled` | Delivery customer | `POST /delivery` |
| `DeliveryFailed` | Delivery customer | `POST /delivery` |

Delivery events carry `customer_id` and `delivery_partner_id`; the worker uses
the appropriate field for each notification and does not query PostgreSQL. The
original event JSON is passed to the mobile client.

The worker looks up user connection IDs in Redis using
`<REDIS_CONNECTION_PREFIX>:user:<user_id>`, then reads
`<REDIS_CONNECTION_PREFIX>:connection:<connection_id>` to obtain the session's
`user_id` and owning `gateway_url`. It posts to every active connection via
that gateway. The gateway URL is stored with the connection record so
multi-instance deployments can route directly to the connection owner.

Operational Kafka, Redis, PostgreSQL, and gateway HTTP failures are retried
with bounded backoff without committing the Kafka offset. If the recipient has
no active connection, the event is retried until a connection is available,
as required by the notification delivery policy. Unsupported events are
committed without notification. Malformed supported events are logged and
committed to prevent a poison message from blocking the topic.

## Configuration

Required:

```text
KAFKA_NOTIFICATION_SERVICE_USERNAME
KAFKA_NOTIFICATION_SERVICE_PASSWORD
NOTIFICATION_TLS_CERT_FILE
NOTIFICATION_TLS_KEY_FILE
GATEWAY_TLS_CA_FILE
```

Optional:

```text
REDIS_URL=redis://redis:6379/0
REDIS_CONNECTION_PREFIX=routerunner:ws
KAFKA_ENDPOINT=kafka:9092
KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt
KAFKA_NOTIFICATION_CONSUMER_GROUP=delivery-notifications
GATEWAY_TLS_SERVER_NAME=websocket-gateway
```

Kafka connections use SASL_SSL with SCRAM-SHA-512. Gateway calls use mutual TLS:
the worker presents its client certificate and validates gateway certificates
against `GATEWAY_TLS_CA_FILE`. The worker certificate must chain to the CA
configured by `NOTIFICATION_CLIENT_CA_FILE` on the gateway and identify
`notification-service` by default.

## Build and run

```sh
docker build --tag notification-service:latest --file Docker/notification-service.Dockerfile notification_service
```

Use `scripts/start-notification-service.sh` to run the service in
`routerunner-net`.
