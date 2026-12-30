# Delivery Backend Architecture

## Goals

- Accept grocery delivery requests from the web app's backend through a Go
  HTTPS service authenticated with mutual TLS.
- Assign one of a small, static set of delivery partners from the pickup
  state, without location-based filtering.
- Keep delivery writes and lifecycle events durable with PostgreSQL
  transactions, an outbox, and Azure Event Grid Basic.
- Keep the existing delivery milestone and notification event flows.
- Provision delivery partner accounts directly in PostgreSQL; do not expose
  partner registration or profile-creation endpoints.

## Logical architecture

```mermaid
flowchart LR
    web[Web app]
    bff[Web app backend]
    delivery[Delivery Service<br/>Go HTTPS + mTLS]
    matching[Matching Service]
    outbox[Outbox Service]

    subgraph postgres[PostgreSQL]
        partners[(delivery_partners)]
        states[(delivery_state_partners)]
        deliveries[(deliveries)]
        events[(outbox_events and delivery_event_audit)]
    end
    eventGrid[Azure Event Grid Basic]
    web --> bff
    bff -->|HTTPS with client certificate| delivery
    delivery -->|delivery + request outbox transaction| deliveries
    outbox --> events
    events --> outbox
    outbox --> eventGrid
    eventGrid -->|HTTPS push| matching
    matching --> states
    matching --> partners
    matching -->|assign by pickup state| deliveries
    matching -->|assignment outbox transaction| events
    deliveryEvents --> analytics
```

The web browser does not hold a client certificate. The web app's backend
authenticates to the Delivery Service with mTLS. The certificate identifies
that calling application; it does not identify a customer. A `customerId` in
the request body is an external business reference, not an authentication
credential or a reference to a customer account in this service.

## Request and event paths

| Path | Transport | Purpose |
| --- | --- | --- |
| Web app backend to Delivery Service | HTTPS with mTLS | Submit delivery requests |
| Delivery Service to PostgreSQL | PostgreSQL transaction | Store delivery and `DeliveryRequested` outbox event atomically |
| Outbox Service to Event Grid | HTTPS publish | Publish committed lifecycle events |
| Event Grid to Matching Service | HTTPS webhook | Assign the mapped partner by pickup state |
| Matching Service to PostgreSQL | PostgreSQL transaction | Assign partner and write `DeliveryAssigned` event atomically |
| Services to PostgreSQL | PostgreSQL transactions | Store lifecycle, partner, and audit records |

Event Grid is the asynchronous event backbone. Synchronous delivery creation
returns after PostgreSQL commits; partner assignment follows asynchronously.

## Delivery request and state assignment

1. The web app backend sends `POST /delivery` over mTLS. The request includes
   an external customer UUID, pickup/dropoff contacts, addresses, states, and
   coordinates.
2. The Delivery Service validates the request, writes the delivery as
   `REQUESTED`, and writes `DeliveryRequested` to `outbox_events` in one
   transaction.
3. The Outbox Service publishes the event to an Azure Event Grid Basic topic.
4. Event Grid pushes the event to the Matching Service webhook, which finds the
   configured partner in `delivery_state_partners`.
5. In one transaction, Matching updates `partner_user_id`, status, and
   `assigned_at`, then writes `DeliveryAssigned` to the outbox and audit table.
6. If no mapping exists, the request remains `REQUESTED`; Matching
   retries it using the PostgreSQL `matching_event_retries` table. Alert
   operations about requests that remain unassigned.

The `delivery_state_partners` table supports exactly one partner per state;
one partner can serve multiple states. State keys are uppercase, for example:

```sql
INSERT INTO delivery_state_partners (state_code, partner_user_id)
VALUES ('CA', '<partner-user-uuid>');
```

There are no partner coordinates, Redis GEO searches, location freshness
checks, radius expansion, or offers in assignment.

## Services

### Delivery Service

The Go HTTPS service accepts `POST /delivery` only from clients presenting a
certificate verified against its configured client CA. It validates the
request body, including `customerId`, and persists the request and outbox
event atomically. It also exposes a partner milestone endpoint for the
authenticated web application backend.

### Matching Service

The Matching Service consumes `DeliveryRequested`, maps pickup state to a
partner, and performs assignment in a conditional PostgreSQL transaction. It
has no Redis dependency. Missing mappings are retried; requests are not
silently discarded.

### Outbox Service

The Outbox Service publishes committed delivery events to Azure Event Grid
Basic. The Matching Service exposes an Event Grid schema webhook at
`POST /api/events`, including subscription validation handling.

## PostgreSQL data model

The authoritative schema is [postgres-ddl.sql](../sql/postgres-ddl.sql).

| Table | Role |
| --- | --- |
| `delivery_partners` | Partner identity, contact information, single saved address, and delivery summary metrics |
| `delivery_state_partners` | Unique pickup-state to partner mapping |
| `deliveries` | Customer, assigned partner, addresses, coordinates, status, and timestamps |
| `outbox_events` | Transactional events waiting for Event Grid publication |
| `matching_event_retries` | Original delivery event payloads and retry times for missing state mappings |
| `delivery_event_audit` | Delivery lifecycle and assignment history |

Create schema changes through SQL migrations. Existing databases must apply
`sql/migrations/001_delivery_state_partners.sql` before the new Matching
Service is deployed.

## Security and operations

- Keep the Delivery Service private to the web backend and explicitly
  authorized internal callers. Require verified client certificates; do not
  trust an `X-User-Id` header as app authentication.
- Protect client private keys and rotate them. Do not mount the client CA
  private key into application containers.
- Validate the request's `customerId` format; treat it as data, not proof of
  customer identity.
- Never create partner accounts from public API requests.
- Use PostgreSQL transactions for state changes and their outbox records.
  Event Grid delivery is at least once, so webhook processing must be
  idempotent.
- Monitor outbox age, Event Grid delivery failures, delivery assignment retries,
  and database connection saturation.
- Keep partner/customer contact data and precise coordinates out of logs.
- Use TLS for all service boundaries, keep Event Grid access keys and webhook
  tokens secret, and scope database credentials by service.
