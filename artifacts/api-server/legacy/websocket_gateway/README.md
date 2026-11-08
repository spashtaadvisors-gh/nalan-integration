# WebSocket Gateway

The gateway maintains authenticated, persistent mobile WebSocket connections
and indexes their live metadata in Redis.

The gateway also exposes the mobile-auth and profile REST routes. It forwards
those requests to the private Mobile Auth Service; mobile clients should use
the gateway's public HTTPS origin for their API base URL.

## Endpoints

- `GET /ws`: upgrades a connection authenticated with
  `Authorization: Bearer <mobile access token>`.
- `GET /healthz`: checks PostgreSQL and Redis availability.
- `POST /api/partners/me/location`: proxies a delivery partner location ping
  to the private Location Service.

The gateway proxies `POST /api/mobile/auth/start`,
`POST /api/mobile/auth/verify`, `POST /api/mobile/auth/logout`,
`GET /api/profiles/me`, and `PUT /api/profiles/me` to the Mobile Auth Service.
Request bodies are limited to 16 KiB. Bearer authorization is forwarded for
profile operations; client-supplied user, role, and forwarded-IP headers are
removed. The gateway sets the observed connection IP for rate limiting. Keep
the auth service private on the internal service network.

The location endpoint accepts `{"latitude": <number>, "longitude": <number>}`
and forwards the bearer token to the Location Service. Client-supplied identity
and forwarded headers are removed. The Location Service validates that token
and the user's `driver` profile before updating Redis.

Tokens are SHA-256 hashed and looked up in `mobile_sessions`; the gateway
rejects expired/revoked sessions and sessions whose trusted device has been
revoked. User and session identifiers always come from PostgreSQL, not from
client-supplied data. A successful WebSocket sends a
`connection.established` JSON message containing the gateway-generated
`connection_id`.

Authenticated mobile clients can create deliveries over the WebSocket by
sending a `delivery.request` message containing the Delivery Service request:

```json
{
  "type": "delivery.request",
  "request": {
    "pickup": { "...": "..." },
    "dropoff": { "...": "..." }
  }
}
```

The gateway posts the request to the Delivery Service's `/delivery` endpoint,
setting `X-User-Id` from the authenticated mobile session (never from the
message). Internal mTLS is enabled by default. The local Docker launcher uses
private HTTP on the Docker network and authenticates with
`GATEWAY_DELIVERY_TOKEN` unless `AUTH_OFF_LOCAL_MODE=true`. In auth-off mode,
the gateway uses the configured `LOCAL_TEST_USER_ID` as the socket identity.
A successful creation is returned to that socket as
`{"type":"delivery.created","delivery_id":"...","status":"REQUESTED"}`;
validation failures return an `error` message.

Authenticated delivery partners can report pickup and delivery milestones on
the same WebSocket:

```json
{"type":"delivery.pickedup","delivery_id":"<delivery UUID>"}
{"type":"delivery.delivered","delivery_id":"<delivery UUID>"}
```

The pickup type may also be sent as `delivery.picked_up`.

The gateway maps these messages to `ItemPickedUp` and `ItemDelivered` and posts
them to `/delivery/{delivery_id}/milestones`. It uses the authenticated
WebSocket user's ID as `X-User-Id` and sends the
`delivery_partner` role; the Delivery Service verifies that this user is the
delivery's assigned partner. Successful reports return a
`delivery.milestone.updated` message. Reports rejected by the Delivery
Service return an `error` message.

Redis stores each connection at
`<REDIS_CONNECTION_PREFIX>:connection:<connection_id>`, with user and session
sorted-set indexes at `<prefix>:user:<user_id>` and
`<prefix>:session:<device_session_id>`. Connection records expire after 90
seconds and are refreshed by WebSocket pong heartbeats every 25 seconds.
Connections are removed from Redis when the socket closes; stale index members
are pruned during lookups.

Each connection record also stores `gateway_url`, the HTTPS origin of the
gateway instance that owns the socket. The notification worker uses this field
to route a notification to the correct instance. Configure
`GATEWAY_INSTANCE_URL` to the instance's reachable internal HTTPS origin.

`POST /offers` and `POST /delivery` accept calls from the notification service.
By default, the gateway requires its verified client certificate. In local
Docker mode, it requires `NOTIFICATION_SERVICE_TOKEN` over HTTPS instead, unless
`AUTH_OFF_LOCAL_MODE=true`.
Each request identifies a `connectionId` and `userId`; the gateway checks that
pair against the live Redis registry and writes the supplied JSON message to
that socket.

