# RouteRunner backend

This repository contains the RouteRunner backend services and their local
Docker build and startup scripts. The application services, Redis, and Kafka
run in Docker. PostgreSQL must be installed and run directly on the Linux host;
do not run PostgreSQL in a container.

## Prerequisites

- Docker, OpenSSL, and Java `keytool`
- Python 3 and a virtual environment
- PostgreSQL installed and running on the Linux host, with a RouteRunner
  database and login role

The service launchers expect the database URL in `DATABASE_URL`. They rewrite
the hostname `postgres` to `host.docker.internal` by default; set
`DATABASE_HOST` if needed. Configure host PostgreSQL to listen on an address
reachable from Docker and allow connections from the Docker network in
`pg_hba.conf`.

## Environment variables

Create `scripts/setenv.sh` with the following exports. Replace each
`<<replace-me>>` value with your local database or Kafka configuration. Use the
same password for `KAFKA_KEYSTORE_PASSWORD` and `KAFKA_KEY_PASSWORD`. The
database name and role must match the ones created in the database setup step.
`APP_ENV=development` enables local OTP testing; do not use it in production.

```sh
export DATABASE_URL='postgresql+asyncpg://appuser:<<replace-me>>@postgres:5432/routerunnerdb'
export REDIS_URL='redis://redis:6379/0'
export KAFKA_KEYSTORE_PASSWORD='<<replace-me>>'
export KAFKA_BROKER_SASL_USERNAME='kafka_broker_user'
export KAFKA_BROKER_SASL_PASSWORD='<<replace-me>>'
export KAFKA_ADMIN_SASL_USERNAME='kafka_admin_user'
export KAFKA_ADMIN_SASL_PASSWORD='<<replace-me>>'
export KAFKA_UI_SASL_USERNAME='kafka_ui_user'
export KAFKA_UI_SASL_PASSWORD='<<replace-me>>'
export KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME='kafka_outbox_service_user'
export KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD='<<replace-me>>'
export KAFKA_MATCHING_SERVICE_USERNAME='kafka_matching_service_user'
export KAFKA_MATCHING_SERVICE_PASSWORD='<<replace-me>>'
export KAFKA_NOTIFICATION_SERVICE_USERNAME='kafka_notification_service_user'
export KAFKA_NOTIFICATION_SERVICE_PASSWORD='<<replace-me>>'
export KAFKA_SSL_CA_FILE="$PWD/certs/kafka-broker_pubk.crt"
export KAFKA_KEY_PASSWORD='<<replace-me>>'
export APP_ENV='development'
```

Keep `scripts/setenv.sh` local and do not commit real credentials. After
creating it, load the variables with `source ./scripts/setenv.sh`.

## Start the backend

Run commands from the repository root. Keep the environment loaded in the
same terminal for all subsequent commands.

1. **Configure local environment variables.** Create `scripts/setenv.sh` with
   the variables listed above, replace all `<<replace-me>>` values, then load it
   before starting any services:

   ```sh
   source ./scripts/setenv.sh
   ```

2. **Prepare the host database.** On the Linux host's PostgreSQL instance,
   create the `routerunnerdb` database and application role if they do not
   already exist. Set `DATABASE_URL` to connect to `routerunnerdb`, then create
   its schema, including the mobile authentication challenge table, by
   applying `sql/postgres-ddl.sql`. If `DATABASE_URL` uses the
   `postgresql+asyncpg` scheme, convert it for `psql` as shown:

   ```sh
   PSQL_DATABASE_URL="${DATABASE_URL/postgresql+asyncpg/postgresql}"
   psql "$PSQL_DATABASE_URL" -f sql/postgres-ddl.sql
   ```

3. **Create certificates and the Kafka keystore** if you do not already have
   them. Use the same directory for all generated certificates so the
   launchers can be pointed to them:

   ```sh
   CERT_DIR="$PWD/certs"
   OUTPUT_DIR="$CERT_DIR" 
   ./scripts/generate-tls-certs.sh
   ./scripts/create-kafka-broker-credentials.sh --outdir "$CERT_DIR"
   ```

   The broker credentials script prompts for a keystore password. Set
   `KAFKA_KEYSTORE_PASSWORD` and `KAFKA_KEY_PASSWORD` to that same password.
   Point topic creation at the broker certificate. The launch scripts have
   different default certificate locations, so point them to the generated
   files:

   ```sh
   export KAFKA_SSL_CA_FILE="$CERT_DIR/kafka-broker_pubk.crt"
   export DELIVERY_TLS_CERTIFICATE_PATH="$CERT_DIR/delivery-service.crt"
   export DELIVERY_TLS_PRIVATE_KEY_PATH="$CERT_DIR/delivery-service.key"
   export MATCHING_TLS_CERTIFICATE_PATH="$CERT_DIR/matching-service.crt"
   export MATCHING_TLS_PRIVATE_KEY_PATH="$CERT_DIR/matching-service.key"
   export WEBSOCKET_GATEWAY_TLS_CERTIFICATE_PATH="$CERT_DIR/websocket-gateway.crt"
   export WEBSOCKET_GATEWAY_TLS_PRIVATE_KEY_PATH="$CERT_DIR/websocket-gateway.key"
   ```

   The topic creation script resolves a relative `KAFKA_SSL_CA_FILE` path from
   the current working directory; use the repository root or set an absolute
   path.

   The Kafka broker launcher expects `certs/broker.keystore.jks` and
   `certs/kafka-broker_pubk.crt` in this repository.

