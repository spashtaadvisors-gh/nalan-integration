# Delivery service

The delivery service is a Gin-based Go HTTPS API. `POST /delivery` accepts
requests only over mutual TLS from the websocket gateway. The gateway's
certificate must be signed by the configured client CA and identify the
configured gateway DNS name. The service validates the requesting user and
role headers, then inserts the delivery and its `DeliveryRequested` outbox
event in one PostgreSQL transaction. The event payload includes `eventType` so
consumers of `delivery-events` can route it.

Only callers with the `customer` role may create a delivery. `X-User-Id` must
be a UUID present in `users.user_id`. Partner milestone reports require the
`delivery_partner` role and must come from the partner assigned to that
delivery. The success response is returned directly to the gateway on the
same HTTPS request after the transaction commits.

## Configuration

The service requires these environment variables:

```text
DATABASE_URL
```

Optional settings:

```text
LISTEN_ADDR=:8443
GATEWAY_CLIENT_DNS_NAME=websocket-gateway
```

At startup, the service loads its server certificate from
`/run/secrets/tls-cert`, its private key from `/run/secrets/tls-key`, and the
gateway client CA certificate from `/run/secrets/gateway-cert`. These files
must be mounted into the container; they are not packaged in the image. The
`scripts/start-delivery-service.sh` launcher mounts the locally generated
certificates there and accepts host paths through
`DELIVERY_TLS_CERTIFICATE_PATH`, `DELIVERY_TLS_PRIVATE_KEY_PATH`, and
`GATEWAY_CLIENT_CA_PATH`. The gateway client certificate's DNS subject
alternative name must match `GATEWAY_CLIENT_DNS_NAME`.

## Request

```http
POST /delivery
Content-Type: application/json
X-User-Id: <user UUID>
X-User-Roles: customer
```

The JSON body contains `pickup` and `dropoff` contact details and addresses,
including latitude and longitude. The service returns `201 Created` with the
new delivery ID and `REQUESTED` status. Invalid requests receive a `4xx`
response; database failures receive `500`.

## Partner delivery milestones

`POST /delivery/{delivery_id}/milestones` accepts authenticated reports from
the assigned partner over gateway mutual TLS:

```http
POST /delivery/<delivery UUID>/milestones
Content-Type: application/json
X-User-Id: <assigned partner UUID>
X-User-Roles: delivery_partner

{"eventType":"PartnerArrivedAtPickup"}
```

Supported events, in order, are `PartnerArrivedAtPickup`, `ItemPickedUp`,
`PartnerArrivedAtDropoff`, and `ItemDelivered`. `DeliveryFailed` may be
reported while the delivery is `ASSIGNED` or `PICKED_UP`. Pickup and delivered
reports update the delivery status and their respective timestamps; arrival
events advance milestone history without changing the status. Each accepted
milestone is audited and written to `outbox_events` in the same transaction as
any delivery-state change. Repeating an already recorded milestone is
idempotent. Invalid transitions or reports from a non-assigned partner return
`409 Conflict`.

The Outbox Service publishes delivery lifecycle event types, including these
milestones, to Kafka's `delivery-events` topic.

## Build and run

Build the image from the repository root:

```sh
docker build \
  --tag delivery-service:latest \
  --file Docker/delivery-service.Dockerfile \
  delivery_service
```

The container listens on port `8443`. Generate the local self-signed
certificates with `scripts/generate-mtls-certs.sh` before using the launcher.
The database tables are managed externally; the service uses GORM entities
but does not automatically create or alter the schema.

The launcher runs the service as the host user so it can read the mounted
private key.
