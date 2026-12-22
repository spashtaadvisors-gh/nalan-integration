# Delivery Service

The Go HTTPS service accepts grocery delivery requests from the web app's
backend at `POST /delivery`. It requires a verified client certificate (mTLS);
customer identity is request data and is not used to authenticate the calling
application. The service validates the external customer UUID's format and
request, then writes the delivery and `DeliveryRequested` outbox event in one
PostgreSQL transaction. It does not look up or require a customer account.

## TLS configuration

The service loads its server certificate, private key, and trusted client CA
from:

```text
/run/secrets/tls-cert
/run/secrets/tls-key
/run/secrets/client-ca
```

The listener requires and verifies a client certificate signed by the
configured CA. Do not expose the CA private key to the service. In production,
use a managed CA and issue a dedicated client certificate to the web app's
backend; rotate and revoke client certificates through that CA. The local
certificate generator creates development-only client credentials.

The launcher mounts these paths using `DELIVERY_TLS_CERTIFICATE_PATH`,
`DELIVERY_TLS_PRIVATE_KEY_PATH`, and `DELIVERY_CLIENT_CA_PATH`.

## Create a delivery

```http
POST /delivery
Content-Type: application/json
```

No user or role headers are used to authenticate the application. The body includes the external `customerId` UUID, Freshmart order ID and
number, integer `pickupWarehouseId`, and `pickup`/`dropoff` contact details,
addresses, coordinates, and states:

```json
{
  "customerId": "<customer UUID>",
  "freshmartOrderId": 12345,
  "freshmartOrderNumber": "FM-12345",
  "pickupWarehouseId": 17,
  "pickup": {
    "contactName": "Store",
    "contactPhone": "+14155550101",
    "address": {
      "line1": "1 Market St",
      "city": "San Francisco",
      "state": "CA",
      "postalCode": "94105",
      "country": "US",
      "latitude": 37.7936,
      "longitude": -122.3958
    }
  },
  "dropoff": {
    "contactName": "Customer",
    "contactPhone": "+14155550102",
    "address": {
      "line1": "2 Mission St",
      "city": "San Francisco",
      "state": "CA",
      "postalCode": "94105",
      "country": "US",
      "latitude": 37.7897,
      "longitude": -122.3958
    }
  }
}
```

Both address states are required; the pickup state selects the delivery
partner. The service returns `201 Created` with the delivery ID and
`REQUESTED` status. Invalid requests receive a `4xx`; database failures receive
`500`.

## Partner milestones

`POST /delivery/{delivery_id}/milestones` records partner progress. The web
application's authenticated backend calls this endpoint using its mTLS client
identity and supplies the authenticated partner identity in internal headers:

```http
POST /delivery/<delivery UUID>/milestones
Content-Type: application/json
X-User-Id: <assigned partner UUID>
X-User-Roles: delivery_partner

{"eventType":"PartnerArrivedAtPickup"}
```

The caller must be a `delivery_partner` and must match the partner assigned to
that delivery. Supported events are `PartnerArrivedAtPickup`, `ItemPickedUp`,
`PartnerArrivedAtDropoff`, `ItemDelivered`, and `DeliveryFailed`. Milestones
are ordered, audited, and written to `outbox_events` in the same transaction
as any delivery-state change. Repeating an already recorded milestone is
idempotent. Invalid transitions return `409 Conflict`.

The Admin Service uses `ItemPickedUp` to move `ASSIGNED` -> `PICKED_UP`, then
`ItemDelivered` to move `PICKED_UP` -> `DELIVERED`.

`GET /healthz` checks PostgreSQL connectivity.

## Build and run

```sh
docker build \
  --tag delivery-service:latest \
  --file Docker/delivery-service.Dockerfile \
  delivery_service
```

The service listens on port `8443`. Run
`scripts/generate-tls-certs.sh --out-dir <cert-dir>` for local certificates,
then configure the Delivery Service launcher to mount the service certificate,
key, and trusted client CA. The service uses GORM but does not manage schema
migrations.
