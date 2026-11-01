# Local Docker service security

The Docker launch scripts use a private bridge network for service-to-service
traffic. Internal mTLS is disabled in this local mode:

- The gateway calls Delivery over HTTP on `routerunner-net`.
- Matching serves HTTP only on `routerunner-net`; its port is not published to
  the host.
- Notification calls the gateway over HTTPS, verifies the gateway's public
  certificate, and authenticates with a bearer token. It does not present a
  client certificate.
- The gateway keeps HTTPS for mobile clients. Its certificate and key are
  mounted at runtime and are not copied into the image.

The Docker scripts require two local bearer tokens. Generate them once in your
shell and keep them out of source control:

```sh
export GATEWAY_DELIVERY_TOKEN="$(openssl rand -hex 32)"
export NOTIFICATION_SERVICE_TOKEN="$(openssl rand -hex 32)"
```

The same `GATEWAY_DELIVERY_TOKEN` must be available when starting the gateway
and Delivery Service. The same `NOTIFICATION_SERVICE_TOKEN` must be available
when starting the gateway and Notification Service.

Generate a local HTTPS certificate for the gateway before starting the stack:

```sh
bash scripts/generate-gateway-tls-cert.sh
```

The script keeps the local CA signing key under `~/.routerunner-ca` and writes
only the CA certificate, gateway leaf certificate, and gateway leaf key to the
ignored `certs/` directory. Only the gateway leaf key is mounted into the
gateway container. Notification mounts the CA certificate so it can verify the
gateway's HTTPS certificate.

The local CA is for development. Mobile clients and browsers must trust it, or
the gateway should be configured with a certificate from a CA they already
trust. The internal HTTP services are not published to host ports; keep them
private to the Docker network. Use mTLS or another managed service identity
mechanism outside this local Docker mode.
