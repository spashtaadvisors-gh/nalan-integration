# Mobile Backend Architecture

## Goals

The mobile backend is split into services that can scale independently while
keeping delivery state consistent:

1. Match a new delivery request with available delivery partners within a
   one-mile pickup radius.
2. Ingest delivery-partner location pings, process them asynchronously, and
   persist the latest location.
3. Push delivery-status and location changes to connected mobile clients in
   real time.
4. Use Kafka as the durable event backbone between services.
5. Use PostgreSQL as the source of truth for delivery state and the latest
   delivery-partner location.

One mile is `1,609.344` meters. The radius must be applied to the pickup
coordinate, not to the customer's or partner's formatted address.

## Logical architecture

```mermaid
flowchart LR
    customer[Customer mobile app]
    partner[Delivery partner mobile app]

    gateway[API gateway and authentication]
    ws[WebSocket gateway]
    delivery[Delivery service]
    matching[Delivery matching service<br/>H3 candidate generation]
    optimizer[Batch optimizer<br/>Google OR-Tools]
    ingest[Location ingestion service]
    locationdb[Location database updater]

    subgraph kafka[Kafka cluster]
        requested[(delivery.requested.v1)]
        locations[(partner.location.v1)]
        locationUpdated[(partner.location.updated.v1)]
        statusUpdated[(delivery.status.updated.v1)]
        assigned[(delivery.assigned.v1)]
        dlq[(Dead-letter topics)]
    end

    subgraph postgres[PostgreSQL with PostGIS]
        deliverydb[(Deliveries and outbox)]
        partnerdb[(Latest partner locations)]
    end

    customer -->|HTTPS commands| gateway
    partner -->|HTTPS commands and location pings| gateway
    customer <-->|WebSocket status and location updates| ws
    partner <-->|WebSocket offers and delivery updates| ws

    gateway --> delivery
    gateway --> ingest
    delivery -->|transactional write| deliverydb
    deliverydb -->|outbox publisher| requested
    delivery -->|status events| statusUpdated

    requested --> matching
    matching -->|H3 cell lookup plus exact distance check| partnerdb
    matching -->|candidate requests and partners| optimizer
    optimizer -->|optimized assignments| matching
    matching -->|offers and assignment| assigned
    assigned --> delivery
    assigned --> ws

    ingest -->|validated ping| locations
    locations --> locationdb
    locationdb -->|idempotent upsert| partnerdb
    locationdb --> locationUpdated
    locationUpdated --> ws
    statusUpdated --> ws

    delivery -.->|failed messages| dlq
    matching -.->|failed messages| dlq
    locationdb -.->|failed messages| dlq
```

### Request and event paths

| Path | Transport | Purpose |
| --- | --- | --- |
| Mobile app to API gateway | HTTPS | Create deliveries, accept offers, update status, submit location pings |
| API gateway to services | Internal HTTPS/gRPC | Authentication, authorization, and command routing |
| Services to Kafka | Kafka producers | Durable asynchronous events and fan-out |
| Kafka to services | Kafka consumers | Matching, location persistence, and real-time updates |
| WebSocket gateway to mobile apps | WebSocket | Low-latency delivery status, offers, and partner location updates |
| Services to PostgreSQL | PostgreSQL transactions | Delivery state, latest locations, outbox, and idempotency records |

Kafka is used for asynchronous work and fan-out. Synchronous APIs should
return only after the owning service has durably written the command or
transaction. Services do not write directly to another service's tables.

## Services

### 1. Delivery Matching Service

**Responsibility**

- Consume `delivery.requested` events.
- Use Uber H3 to find eligible partners in the pickup cell and progressively
  larger neighbor rings when no match is found within the current radius.
- Apply an exact geodesic distance check after the H3 lookup; H3 cells are a
  candidate index, not the final distance decision.
- Filter by `is_available`, location freshness, partner capabilities, and
  package constraints.
- Add eligible requests and partners to a short rolling batch for the
  Google OR-Tools optimizer.
- Apply OR-Tools assignments using concurrency-safe database operations.
- Publish `delivery.offer.created`, `delivery.assigned`, or
  `delivery.matching.failed`.

### Batch optimization with Google OR-Tools

The matching service owns the dispatch loop; OR-Tools is the optimization
engine inside that service, not a separate source-of-truth service. A worker
should flush a batch when either the batch window expires or the batch reaches
its maximum size.

