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

Create `scripts/setenv.sh` with the following exports, replacing each
`replace-me` value with your own credentials. Use the same password for
`KAFKA_KEYSTORE_PASSWORD` and `KAFKA_KEY_PASSWORD`. The database name and role
must match the ones created in the database setup step.

```sh
export DATABASE_URL='postgresql+asyncpg://appuser:replace-me@postgres:5432/routerunnerdb'
export REDIS_URL='redis://redis:6379/0'
export KAFKA_KEYSTORE_PASSWORD='replace-me'
export KAFKA_BROKER_SASL_USERNAME='kafka_broker_user'
export KAFKA_BROKER_SASL_PASSWORD='replace-me'
export KAFKA_ADMIN_SASL_USERNAME='kafka_admin_user'
export KAFKA_ADMIN_SASL_PASSWORD='replace-me'
export KAFKA_UI_SASL_USERNAME='kafka_ui_user'
export KAFKA_UI_SASL_PASSWORD='replace-me'
export KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME='kafka_outbox_service_user'
export KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD='replace-me'
export KAFKA_MATCHING_SERVICE_USERNAME='kafka_matching_service_user'
export KAFKA_MATCHING_SERVICE_PASSWORD='replace-me'
export KAFKA_NOTIFICATION_SERVICE_USERNAME='kafka_notification_service_user'
export KAFKA_NOTIFICATION_SERVICE_PASSWORD='replace-me'
export KAFKA_SSL_CA_FILE="$PWD/certs/kafka-broker_pubk.crt"
export KAFKA_KEY_PASSWORD='replace-me'
```

Keep `scripts/setenv.sh` local and do not commit real credentials. After
creating it, load the variables with `source ./scripts/setenv.sh`.

## Start the backend

Run commands from the repository root. Keep the environment loaded in the
same terminal for all subsequent commands.

1. **Configure local environment variables.** Create `scripts/setenv.sh` with
   the variables listed above, using your own credentials, then load it:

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
    Existing databases should apply `sql/delivery-history-indexes.sql` to add
    the keyset history and active-delivery recovery indexes.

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

   The Kafka broker launcher expects `certs/broker.keystore.jks` and
   `certs/kafka-broker_pubk.crt` in this repository.

4. **Create the Docker network and build images.** The launch scripts use the
   `routerunner-net` network. The build script removes existing backend
   containers with its known names before building images.

   ```sh
   docker network create routerunner-net
   ./scripts/build-containers.sh
   ```

5. **Start Redis and Kafka.** Start Redis, then Kafka:

   ```sh
   ./scripts/start-redis-container.sh
   ./scripts/start-kafka-container.sh
   ```

6. **Create Kafka topics and ACLs.** Install the Python helper dependencies
   once, then create the topics and configure the service credentials and
   permissions:

   ```sh
   python3 -m venv .venv
   . .venv/bin/activate
   pip install -r scripts/requirements.txt
   python scripts/create-kafka-topics.py
   ./scripts/configure-kafka-acls.sh kafka-broker
   ```

7. **Start the application services.** These launchers use the images built
   above. Start the supporting services before the gateway:

   ```sh
   ./scripts/start-mobile-auth-service.sh
   ./scripts/start-delivery-service.sh
   ./scripts/start-matching-service.sh
   ./scripts/start-outbox-service.sh
   ./scripts/start-notification-service.sh
   ./scripts/start-websocket-gateway.sh
   ```

The launchers publish the delivery service on port `8443`, the matching
service on `8444`, and the WebSocket Gateway on `8445` by default. Kafka UI is
available on port `8080`. Use `docker container ls` and
`docker logs <container-name>` to check startup and diagnose failures.

## Service documentation

- [Delivery Service](delivery_service/README.md)
- [Location Service](location_service/README.md)
- [Matching Service](matching_service/README.md)
- [Mobile Auth Service](mobile_auth_service/README.md)
- [Notification Service](notification_service/README.md)
- [Outbox Service](outbox_service/README.md)
- [WebSocket Gateway](websocket_gateway/README.md)
