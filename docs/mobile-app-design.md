# Mobile Backend Architecture

## Goals

The mobile backend is split into services that can scale independently while
keeping delivery state consistent:

1. Match a new delivery request with available delivery partners within a
   one-mile pickup radius.
2. Ingest delivery-partner location pings, process them asynchronously, and
   maintain the latest location in Redis GEO.
3. Push delivery-status and location changes to connected mobile clients in
   real time.
4. Use Kafka as the durable event backbone between services.
5. Use PostgreSQL as the source of truth for user, partner, delivery, offer,
   and payment records. Use Redis GEO for current partner locations.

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
    matching[Delivery matching service]
    optimizer[Batch optimizer<br/>Google OR-Tools]
    ingest[Location Service]
    tracking[Tracking Service]

    subgraph kafka[Kafka cluster]
        deliveryEvents[(delivery-events)]
        partnerLocation[(partner-location)]
        partnerStatus[(partner-status)]
        paymentEvents[(payment-events)]
    end

    subgraph postgres[PostgreSQL]
        users[(users and user_addresses)]
        partners[(delivery_partners)]
        deliveries[(deliveries and delivery_offers)]
        payments[(payments)]
        outbox[(outbox_events and delivery_event_audit)]
    end
    redis[(Redis GEO<br/>latest partner locations)]

    customer -->|HTTPS commands| gateway
    partner -->|HTTPS commands and location pings| gateway
    customer <-->|WebSocket status and location updates| ws
    partner <-->|WebSocket offers and delivery updates| ws

    gateway --> delivery
    delivery -->|transactional write| deliveries
    delivery --> users
    delivery --> partners
    delivery --> payments
    delivery -->|transactional event write| outbox
    outbox -->|outbox publisher| deliveryEvents

    deliveryEvents --> delivery
    deliveryEvents --> matching
    deliveryEvents --> analytics[Analytics Service]
    deliveryEvents --> notify[Notification Service]
    deliveryEvents --> paymentService[Payment Service]
    deliveryEvents --> query[Delivery Query Service]
    deliveryEvents --> customerTracking[Customer Tracking Service]
    matching -->|delivery lifecycle and assignment events| deliveryEvents
    matching -->|candidate requests and partners| optimizer
    optimizer -->|optimized assignments| matching

    gateway -->|validated GPS events; key=delivery_partner_id| partnerLocation
    partner -->|delivery lifecycle updates| deliveryEvents
    partnerLocation --> ingest
    partnerLocation --> tracking
    partnerLocation --> analytics
    ingest -->|GEOADD / freshness metadata| redis
    matching -->|nearby partner lookup| redis
    customerTracking --> ws
    tracking --> ws
    notify --> ws
    partnerStatus --> matching
    partnerStatus --> analytics
    paymentService -->|payment/outbox transaction| payments
    paymentService --> outbox
    outbox -->|outbox publisher| paymentEvents
    paymentEvents --> finance[Finance Service]
    paymentEvents --> analytics
    paymentEvents --> notify