```text
delivery requests + fresh partner locations
                 |
                 v
       H3 candidate generation
                 |
                 v
       exact distance/travel-time matrix
                 |
                 v
       Google OR-Tools solver
                 |
                 v
       conditional assignment transaction
                 |
                 v
           Kafka events
```

Start with a small rolling batch, such as 1–3 seconds, and configure a maximum
batch size and solver time limit. The optimizer should maximize assignment
quality while respecting:

- One active request per partner, unless multi-stop dispatch is explicitly
  enabled.
- Partner availability and location freshness.
- Maximum pickup radius and package/vehicle capacity.
- Request priority and maximum customer wait time.
- Optional delivery time windows.
- A penalty for partner idle distance and request reassignment.

Use H3 to reduce the candidate graph before invoking OR-Tools. Do not create a
fully connected request-to-partner matrix at scale. Travel-time estimates can
initially use straight-line distance with a configurable speed factor; replace
them with a routing provider when measured accuracy requires it.

The solver may return no assignment for a request. Leave that request pending,
expand the H3 search tier according to policy, or route it to a fallback
nearest-partner matcher. OR-Tools results are recommendations until committed
by the matching service's conditional transaction.

**H3 matching algorithm**

1. Select an H3 resolution whose cells are small enough for the product's
   matching precision. Use the same resolution for partner locations and
   pickup requests; make the resolution configurable.
2. Convert the pickup latitude/longitude to an H3 cell with
   `latLngToCell`.
3. Search the origin cell and neighboring cells with `gridDisk`. The initial
   search must cover the one-mile target, and the service must use a
   configured distance tier such as `1, 3, 5, 10, 25` km rather than assuming
   that an H3 ring is exactly one mile.
4. Query partners whose stored `h3_cell` is in the selected cell set, are
   available, and have a fresh location.
5. Verify candidates with exact distance in meters and discard candidates
   outside the current tier. Sort by exact distance before creating offers.
6. If no candidates remain, expand to the next tier and repeat until a
   configured maximum radius is reached. The response/event should include
   the selected radius tier and whether it was an expanded match.

```sql
SELECT partner_id,
       ST_Distance(location, ST_SetSRID(ST_MakePoint(:pickup_lng, :pickup_lat), 4326)::geography) AS distance_m
FROM delivery_partner_locations
WHERE h3_cell = ANY(:candidate_h3_cells)
  AND is_available = true
  AND location IS NOT NULL
  AND captured_at >= now() - :location_freshness
  AND ST_DWithin(
        location,
        ST_SetSRID(ST_MakePoint(:pickup_lng, :pickup_lat), 4326)::geography,
        :current_radius_m
      )
ORDER BY distance_m
LIMIT :candidate_limit;
```

The one-mile tier is `1,609.344` meters. Because H3 boundaries do not match a
circle, the cell set must cover the entire tier and the exact distance filter
must remain in place. Do not match solely on shared H3 cells.

When a partner moves to another cell, the location consumer upserts the new
cell atomically with the coordinates. A stale partner must not be eligible
even if its last H3 cell is nearby. Cache H3 neighbor sets by
`(origin_cell, radius_tier, resolution)` where useful, but treat PostgreSQL
availability and freshness as authoritative.

The assignment update must be conditional, for example
`WHERE status = 'pending' AND assigned_partner_id IS NULL`. This prevents two
matching workers from assigning the same request. A retry must be safe and
must not create a second assignment.

The service may notify the nearest candidates sequentially or notify a bounded
batch. The offer must have an expiration time; an expired offer is not an
assignment.

### 2. Location Ingestion Service

**Responsibility**

- Authenticate location-ping requests from delivery partners.
- Validate latitude, longitude, timestamp, accuracy, and partner identity.
- Publish each accepted ping to `partner.location.v1`.
- Consume that topic and upsert the partner's latest location in PostgreSQL.
- Publish `partner.location.updated.v1` after the database write succeeds.

The mobile client should send a `ping_id` generated per device event,
`partner_id`, coordinates, `captured_at`, `accuracy_m`, and a monotonic
`sequence`. The database update must reject an older sequence or timestamp so
out-of-order Kafka delivery cannot move a partner backwards in time.

