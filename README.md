# RouteRunner backend

This repository contains the RouteRunner backend services and local Docker
build/start scripts. Application services run in Docker and exchange events
through Azure Event Grid Basic.
PostgreSQL must run directly on the Linux host; do not run PostgreSQL in a
container.

## Prerequisites

- Docker, OpenSSL, and Java `keytool`
- Python 3 and a virtual environment
- PostgreSQL on the Linux host, with a RouteRunner database and login role

The launchers expect `DATABASE_URL` and rewrite the hostname `postgres` to
`host.docker.internal` by default. Set `DATABASE_HOST` to override it.
Configure host PostgreSQL to accept connections from the Docker network.

## Configure

Create `scripts/setenv.sh` with local values, then source it. Keep credentials
out of source control:

```sh
export DATABASE_URL='postgresql+asyncpg://appuser:<password>@postgres:5432/routerunnerdb'
export EVENT_GRID_TOPIC_ENDPOINT='https://<topic>.<region>-1.eventgrid.azure.net/api/events?api-version=2018-01-01'
export EVENT_GRID_WEBHOOK_TOKEN='<random-webhook-token>'
export APP_ENV='development'
```

## Prepare and start services

1. Create the database and application role. Apply the full schema to a new
   database:

   ```sh
   PSQL_DATABASE_URL="${DATABASE_URL/postgresql+asyncpg/postgresql}"
   psql "$PSQL_DATABASE_URL" -f sql/postgres-ddl.sql
   ```

   For an existing database, apply the new state-partner mapping table:

   ```sh
   psql "$PSQL_DATABASE_URL" -f sql/migrations/001_delivery_state_partners.sql
   psql "$PSQL_DATABASE_URL" -f sql/migrations/002_admin_email_auth.sql
   psql "$PSQL_DATABASE_URL" -f sql/migrations/003_matching_event_retries.sql
   ```

2. Create local service certificates and a development client CA:

   ```sh
   CERT_DIR="$PWD/certs"
   ./scripts/generate-tls-certs.sh --out-dir "$CERT_DIR"
   ```

   The generated `web-backend-client.crt` and `.key` are a development client
   identity for the web app's backend. Keep the private key secret. The
   CA private key (`delivery-client-ca.key`) must be kept separate from
   deployed services. Production deployments should issue client certificates
   from a separately managed CA and mount only the CA certificate into the
   Delivery Service.

   Point launchers to the generated files:

   ```sh
   export DELIVERY_TLS_CERTIFICATE_PATH="$CERT_DIR/delivery-service.crt"
   export DELIVERY_TLS_PRIVATE_KEY_PATH="$CERT_DIR/delivery-service.key"
   export DELIVERY_CLIENT_CA_PATH="$CERT_DIR/delivery-client-ca.crt"
   export MATCHING_TLS_CERTIFICATE_PATH="$CERT_DIR/matching-service.crt"
   export MATCHING_TLS_PRIVATE_KEY_PATH="$CERT_DIR/matching-service.key"
   export ADMIN_AUTH_CLIENT_CERTIFICATE_PATH="$CERT_DIR/admin-auth-client.crt"
   export ADMIN_AUTH_CLIENT_PRIVATE_KEY_PATH="$CERT_DIR/admin-auth-client.key"
   export DELIVERY_SERVER_CA_PATH="$CERT_DIR/delivery-service.crt"
   export ADMIN_URL='http://localhost:8446/admin'
   ```

3. Create the Docker network and build images:

   ```sh
   docker network create routerunner-net
   ./scripts/build-containers.sh
   ```

4. Create an Azure Event Grid Basic topic and set its endpoint in
   `EVENT_GRID_TOPIC_ENDPOINT`. For the outbox Container App, enable its
   system-assigned managed identity and assign it the **EventGrid Data Sender**
   role on the topic. No topic access key is required.

   Start the Matching Service so Event Grid can validate its endpoint:

   ```sh
   ./scripts/start-matching-service.sh
   ```

   Create an event subscription for the topic with the endpoint
   `https://<public-matching-host>:8444/api/events?webhook-token=<EVENT_GRID_WEBHOOK_TOKEN>`.
   Subscribe to `DeliveryRequested`, `DeliveryAssigned`, `DeliveryCancelled`,
   and `DeliveryFailed` so matching can schedule and clear assignment retries.
   Event Grid must be able to reach that endpoint over HTTPS with a publicly
   trusted certificate; subscription validation is handled by the Matching
   Service. Restrict access to the webhook with the random token and network
   controls.

Drain or reconcile unprocessed Kafka events and existing Kafka-backed retry
state before decommissioning the old broker; this application migration does
not transfer Kafka backlog.

5. After the subscription is validated, start the remaining services and use
   the service manager to stop all services:

   ```sh
   ./scripts/start-delivery-service.sh
   ./scripts/start-outbox-service.sh
   ./scripts/start-admin-auth-service.sh
   ./scripts/manage-services.sh stop
   ```

The Delivery Service is published on port `8443`, Matching Service on `8444`,
and Admin on `8446`. The matching service
assigns delivery partners from PostgreSQL state mappings and does not use Redis
for partner locations.

## Provision delivery partners and state mappings

Create delivery partner accounts directly in PostgreSQL. Then assign each
supported pickup state to a delivery partner:

```sql
INSERT INTO delivery_partners (email, first_name, last_name)
VALUES ('partner@example.com', 'Alex', 'Driver')
RETURNING user_id;

INSERT INTO delivery_state_partners (state_code, partner_user_id)
VALUES ('CA', '<partner-user-uuid>');
```

State codes must be uppercase and unique. A delivery for an unmapped state
remains `REQUESTED`; the Matching Service persists retries in PostgreSQL.
Configure an operational alert for requests that remain unassigned.

## Create a delivery request

The web app's backend calls `POST /delivery` directly over mTLS. The caller
certificate must chain to the CA trusted by the Delivery Service. The sample
certificates generated above are for local testing only:

```sh
curl --silent --show-error \
  --cacert "$CERT_DIR/delivery-service.crt" \
  --cert "$CERT_DIR/web-backend-client.crt" \
  --key "$CERT_DIR/web-backend-client.key" \
  --request POST https://127.0.0.1:8443/delivery \
  --header 'Content-Type: application/json' \
  --data '{
    "customerId": "<external-customer-uuid>",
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
  }'
```

The response is `201 Created` with a delivery ID and `REQUESTED` status. The
Delivery Service writes the delivery and `DeliveryRequested` outbox event in
one transaction. Matching assigns the partner configured for the pickup state
and writes `DeliveryAssigned` atomically with the assignment.

## Service documentation

- [Delivery Service](delivery_service/README.md)
- [Matching Service](matching_service/README.md)
- [Outbox Service](outbox_service/README.md)
- [Admin Auth and Driver Admin](admin_auth_service/README.md)