```

### Request and event paths

| Path | Transport | Purpose |
| --- | --- | --- |
| Mobile app to API gateway | HTTPS | Create deliveries, accept offers, update status, submit location pings |
| API gateway to services | Internal HTTPS/gRPC | Authentication, authorization, and command routing |
| Services to Kafka | Kafka producers | Durable asynchronous events and fan-out |
| Kafka to services | Kafka consumers | Matching, location persistence, and real-time updates |
| WebSocket gateway to mobile apps | WebSocket | Low-latency delivery status, offers, and partner location updates |
| Services to PostgreSQL | PostgreSQL transactions | Users, addresses, delivery partners, deliveries, offers, payments, event outbox, and delivery event audit |
| Location Service to Redis | Redis GEO | Latest partner coordinates and location freshness |

Kafka is used for asynchronous work and fan-out. Synchronous APIs should
return only after the owning service has durably written the command or
transaction. Services do not write directly to another service's tables.

## Services

### 1. Delivery Matching Service

**Responsibility**

- Consume `DeliveryRequested` events from `delivery-events`; the Partner
  Service owns availability and location state in Redis.
- Query Redis GEO for nearby partners and enforce location freshness and the
  configured pickup radius.
- Filter by partner availability, partner lifecycle status, capabilities,
  and package constraints.
- Add eligible requests and partners to a short rolling batch for the
  Google OR-Tools optimizer.
- Apply OR-Tools assignments using concurrency-safe database operations.
- Publish lifecycle and assignment events such as `OfferSentToPartner`,
  `DeliveryAssigned`, and `OfferExpired` to `delivery-events`.

### Batch optimization with Google OR-Tools

The matching service owns the dispatch loop; OR-Tools is the optimization
engine inside that service, not a separate source-of-truth service. A worker
should flush a batch when either the batch window expires or the batch reaches
its maximum size.

```text
delivery requests + fresh Redis GEO locations
                 |
                 v
       nearby partner lookup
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

Use a radius-limited Redis GEO lookup to reduce the candidate graph before
invoking OR-Tools. Do not create a fully connected request-to-partner matrix
at scale. Travel-time estimates can initially use straight-line distance with
a configurable speed factor; replace them with a routing provider when
measured accuracy requires it.

The solver may return no assignment for a request. Leave it in the appropriate
non-terminal delivery state, expand the search radius according to policy, or
route it to a fallback nearest-partner matcher. OR-Tools results are
recommendations until committed by the matching service's conditional
transaction.

**Nearby-partner matching**

1. Read the pickup latitude and longitude from the delivery record.
2. Query Redis GEO for candidates within the current configured radius, using
   the delivery request's pickup coordinate.
3. Filter candidates using Redis availability and location freshness, the
   partner's PostgreSQL lifecycle status, and any vehicle or package
   constraints.
4. Sort the candidates by distance before creating offers. If no candidates
   remain, expand the radius according to policy up to the configured maximum.
5. Include the selected radius tier and whether the match used an expanded
   radius in the relevant delivery event payload.

The one-mile tier is `1,609.344` meters. Redis GEO is the current-location
lookup, not the source of truth for delivery or partner lifecycle records.
Location freshness and real-time availability are maintained by the Location
Service and partner-status consumers, respectively.

The assignment update must be conditional, for example
`WHERE status = 'MATCHING' AND partner_user_id IS NULL`. This prevents two
matching workers from assigning the same request. A retry must be safe and
must not create a second assignment.

The service may notify the nearest candidates sequentially or notify a bounded
batch. The offer must have an expiration time; an expired offer is not an
assignment.

### 2. Location Service

**Responsibility**

- Consume validated location pings from `partner-location` and update the
  partner's latest location in Redis GEO.

The upstream authenticated ingestion path validates latitude, longitude,
timestamp, and partner identity before publishing. The Kafka record key is
`delivery_partner_id`; its JSON value contains
`partnerId`, `latitude`, `longitude`, and an RFC3339 `timestamp`. The
`partnerId` must match the key. The Location Service writes the latest
coordinates and timestamp atomically to Redis and commits the Kafka offset
only after that write succeeds. Equal or older timestamps are ignored so
out-of-order Kafka delivery cannot move a partner backwards in time.
The Redis GEO index is `routerunner:partners:locations`; its member is
`partnerId`, and its GEO coordinates are longitude followed by latitude. The
`partner-location-updated-at` hash stores each partner's latest UTC timestamp
at nanosecond precision for matching freshness checks.
Invalid messages should be routed to the team's configured operational
failure handling with the validation reason. Do not create a separate
application Kafka topic for this path.

Location data is high volume. Redis GEO holds the latest location for matching
and tracking; define an explicit retention policy for any separately retained
location history. Do not use WebSocket delivery as the persistence mechanism.

