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

The gateway posts the request to the Delivery Service's `/delivery` endpoint
over TLS, setting `X-User-Id` from the authenticated mobile session
(never from the message). A successful creation is returned to that socket as
`{"type":"delivery.created","delivery_id":"...","status":"REQUESTED"}`;
validation failures return an `error` message.

Authenticated delivery partners can report pickup and delivery milestones on
the same WebSocket:

```json
{"type":"delivery.arrived_at_pickup","delivery_id":"<delivery UUID>"}
{"type":"delivery.pickedup","delivery_id":"<delivery UUID>"}
{"type":"delivery.arrived_at_dropoff","delivery_id":"<delivery UUID>"}
{"type":"delivery.delivered","delivery_id":"<delivery UUID>"}
```

The pickup type may also be sent as `delivery.picked_up`.
Report arrival at pickup before pickup, and arrival at dropoff before delivery.

The gateway maps these messages to their corresponding delivery milestones and
posts them to `/delivery/{delivery_id}/milestones` over TLS. It uses the
authenticated WebSocket user's ID as `X-User-Id` and sends the
`delivery_partner` role; the Delivery Service verifies that this user is the
delivery's assigned partner and that milestones are reported in order.
Successful reports return a `delivery.milestone.updated` message. Reports
rejected by the Delivery Service return an `error` message.

## Console WebSocket simulator

The console simulator connects to `/ws`, prints every text or binary message
received, and sends each non-empty line typed into the console as a WebSocket
text message. Pass a valid Mobile Auth access token with `-token`:

```sh
cd websocket_gateway
go run ./cmd/ws-simulator -token '<valid access token>' -url wss://localhost:8445/ws -insecure
```

Run separate simulator processes with each account's token to connect as a
user and a driver at the same time.

`-insecure` skips TLS certificate verification and should only be used for
local development. To verify the gateway certificate instead, use
`-ca /path/to/gateway-ca.pem`. Set `WS_GATEWAY_URL` to change the default URL,
or pass `-url` directly. The simulator handles Gateway ping frames so the
connection remains active; press Ctrl-D to disconnect. Enter raw JSON messages,
for example:

```json
{"type":"delivery.arrived_at_pickup","delivery_id":"<delivery UUID>"}
{"type":"delivery.pickedup","delivery_id":"<delivery UUID>"}
```

Redis stores each connection at
`<REDIS_CONNECTION_PREFIX>:connection:<connection_id>`, with user and session
sorted-set indexes at `<prefix>:user:<user_id>` and
`<prefix>:session:<device_session_id>`. Connection records expire after 120
minutes and are refreshed by WebSocket pong heartbeats every 25 seconds.
Connections are removed from Redis when the socket closes; stale index members
are pruned during lookups.

Each connection record also stores `gateway_url`, the HTTPS origin of the
gateway instance that owns the socket. The notification worker uses this field
to route a notification to the correct instance. Configure
`GATEWAY_INSTANCE_URL` to the instance's reachable internal HTTPS origin.

`POST /offers` and `POST /delivery` accept notification calls over TLS. Each
request identifies a `connectionId` and `userId`; the gateway checks that pair
against the live Redis registry and writes the supplied JSON message to that
socket.

## Configuration

Required environment variables:

- `DATABASE_URL`
- `REDIS_URL`
- `TLS_CERT_FILE`
- `TLS_KEY_FILE`
- `GATEWAY_INSTANCE_URL` (required HTTPS origin, for example
  `https://websocket-gateway:8443`)

Optional environment variables:

- `LISTEN_ADDR` (default `:8443`)
- `REDIS_CONNECTION_PREFIX` (default `routerunner:ws`)
- `DELIVERY_SERVICE_URL` (default `https://delivery-service:8443`; HTTPS origin
  or its `/delivery` endpoint)
- `MOBILE_AUTH_SERVICE_URL` (default `http://mobile-auth-service:8080`;
  reachable only on the internal service network)
- `LOCATION_SERVICE_URL` (default `http://location-service:8081`;
  reachable only on the internal service network)
- `WEBSOCKET_ALLOWED_ORIGINS` (comma-separated exact origins; requests without
  an `Origin` header are allowed for native clients)

Gateway calls to the Delivery Service use TLS encryption without validating
the Delivery Service's server certificate. The gateway's certificate and key
are used only to serve TLS to clients.

## Run

```sh
go test ./...
go run .
```

For container deployment, start `mobile-auth-service` and `location-service`
before starting the gateway so their internal DNS names resolve on
`routerunner-net`. The mobile app
should set the shared API client's `setBaseUrl()` to the gateway's public HTTPS
origin; the generated auth/profile/location API methods already use the gateway
paths.

Generate local certificates before launching the container with
`scripts/generate-tls-certs.sh --out-dir /home/settiy`. The launcher mounts the gateway certificate
and key from `/home/settiy/websocket-gateway.crt` and
`/home/settiy/websocket-gateway.key` by default; override these host paths with
`WEBSOCKET_GATEWAY_TLS_CERTIFICATE_PATH` and
`WEBSOCKET_GATEWAY_TLS_PRIVATE_KEY_PATH`.

The container build and launchers are available through
`Docker/websocket-gateway.Dockerfile` and `scripts/start-websocket-gateway.sh`.
