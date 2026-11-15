# Location Service

The Location Service accepts authenticated location pings over its private
HTTP endpoint and maintains each delivery partner's latest position in Redis
GEO. The WebSocket Gateway forwards the partner's bearer token and coordinates;
the service derives the partner identity and timestamp itself.

The GEO index key defaults to `routerunner:partners:locations`, with the
partner UUID as its member and longitude/latitude as its coordinates. The
service also writes the latest timestamp to the Redis hash
`partner-location-updated-at` and adds the authenticated partner UUID to the
`available-partners` Redis set. These writes are atomic. The timestamp is
stored as a fixed-precision UTC RFC3339 string so out-of-order pings,
including timestamps within the same millisecond, cannot move a location
backward. Equal or older pings are ignored and do not modify the availability
set.
Existing freshness entries stored as Unix milliseconds are compared in their
original millisecond format before being upgraded to the precise timestamp.

The private service endpoint is `POST /location` on `LISTEN_ADDR` (default
`:8081`). The public mobile route is `POST /api/partners/me/location` on the
WebSocket Gateway, with a JSON body containing `latitude` and `longitude`.
The Location Service hashes the forwarded bearer token and validates the
active session, trusted device, and `driver` profile in PostgreSQL. Partner
identity and update timestamps come from the authenticated session and service,
not the client. A successful Redis update returns `204 No Content` without a
response body; validation, authentication, and storage failures return an
appropriate error status.

## Configuration

Required:

```text
DATABASE_URL
```

Optional:

```text
LISTEN_ADDR=:8081
REDIS_URL=redis://redis:6379/0
REDIS_PARTNER_GEO_KEY=routerunner:partners:locations
REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY=partner-location-updated-at
REDIS_AVAILABLE_PARTNERS_KEY=available-partners
```

The service retries initial Redis and PostgreSQL connections with bounded
exponential backoff. Shutdown via SIGINT or SIGTERM stops the HTTP server
cleanly.

## Build and run

```sh
docker build --tag location-service:latest --file Docker/location-service.Dockerfile location_service
```

Use `scripts/start-location-service.sh` to launch the service in the
`routerunner-net` Docker network.