## Configuration

Required environment variables:

- `DATABASE_URL`
- `REDIS_URL`
- `TLS_CERT_FILE`
- `TLS_KEY_FILE`
- `GATEWAY_INSTANCE_URL` (required HTTPS origin, for example
  `https://websocket-gateway:8443`)
- `INTERNAL_MTLS_ENABLED` (default `true`; local Docker sets this to `false`)
- `AUTH_OFF_LOCAL_MODE` (default `false`; requires `APP_ENV=development`)
- `LOCAL_TEST_USER_ID` (existing user UUID; required in auth-off mode)
- `GATEWAY_DELIVERY_TOKEN` and `NOTIFICATION_SERVICE_TOKEN` (required when
  internal mTLS is disabled and auth-off mode is not enabled)

Optional environment variables:

- `LISTEN_ADDR` (default `:8443`)
- `REDIS_CONNECTION_PREFIX` (default `routerunner:ws`)
- `NOTIFICATION_CLIENT_DNS_NAME` (default `notification-service`)
- `DELIVERY_SERVICE_URL` (default `https://delivery-service:8443` with mTLS,
  or `http://delivery-service:8080` in local Docker mode)
- `DELIVERY_SERVICE_CA_FILE` (default
  `/usr/local/share/ca-certificates/delivery-service-ca.crt`)
- `MOBILE_AUTH_SERVICE_URL` (default `http://mobile-auth-service:8080`;
  reachable only on the internal service network)
- `LOCATION_SERVICE_URL` (default `http://location-service:8081`;
  reachable only on the internal service network)
- `WEBSOCKET_ALLOWED_ORIGINS` (comma-separated exact origins; requests without
  an `Origin` header are allowed for native clients)

The gateway's public HTTPS certificate and private key are mounted at runtime;
they are not included in the image. Internal service CA files are used only
when internal mTLS is enabled. Local Docker mode uses HTTPS only for the
public gateway listener and does not load internal service certificates. Its
host port is bound to loopback by the launcher; see
[local Docker service security](../docs/local-docker-mode.md).

## Run

### Delivery recovery

`GET /api/deliveries` requires the same bearer session as mobile commands.
The response is `{ "deliveries": [...] }`, a full replacement list of the
authenticated customer's orders or the authenticated driver's assignments.
Identity and role come from authentication and `profiles`, never query inputs.
Other roles receive 403; authentication and database failures do not return an
empty successful snapshot. Responses are marked `Cache-Control: no-store`.

Each record includes `id`, `status`, `createdAt`, `pickup`, `dropoff`,
`arrivedPickup`, and `arrivedDropoff`. Arrival flags come from persisted milestone
audits in the same database statement as delivery status. Terminal deliveries
remain in this snapshot so a client can reconcile completion missed offline;
the driver dashboard removes them from active work.

The mobile client replaces local delivery state on mount, on the
`connection.established` acknowledgement (after gateway registration), after
notifications, when foregrounded, and every 30 seconds. Events that arrive
during a read cause another read instead of installing the older result.
This is state-based missed-event recovery, not replay of every notification.
Offer replay is not part of the delivery snapshot contract.

```sh
go test ./...
go run .
```

### Isolated gateway regression checks

Run from this directory with Go 1.26 or newer:

```sh
go mod verify
go test -race ./...
go vet ./...
go build -o /tmp/routerunner-websocket-gateway .
```

These checks do not need Compose, certificates, PostgreSQL, or an external
Redis server. SQL test connectors check authenticated profile lookup;
miniredis exercises the Redis client's SET/GETDEL protocol and advances the
ticket expiry clock without sleeping. HTTP and WebSocket tests use local test
servers. Coverage includes command role enforcement, downstream failures,
ticket authentication, hashed storage, expiry, replay, and concurrent redemption.
This does not replace full-stack verification against deployed services.

The legacy modules already pin pgx v5.12.0 and Go 1.26, replacing the blocked
pgx v5.5.5 dependency. Keep normal module checksum and package firewall checks
enabled; do not restore the vulnerable pin to work around download failures.

For container deployment, start `mobile-auth-service` and `location-service`
before starting the gateway so their internal DNS names resolve on
`routerunner-net`. The mobile app
should set the shared API client's `setBaseUrl()` to the gateway's public HTTPS
origin; the generated auth/profile/location API methods already use the gateway
paths.

The container build and launchers are available through
`Docker/websocket-gateway.Dockerfile` and `scripts/start-websocket-gateway.sh`.