4. **Create the Docker network and build images.** The launch scripts use the
   `routerunner-net` network. The build script removes existing backend
   containers with its known names before building images.

   ```sh
   docker network create routerunner-net
   ./scripts/build-containers.sh
   ```

5. **Start Redis and configure Kafka.** Start Redis, then run the combined
   Kafka setup script. It starts Kafka and Kafka UI, configures service
   credentials and ACLs, and creates the required topics:

   ```sh
   ./scripts/start-redis-container.sh
   python3 -m venv .venv
   .venv/bin/pip install -r scripts/requirements.txt
   ./scripts/setup-kafka.sh
   ```

6. **Start the application services.** These launchers use the images built
   above. Start all six services in dependency order:

   ```sh
   ./scripts/manage-services.sh start
   ```

   Stop and remove these service containers with:

   ```sh
   ./scripts/manage-services.sh stop
   ```

The launchers publish the delivery service on port `8443`, the matching
service on `8444`, and the WebSocket Gateway on `8445` by default. Kafka UI is
available on port `8080`. Use `docker container ls` and
`docker logs <container-name>` to check startup and diagnose failures.

## Test delivery request creation

These steps exercise the customer sign-in, WebSocket Gateway, Delivery
Service, and outbox flow against the locally running backend. Use development
OTP mode only for local testing; it returns the OTP in the response.

1. The backend, including the Mobile Auth Service, should already be running
   from the steps above. Ensure `APP_ENV=development` was set in
   `scripts/setenv.sh` and sourced before running
   `./scripts/manage-services.sh start`; do not start the service a second time.
   If it was started without development mode, restart it with
   `APP_ENV=development ./scripts/start-mobile-auth-service.sh` before
   continuing.

2. Request an OTP from the public gateway. Use a phone number not already
   registered for a new customer, and keep the same device ID for verification:

   ```sh
   export PHONE='+14155550123'
   export DEVICE_ID="$(openssl rand -hex 32)"
   curl --insecure --silent --show-error \
     --request POST https://localhost:8445/api/mobile/auth/start \
     --header 'Content-Type: application/json' \
     --data "{\"phone\":\"$PHONE\",\"deviceId\":\"$DEVICE_ID\"}"
   ```

   Copy `debugCode` from the response. For a previously trusted device, the
   response may instead contain an access `token`; use that token below.

3. For a new device, verify the OTP and copy the returned `token`:

   ```sh
   curl --insecure --silent --show-error \
     --request POST https://localhost:8445/api/mobile/auth/verify \
     --header 'Content-Type: application/json' \
     --data "{\"phone\":\"$PHONE\",\"deviceId\":\"$DEVICE_ID\",\"code\":\"<debugCode>\"}"
   ```

   If the response has `"needsRegistration": true`, create the customer
   profile before continuing:

   ```sh
   export ACCESS_TOKEN='<token>'
   curl --insecure --silent --show-error \
     --request PUT https://localhost:8445/api/profiles/me \
     --header "Authorization: Bearer $ACCESS_TOKEN" \
     --header 'Content-Type: application/json' \
     --data '{"role":"customer","displayName":"Test Customer"}'
   ```

   For an already trusted device, set `ACCESS_TOKEN` to the token returned by
   the start request. Keep tokens and device IDs private.

4. Connect to the gateway WebSocket using `wscat` and the access token:

   ```sh
   npx --yes wscat -c wss://localhost:8445/ws \
     -H "Authorization: Bearer $ACCESS_TOKEN" --no-check
   ```

   After receiving `connection.established`, send this message (replace the
   sample addresses and coordinates as needed):

   ```json
   {"type":"delivery.request","request":{"pickup":{"contactName":"Sender","contactPhone":"+14155550101","address":{"line1":"1 Market St","city":"San Francisco","country":"US","latitude":37.7936,"longitude":-122.3958}},"dropoff":{"contactName":"Recipient","contactPhone":"+14155550102","address":{"line1":"2 Mission St","city":"San Francisco","country":"US","latitude":37.7897,"longitude":-122.3958}}}}
   ```

   A successful request returns a `delivery.created` message with a delivery
   ID and `REQUESTED` status. The Delivery Service writes the delivery and its
   `DeliveryRequested` outbox event in the same database transaction. If the
   request fails, inspect the response and the `websocket-gateway`,
   `delivery-service`, and `outbox-service` container logs.

## Service documentation

- [Delivery Service](delivery_service/README.md)
- [Location Service](location_service/README.md)
- [Matching Service](matching_service/README.md)
- [Mobile Auth Service](mobile_auth_service/README.md)
- [Notification Service](notification_service/README.md)
- [Outbox Service](outbox_service/README.md)
- [WebSocket Gateway](websocket_gateway/README.md)
