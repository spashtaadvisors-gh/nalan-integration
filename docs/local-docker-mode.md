# Local Docker service security

Use Docker Compose to build and start the local stack. Services share only the
private `routerunner-net` bridge. The gateway, Kafka external listener, and Kafka
UI are published on loopback; application service ports and Redis are not
published to the host. Do not expose this stack to a shared host, staging
environment, or deployment.

## Prerequisites and startup

The Compose stack expects PostgreSQL to already be running and its schema to be
initialized. Set `DATABASE_URL` in `postgres://user:password@host:port/database`
format; Compose passes it through unchanged. For a database running on the
Docker host, use `host.docker.internal` as its hostname (Compose maps that name
to the host gateway). PostgreSQL is not created or migrated by Compose.

Kafka requires its local broker keystore and certificate. Generate them once:

```sh
bash scripts/create-kafka-broker-credentials.sh --outdir certs
```

Enter a keystore password when prompted, then set `KAFKA_KEYSTORE_PASSWORD` to
that same value. Keep `certs/kafka-broker_privk.key` and
`certs/broker.keystore.jks` private; only the JKS keystore and public broker
certificate are mounted into the containers. The default certificate paths are
`certs/broker.keystore.jks` and `certs/kafka-broker_pubk.crt`; override them with
`KAFKA_KEYSTORE_PATH` and `KAFKA_CA_CERTIFICATE_PATH` if they are elsewhere.

Generate the gateway HTTPS certificate and private key as described below.
Compose mounts the gateway leaf key only into the gateway, and the CA
certificate read-only into Notification Service. These files default to
`certs/websocket-gateway.crt`, `certs/websocket-gateway.key`, and `certs/ca.crt`.

Set the variables below in your shell or a local, untracked `.env` file. Compose
does not read `scripts/setenv.sh` automatically:

| Variables | When required |
| --- | --- |
| `DATABASE_URL` | Always; reachable PostgreSQL URL for application services |
| `KAFKA_KEYSTORE_PASSWORD` | Always; password used when creating the local broker JKS |
| `KAFKA_BROKER_SASL_USERNAME`, `KAFKA_BROKER_SASL_PASSWORD` | Always; local Kafka broker SCRAM identity |
| `KAFKA_ADMIN_SASL_USERNAME`, `KAFKA_ADMIN_SASL_PASSWORD` | Always; local Kafka admin SCRAM identity |
| `KAFKA_UI_SASL_USERNAME`, `KAFKA_UI_SASL_PASSWORD` | Always; Kafka UI SCRAM identity |
| `KAFKA_DELIVERY_SERVICE_USERNAME`, `KAFKA_DELIVERY_SERVICE_PASSWORD` | Always; Kafka delivery-client SCRAM identity |
| `KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME`, `KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD` | Always; Kafka outbox-client SCRAM identity |
| `KAFKA_MATCHING_SERVICE_USERNAME`, `KAFKA_MATCHING_SERVICE_PASSWORD` | Always; Kafka matching-client SCRAM identity |
| `KAFKA_PARTNER_SERVICE_USERNAME`, `KAFKA_PARTNER_SERVICE_PASSWORD` | Always; Kafka partner-client SCRAM identity |
| `KAFKA_NOTIFICATION_SERVICE_USERNAME`, `KAFKA_NOTIFICATION_SERVICE_PASSWORD` | Always; Kafka notification-client SCRAM identity |
| `GATEWAY_DELIVERY_TOKEN`, `MATCHING_SERVICE_TOKEN`, `NOTIFICATION_SERVICE_TOKEN` | Required when auth-off mode is false (the default) |
| `LOCAL_TEST_USER_ID` | Required only when auth-off mode is true; must be an existing user UUID |
| `OTP_PEPPER`, `SMS_PROVIDER_URL`, `SMS_PROVIDER_BEARER_TOKEN` | Optional for local development; set if testing SMS delivery |

All Kafka identities and passwords are required because the local broker
initializes SCRAM users at first startup. Use unique local development secrets;
do not commit `.env` or certificate private keys.

Build and start the primary services:

```sh
docker compose up --build
```

The gateway is available at `https://localhost:8445`, Kafka UI at
`http://localhost:8080`, and Kafka's external listener at `localhost:9094`.
Ports are bound to `127.0.0.1`. To include the legacy Partner Service launcher,
which has no source or Dockerfile in this checkout, build its image separately
and run `docker compose --profile partner up --build`.

To stop and remove the Compose containers and network, run
`docker compose down`. Compose keeps Kafka's data in the container filesystem,
so recreating the Kafka container resets its local broker state.

Auth-off mode is opt-in and only for testing on a single developer machine:

```sh
export APP_ENV=development
export AUTH_OFF_LOCAL_MODE=true
export LOCAL_TEST_USER_ID="<existing user UUID>"
docker compose up --build
```

`AUTH_OFF_LOCAL_MODE` defaults to `false`; setting it to true requires
`APP_ENV=development`. The same `LOCAL_TEST_USER_ID` is passed to the gateway,
Mobile Auth Service, and Location Service.

In this mode, the services skip bearer-token and internal mTLS checks on
service-to-service HTTP requests. WebSocket access and notification callbacks
also skip user/service authentication. The public gateway listener remains
HTTPS, with its certificate and private key mounted at runtime. Notification
continues to verify that gateway certificate. `LOCAL_TEST_USER_ID` must identify
an existing database user; business validation and delivery ownership checks
remain enabled.

Generate a local HTTPS certificate for the gateway before starting the stack:

```sh
bash scripts/generate-gateway-tls-cert.sh
```

The script keeps the local CA signing key under `~/.routerunner-ca` and writes
the CA certificate, gateway leaf certificate, and gateway leaf key to the
ignored `certs/` directory. Only the gateway leaf key is mounted into the
gateway container. Notification mounts the CA certificate so it can verify the
gateway's HTTPS certificate.

This option disables only application-level authentication for local HTTP
service calls. It does not disable Kafka SASL_SSL, database credentials, SMS
provider authentication, request validation, or delivery ownership/role
checks. Keep the local CA private and ensure mobile clients or browsers trust
it. For shared environments, leave auth-off mode disabled and use the normal
service identity configuration.