### 3. WebSocket Gateway

**Responsibility**

- Authenticate the mobile connection using the access token in the
  `Authorization: Bearer <token>` handshake header. Resolve `user_id` and
  `device_session_id` from the active, unrevoked `mobile_sessions` row; never
  accept either identity from the app. Revalidate the session on heartbeat so
  revoked or expired sessions are disconnected.
- Assign a new `connection_id` per socket and maintain live connections in
  Redis for lookup by connection, user, and device session.
- Refresh expiring connection records with WebSocket heartbeat pongs and
  remove records when sockets disconnect or their device session is revoked.
- Serve `/healthz` and require PostgreSQL and Redis to be healthy at startup.

The gateway assigns a fresh `connection_id` to each accepted WebSocket. On
connect, it writes a Redis hash at
`routerunner:ws:connection:<connection_id>` containing `connection_id`,
`user_id`, `device_session_id`, `gateway_url`, `connected_at`, and
`last_seen_at`. The hash
expires after 90 seconds and is refreshed on WebSocket pong heartbeats. Sorted
set indexes at `routerunner:ws:user:<user_id>` and
`routerunner:ws:session:<device_session_id>` support lookup by account or
revocable device session; entries are removed on disconnect and expired
entries are pruned on lookup. Override the key prefix with
`REDIS_CONNECTION_PREFIX`.

The Notification Service consumes `delivery-events`, looks up each recipient's
live connection IDs in the Redis user index, and reads each connection's
`gateway_url` to call the owning gateway instance. Offer and delivery
notifications are posted to `/offers` or `/delivery` using mutual TLS. The
gateway verifies that the connection ID still belongs to the requested user
before writing the event to the socket. Events carry `delivery_partner_id` and
`customer_id` so notification routing does not require a PostgreSQL lookup.

The gateway accepts WebSocket upgrades at `/ws` and exposes `/healthz`. It
requires PostgreSQL and Redis at startup and serves TLS directly. Configure
`DATABASE_URL`, `REDIS_URL`, `TLS_CERT_FILE`, and `TLS_KEY_FILE`; set
`LISTEN_ADDR` to override `:8443`. Browser-originated connections are rejected
unless their exact origins are configured in `WEBSOCKET_ALLOWED_ORIGINS`
(comma-separated). Native mobile clients without an `Origin` header can
connect normally. Each successful handshake receives a
`connection.established` message with its server-generated `connection_id`.

The gateway is stateless across instances; the Redis connection registry is
shared. Connection lookup indexes identify which clients a future fan-out
router must reach, but do not by themselves deliver messages across gateway
instances. Delivery subscriptions, snapshot/replay, event fan-out, and
connection/lag metrics remain follow-up functionality. A shared broker or
routing layer is needed for multi-instance event fan-out.

Recommended client messages:

```text
client -> server: delivery.request { request: { pickup, dropoff } }
client -> server: subscribe { delivery_id }
server -> client: delivery.created { delivery_id, status }
server -> client: delivery.snapshot { version, delivery, latest_partner_location }
server -> client: delivery event { eventType, deliveryId, timestamp, ... }
server -> client: partner location { partnerId, latitude, longitude, timestamp }
server -> client: error { code, message }
```

Delivery event payloads should include a unique event identifier and timestamp;
delivery state can be refreshed from the Delivery Query Service after a
reconnect. On reconnect, the client fetches a snapshot over HTTPS and then
resubscribes; this makes missed WebSocket messages recoverable.

### 4. Kafka cluster

Kafka is the reliable transport, not the system of record. Use replication
factor three in production, `acks=all`, idempotent producers, and explicit
consumer groups. Enable retries with bounded backoff and operational failure
handling without adding application topics to the four-topic design.

The canonical application Kafka topic names are exactly these four:
`delivery-events`, `partner-location`, `partner-status`, and
`payment-events`. Event types are message values within these topics, not
additional topics. Do not use the former dotted, version-suffixed topic names.

