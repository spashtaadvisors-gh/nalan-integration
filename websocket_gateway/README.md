# WebSocket Gateway

The gateway maintains authenticated, persistent mobile WebSocket connections
and indexes their live metadata in Redis.

## Endpoints

- `GET /ws`: upgrades a connection authenticated with
  `Authorization: Bearer <mobile access token>`.
- `GET /healthz`: checks PostgreSQL and Redis availability.

Tokens are SHA-256 hashed and looked up in `mobile_sessions`; the gateway
rejects expired/revoked sessions and sessions whose trusted device has been
revoked. User and session identifiers always come from PostgreSQL, not from
client-supplied data. A successful WebSocket sends a
`connection.established` JSON message containing the gateway-generated
`connection_id`.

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

`POST /offers` and `POST /delivery` accept calls only from the notification
service's verified client certificate. Each request identifies a
`connectionId` and `userId`; the gateway checks that pair against the live
Redis registry and writes the supplied JSON message to that socket.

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
- `NOTIFICATION_CLIENT_DNS_NAME` (default `notification-service`)
- `WEBSOCKET_ALLOWED_ORIGINS` (comma-separated exact origins; requests without
  an `Origin` header are allowed for native clients)

The notification service CA is bundled in the image and loaded directly from
`/usr/local/share/ca-certificates/notification-service-ca.crt` at startup.

## Run

```sh
go test ./...
go run .
```

The container build and launcher are available through
`Docker/websocket-gateway.Dockerfile` and `scripts/start-websocket-gateway.sh`.
