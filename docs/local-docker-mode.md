# Local Docker service security

Use `AUTH_OFF_LOCAL_MODE=true` only for testing on a single developer machine.
The launch scripts bind the gateway's host port to `127.0.0.1`; the other
services are reachable only on the private `routerunner-net` Docker network.
Do not enable this mode on a shared host, staging environment, or deployment.

Set the local mode and identify an existing user in the database:

```sh
export APP_ENV=development
export AUTH_OFF_LOCAL_MODE=true
export LOCAL_TEST_USER_ID="<existing user UUID>"
```

The same `LOCAL_TEST_USER_ID` must be available to the gateway, Mobile Auth
Service, and Location Service. It is used as the local WebSocket/profile/location
identity. The account must exist in the database; business validation and
delivery ownership checks remain enabled.

In this mode, the services skip bearer-token and internal mTLS checks on
service-to-service HTTP requests. WebSocket access and notification callbacks
also skip user/service authentication. The public gateway listener remains
HTTPS, with its certificate and private key mounted at runtime. Notification
continues to verify that gateway certificate. `AUTH_OFF_LOCAL_MODE` defaults to
`false`; enabling it requires `APP_ENV=development`.

Generate a local HTTPS certificate for the gateway before starting the stack:

```sh
bash scripts/generate-gateway-tls-cert.sh
```

The script keeps the local CA signing key under `~/.routerunner-ca` and writes
only the CA certificate, gateway leaf certificate, and gateway leaf key to the
ignored `certs/` directory. Only the gateway leaf key is mounted into the
gateway container. Notification mounts the CA certificate so it can verify the
gateway's HTTPS certificate.

This option disables only application-level authentication for local HTTP
service calls. It does not disable Kafka SASL_SSL, database credentials, SMS
provider authentication, request validation, or delivery ownership/role
checks. Keep the local CA private and ensure mobile clients or browsers trust
it. For shared environments, leave auth-off mode disabled and use the normal
service identity configuration.