| Topic | Purpose and events | Producers | Consumers | Key |
| --- | --- | --- | --- | --- |
| `delivery-events` | Delivery lifecycle and assignment: `DeliveryRequested`, `OfferSentToPartner`, `OfferAcceptedByPartner`, `OfferRejectedByPartner`, `OfferExpired`, `DeliveryAssigned`, `PartnerArrivedAtPickup`, `ItemPickedUp`, `PartnerArrivedAtDropoff`, `ItemDelivered`, `DeliveryCancelled`, `DeliveryFailed` | Delivery Service, Matching Service, Driver App Service | Notification Service, Analytics Service, Payment Service, Customer Tracking Service, Delivery Query Service | `deliveryId` |
| `partner-location` | Real-time GPS updates | API Gateway / Location Ingestion | Location Service, Matching Service, Tracking Service, Analytics Service | `delivery_partner_id` (partner ID) |
| `partner-status` | Availability: `PartnerOnline`, `PartnerOffline`, `PartnerAvailable`, `PartnerBusy` | Driver App, Assignment Service | Matching Service, Analytics Service | `partnerId` |
| `payment-events` | Payment processing and payouts: `PaymentAuthorized`, `PaymentCaptured`, `PaymentFailed`, `PartnerPayoutInitiated`, `PartnerPayoutCompleted`, `RefundIssued` | Payment Service | Finance Service, Analytics Service, Notification Service | `deliveryId` |

Partition each topic by its listed key to preserve per-delivery or
per-partner ordering. Use a schema registry with backward-compatible schemas
and include an event identifier, timestamp, producer service, trace identifier,
and schema version in event envelopes. The event type and payload fields are
topic-specific; for example, `delivery-events` carries `eventType`,
`deliveryId`, and `timestamp`, while `partner-location` carries `partnerId`,
`latitude`, `longitude`, and `timestamp`; its Kafka record key is the
`delivery_partner_id`.

To avoid the dual-write problem, services that update PostgreSQL and publish an
event must write an outbox row in the same transaction. An outbox publisher
then publishes the row to Kafka and marks it published. Consumers must be
idempotent because Kafka delivery is at least once.

## PostgreSQL data model

The authoritative schema is [postgres-ddl.sql](../Docker/postgres-ddl.sql).
Use these DDL tables and relationships; live partner GPS positions are stored
in Redis GEO and are not a PostgreSQL table in this schema.

| Table | Role and key fields |
| --- | --- |
| `users` | User identity and contact data; `user_id` is the primary key. |
| `user_addresses` | Saved user addresses and coordinates; `address_id` is the primary key and `user_id` references `users`. |
| `delivery_partners` | Partner profile, vehicle type, lifecycle status, rating, and completed-delivery count; `user_id` references `users`. |
| `deliveries` | Delivery lifecycle, customer and optional partner references, pickup/dropoff contacts and coordinates, fees, and lifecycle timestamps. `delivery_id` is the primary key. |
| `delivery_offers` | Partner offers and their `SENT`, `ACCEPTED`, `REJECTED`, or `EXPIRED` status; references `deliveries` and `delivery_partners`. |
| `payments` | One payment record per delivery, customer, amount, and payment status; `delivery_id` is unique. |
| `outbox_events` | Events written transactionally with service-owned state; tracks aggregate, event type, JSON payload, and publication state. |
| `delivery_event_audit` | Delivery event history with event type and JSON payload; references `deliveries`. |

