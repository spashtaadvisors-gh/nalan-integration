# Delivery service

The delivery service is a Gin-based Go HTTPS API. `POST /delivery` accepts
requests only over mutual TLS from the websocket gateway. The gateway's
certificate must be signed by the configured client CA and identify the
configured gateway DNS name. The service validates the requesting user and
role headers, then inserts the delivery and its `DeliveryRequested` outbox
event in one PostgreSQL transaction. The event payload includes `eventType` so
consumers of `delivery-events` can route it.

Only callers with the `customer` role may create a delivery. `X-User-Id` must
be a UUID present in `users.user_id`. The success response is returned directly
to the gateway on the same HTTPS request after the transaction commits.

## Configuration

The service requires these environment variables:

```text
DATABASE_URL
TLS_CERT_FILE
TLS_KEY_FILE
TLS_CLIENT_CA_FILE
```

Optional settings:

```text
LISTEN_ADDR=:8443
GATEWAY_CLIENT_DNS_NAME=websocket-gateway
```

`TLS_CERT_FILE` and `TLS_KEY_FILE` are the delivery service's server identity.
`TLS_CLIENT_CA_FILE` must contain the CA that issues the websocket gateway's
client certificate. The gateway client certificate's DNS subject alternative
name must match `GATEWAY_CLIENT_DNS_NAME`.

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

## Build and run

Build the image from the repository root:

```sh
docker build \
  --tag delivery-service:latest \
  --file Docker/delivery-service.Dockerfile \
  delivery_service
```

The container listens on port `8443`. Use `scripts/start-delivery-service.sh`
to run it with the required read-only TLS mounts. Set
`DELIVERY_TLS_CERTIFICATE_PATH`, `DELIVERY_TLS_PRIVATE_KEY_PATH`, and
`GATEWAY_CLIENT_CA_PATH` to the corresponding host file paths. The database
tables are managed externally; the service uses GORM entities but does not
automatically create or alter the schema.

The start script runs the process as the owner of the mounted private key by
default so the non-root container process can read it. Set
`DELIVERY_SERVICE_UID` and `DELIVERY_SERVICE_GID` to override that identity.
