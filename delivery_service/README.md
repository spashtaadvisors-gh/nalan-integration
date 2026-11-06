# Delivery service

The delivery service is a Gin-based Go API. In the default deployment mode,
`POST /delivery` accepts requests only over mutual TLS from the websocket
gateway. The gateway certificate must be signed by the configured client CA and
identify the configured gateway DNS name.

The local Docker launcher serves HTTP only on the private Docker network. By
default it still requires `GATEWAY_DELIVERY_TOKEN`. For single-host testing,
`AUTH_OFF_LOCAL_MODE=true` disables service authentication; request validation
and user/role/ownership checks remain enabled. The service inserts the delivery
and its `DeliveryRequested` outbox event in one PostgreSQL transaction. The
event payload includes `eventType` so consumers of `delivery-events` can route
it.

Only callers with the `customer` role may create a delivery. `X-User-Id` must
be a UUID present in `users.user_id`. Partner milestone reports require the
`delivery_partner` role and must come from the partner assigned to that
delivery. The success response is returned directly to the gateway after the
transaction commits.

## Configuration

The service requires these environment variables:

```text
DATABASE_URL
```

Optional settings:

```text
LISTEN_ADDR=:8443
GATEWAY_CLIENT_DNS_NAME=websocket-gateway
INTERNAL_MTLS_ENABLED=true
```

Set `INTERNAL_MTLS_ENABLED=false` for the local Docker HTTP mode. Unless
`AUTH_OFF_LOCAL_MODE=true`, `GATEWAY_DELIVERY_TOKEN` is required. Auth-off mode
also requires `APP_ENV=development` and `LOCAL_TEST_USER_ID` in the gateway
configuration; see [local Docker service security](../docs/local-docker-mode.md).
The launcher listens on port `8080` without publishing the service port to the
host.

When internal mTLS is enabled, the service loads its server certificate from
`/run/secrets/tls-cert`, its private key from `/run/secrets/tls-key`, and the
gateway client CA certificate from `/run/secrets/gateway-cert`. These files
must be mounted into the container; they are not packaged in the image. The
local Docker launcher does not mount or use these internal service
certificates.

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
the assigned partner. The gateway is authenticated with mTLS by default or
with the configured bearer token in local Docker mode:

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

The default TLS listener uses port `8443`. The local Docker launcher uses
private HTTP on port `8080`; only the gateway should call it on the Docker
network. Generate the gateway's separate public HTTPS certificate with
`bash scripts/generate-gateway-tls-cert.sh`.
The database tables are managed externally; the service uses GORM entities
but does not automatically create or alter the schema.

The local launcher runs the service as the host user and does not publish its
HTTP port.