The ingestion API should acknowledge a ping after Kafka accepts it, not after a
database write. The consumer uses manual offset commits and retries transient
database failures. Invalid messages go to `partner.location.dlq.v1` with the
validation reason.

Location data is high volume. Retain the latest location in the primary table
and optionally retain historical points in a partitioned table with a defined
retention period. Do not use WebSocket delivery as the persistence mechanism.

### 3. WebSocket Gateway

**Responsibility**

- Authenticate the mobile connection and authorize subscriptions by
  `delivery_id` and user role.
- Consume delivery and location events from Kafka.
- Fan out events only to clients subscribed to the affected delivery.
- Send a connection snapshot or replay point after reconnect.
- Remove stale connections and expose connection/lag metrics.

The gateway is stateless. Multiple instances share no in-memory ownership;
each instance consumes the relevant Kafka consumer group and sends events to
its own connected clients. Kafka consumer groups must be designed so that
every gateway instance receives the events needed by its local subscribers.
If a single shared group is used, use a routing layer or a shared broker
(such as Redis) for cross-instance fan-out. A simpler option is for every
gateway instance to use a distinct group and filter locally, at the cost of
additional Kafka reads.

Recommended client messages:

```text
client -> server: subscribe { delivery_id, access_token }
server -> client: delivery.snapshot { version, delivery, latest_partner_location }
server -> client: delivery.status.updated { event_id, delivery_id, status, version }
server -> client: partner.location.updated { event_id, delivery_id, lat, lng, captured_at }
server -> client: error { code, message }
```

Every event includes `event_id`, `delivery_id`, `occurred_at`, and a monotonic
`version`. Clients discard an event whose version is not newer than the last
one rendered. On reconnect, the client fetches a snapshot over HTTPS and then
resubscribes; this makes missed WebSocket messages recoverable.

### 4. Kafka cluster

Kafka is the reliable transport, not the system of record. Use replication
factor three in production, `acks=all`, idempotent producers, and explicit
consumer groups. Enable retries with bounded backoff and dead-letter topics.

Suggested topics:

| Topic | Producer | Consumers | Partition key |
| --- | --- | --- | --- |
| `delivery.requested.v1` | Delivery Service | Matching Service | `delivery_id` |
| `delivery.offer.created.v1` | Matching Service | Delivery Service, WebSocket Gateway | `delivery_id` |
| `delivery.partner_notifications.v1` | Matching Service | Delivery Service | `delivery_id` |
| `delivery.assigned.v1` | Matching/Delivery Service | WebSocket Gateway, notifications | `delivery_id` |
| `delivery.status.updated.v1` | Delivery Service | WebSocket Gateway, analytics | `delivery_id` |
| `partner.location.v1` | Location Ingestion API | Location DB updater | `partner_id` |
| `partner.location.updated.v1` | Location DB updater | WebSocket Gateway, matching cache | `partner_id` |
| `*.dlq.v1` | Failed consumers | Operations/replay tooling | original key |

Partitioning by `delivery_id` preserves status order for a delivery. Location
events are partitioned by `partner_id` to preserve per-partner order. Use a
schema registry with backward-compatible versioned schemas (Avro or Protobuf)
and include the producer service, `event_id`, `trace_id`, and schema version in
the envelope.

To avoid the dual-write problem, services that update PostgreSQL and publish an
event must write an outbox row in the same transaction. An outbox publisher
then publishes the row to Kafka and marks it published. Consumers must be
idempotent because Kafka delivery is at least once.

## PostgreSQL data model

Use PostgreSQL with the PostGIS extension. Keep identity/profile data in the
existing profiles domain, but give each service ownership of its tables.