The DDL defines `delivery_status` (`REQUESTED`, `MATCHING`, `ASSIGNED`,
`PICKED_UP`, `DELIVERED`, `CANCELLED`, `FAILED`), `partner_status`
(`ACTIVE`, `OFFLINE`, `SUSPENDED`), `offer_status` (`SENT`, `ACCEPTED`,
`REJECTED`, `EXPIRED`, `CANCELLED`), `payment_status` (`PENDING`, `AUTHORIZED`,
`CAPTURED`, `FAILED`, `REFUNDED`), and `vehicle_type` (`BICYCLE`,
`MOTORCYCLE`, `CAR`, `VAN`). Real-time online/available/busy states are
represented by `partner-status` events, not by adding values to the DDL's
partner lifecycle enum.

The DDL has no dedicated payout table; persist payout records separately if
they are required, while publishing payout lifecycle events through
`payment-events`. Delivery transitions without dedicated timestamp columns
can be retained in `delivery_event_audit`.

Delivery status changes, offer writes, and payment changes should use
PostgreSQL transactions and write corresponding event records to
`outbox_events` where an event must be published. The outbox publisher emits
events to the appropriate Kafka topic and marks them published. Record
delivery-specific event history in `delivery_event_audit`. Consumers must
remain idempotent; the current DDL does not define a generic
`processed_events` table.

## End-to-end flows

### Creating and matching a delivery

1. The mobile client sends a `delivery.request` message over its WebSocket.
   The WebSocket Gateway forwards the request to the Delivery Service's
   `/delivery` endpoint using the authenticated user's identity.
2. The Delivery Service validates coordinates, writes `REQUESTED` state and an
   outbox row in one transaction, then returns the request ID.
3. The outbox publisher emits `DeliveryRequested` to `delivery-events`.
4. Matching consumes the event, queries available locations within
   1,609.344 meters in Redis GEO, and publishes offer lifecycle events to
   `delivery-events`.
5. A partner accepts through the Matching Service. A conditional transaction
   updates the delivery and `delivery_offers` records and publishes
   `DeliveryAssigned` to `delivery-events`.
6. The WebSocket Gateway delivers the assignment to authorized customer and
   partner connections.

### Partner location update

1. The partner sends an authenticated ping with `partnerId`, coordinates, and
   `timestamp`.
2. The Location Service consumes the keyed event from `partner-location`,
   atomically updates the partner's latest Redis GEO position and freshness
   timestamp, and ignores equal or older coordinates.
4. Tracking and Analytics consume location events; the WebSocket Gateway sends
   the latest location to subscribers for the partner's active delivery.

### Delivery status update

1. An authorized client or partner calls the Delivery Service.
2. The service validates the allowed state transition and updates the delivery
   status in one transaction.
3. It writes the event to `outbox_events` and publishes the corresponding
   lifecycle event to `delivery-events`.
4. Customer Tracking, Delivery Query, and Notification consumers process the
   event; the WebSocket Gateway broadcasts updates to the delivery's
   subscribers.
5. Consumers and clients tolerate duplicate or missed messages using event
   identifiers and reconnect snapshots.

### Partner status update

1. The Driver App or Assignment Service publishes `PartnerOnline`,
   `PartnerOffline`, `PartnerAvailable`, or `PartnerBusy` to `partner-status`.
2. Matching consumes the event to update its availability view; Analytics
   consumes it for reporting.

### Payment update

1. The Payment Service updates the `payments` record and publishes the
   corresponding payment or payout event to `payment-events`.
2. Finance, Analytics, and Notification consumers process the event.

## Reliability, security, and operations

- Use JWT or short-lived access tokens for APIs and WebSockets. Check that the
  authenticated user is the customer, assigned partner, or authorized admin
  for each delivery subscription.
- Apply rate limits and maximum payload sizes to location pings. Reject
  impossible coordinates and stale pings according to a documented policy.
- Use correlation IDs across HTTP, Kafka, database, and WebSocket logs.
- Monitor Kafka consumer lag, outbox age, message failures, matching latency, location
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
Kafka cluster, but should still use separate credentials and enforce
service-level table ownership and access controls.
Scale the Matching Service by Kafka partitions and the Location Ingestion
Service by request rate; scale WebSocket Gateway instances by connection count.