```sql
CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE customers (
  customer_id uuid PRIMARY KEY,
  first_name text NOT NULL,
  last_name text NOT NULL,
  home_address text NOT NULL,
  phone_number text,
  email_id text,
  payment_id text,
  is_delivery_partner boolean NOT NULL DEFAULT false
);

CREATE TABLE deliveries (
  id uuid PRIMARY KEY,
  customer_id uuid NOT NULL,
  assigned_partner_id uuid,
  status text NOT NULL CHECK (status IN
    ('pending', 'matching', 'offered', 'assigned', 'picked_up', 'delivered', 'cancelled')),
  pickup_address text NOT NULL,
  pickup_location geography(Point, 4326) NOT NULL,
  dropoff_address text NOT NULL,
  dropoff_location geography(Point, 4326) NOT NULL,
  weight_in_lb double precision NOT NULL DEFAULT 0,
  delivery_fee numeric(10, 2) NOT NULL DEFAULT 0,
  special_instructions text NOT NULL DEFAULT '',
  status_version bigint NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX deliveries_status_idx ON deliveries (status);

CREATE TABLE delivery_partner_locations (
  partner_id uuid PRIMARY KEY,
  location geography(Point, 4326) NOT NULL,
  h3_cell text NOT NULL,
  accuracy_m double precision,
  captured_at timestamptz NOT NULL,
  sequence bigint NOT NULL,
  is_available boolean NOT NULL DEFAULT false,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX partner_locations_geo_idx
  ON delivery_partner_locations USING gist (location);

CREATE INDEX partner_locations_h3_idx
  ON delivery_partner_locations (h3_cell)
  WHERE is_available = true;

CREATE TABLE processed_events (
  consumer_name text NOT NULL,
  event_id uuid NOT NULL,
  processed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (consumer_name, event_id)
);

CREATE TABLE outbox_events (
  id uuid PRIMARY KEY,
  aggregate_type text NOT NULL,
  aggregate_id uuid NOT NULL,
  event_type text NOT NULL,
  payload jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  published_at timestamptz
);
```

The current web application stores latitude and longitude as separate
floating-point columns. During migration, retain those columns for API
compatibility, backfill PostGIS `geography(Point, 4326)`, and make PostGIS the
authoritative field for radius queries.

## End-to-end flows

### Creating and matching a delivery

1. The mobile client submits a delivery request to the Delivery Service.
2. The service validates coordinates, writes `pending` state and an outbox row
   in one transaction, then returns the request ID.
3. The outbox publisher emits `delivery.requested.v1`.
4. Matching consumes the event, queries available locations within 1,609.344
   meters, and creates a bounded offer.
5. A partner accepts through the Delivery Service. A conditional transaction
   changes the request to `assigned` and writes `delivery.assigned.v1`.
6. The WebSocket Gateway delivers the assignment to authorized customer and
   partner connections.

### Partner location update

1. The partner sends an authenticated ping with a unique `ping_id`.
2. Location Ingestion validates it and publishes `partner.location.v1`.
3. The location consumer deduplicates and upserts only newer coordinates.
4. It writes `partner.location.updated.v1` through the outbox pattern.
5. The WebSocket Gateway sends the latest location to subscribers for the
   partner's active delivery.

### Delivery status update

1. An authorized client or partner calls the Delivery Service.
2. The service validates the allowed state transition and increments
   `status_version` in one transaction.
3. It writes `delivery.status.updated.v1` to the outbox.
4. The WebSocket Gateway consumes the event and broadcasts it to the
   delivery's subscribers.
5. Clients use `status_version` and reconnect snapshots to tolerate duplicate
   or missed messages.

## Reliability, security, and operations

- Use JWT or short-lived access tokens for APIs and WebSockets. Check that the
  authenticated user is the customer, assigned partner, or authorized admin
  for each delivery subscription.
- Apply rate limits and maximum payload sizes to location pings. Reject
  impossible coordinates and stale pings according to a documented policy.
- Use correlation IDs across HTTP, Kafka, database, and WebSocket logs.
- Monitor Kafka consumer lag, outbox age, DLQ depth, matching latency, location
  freshness, database connection saturation, WebSocket connections, and event
  delivery latency.
- Alert when an active partner location is older than the freshness threshold,
  when matching has no candidates for too long, or when a delivery is stuck in
  a transitional state.
- Encrypt traffic with TLS and encrypt PostgreSQL/Kafka storage. Restrict
  topic and table access by service identity.
- Treat precise location as sensitive data: minimize retention, restrict
  historical access, and avoid logging raw coordinates.
- Use PostgreSQL transactions for state transitions and a migration tool for
  schema changes. Do not rely on cache state to decide whether a delivery is
  assigned.

## Deployment boundaries

Each service should have its own repository/module, container image, health
checks, configuration, Kafka consumer groups, and database migration ownership.
For an initial deployment, the services may share one PostgreSQL cluster and
Kafka cluster, but should still use separate database schemas and credentials.
Scale the Matching Service by Kafka partitions and the Location Ingestion
Service by request rate; scale WebSocket Gateway instances by connection count.