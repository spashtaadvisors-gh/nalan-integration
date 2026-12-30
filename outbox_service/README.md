# Outbox service

`outbox-service` runs as a background worker and continuously polls the
PostgreSQL `outbox_events` table for rows with
`published = false`. It publishes each event as a single Event Grid schema
event to the configured Azure Event Grid Basic topic. The Event Grid event
includes the outbox event ID, event type, aggregate subject, timestamp, and
original payload. A row is marked published and receives `published_at` only
after Event Grid accepts the event. The publish
and database update use a row-locking transaction with `SKIP LOCKED` so
multiple worker instances can share the queue.
The worker immediately reads another batch when it publishes events, and waits
for `OUTBOX_POLL_INTERVAL` when there are no events or when a batch fails.
Transient database or Event Grid failures are logged and retried until the worker
receives SIGINT or SIGTERM.

Delivery is at least once: if Event Grid accepts an event but the database
transaction fails before it commits, that event may be published again.
Consumers should deduplicate using `event_id` in the payload.

## Configuration

Required:

```text
DATABASE_URL
EVENT_GRID_TOPIC_ENDPOINT
```

Optional:

```text
OUTBOX_POLL_INTERVAL=2s
OUTBOX_BATCH_SIZE=50
```

`EVENT_GRID_TOPIC_ENDPOINT` is the topic endpoint URL including the Event Grid
API version query parameter. The publisher uses HTTPS and requests an Entra
access token using `DefaultAzureCredential`, then sends it as a bearer token.
In Azure Container Apps, this uses the app's system-assigned managed identity.
Assign that identity the **EventGrid Data Sender** role on the Event Grid topic.

For local Docker runs, configure a service principal with
`AZURE_TENANT_ID`, `AZURE_CLIENT_ID`, and `AZURE_CLIENT_SECRET`; the startup
script passes those variables to the container when all are provided.

Build from the repository root:

```sh
docker build \
  --tag outbox-service:latest \
  --file Docker/outbox-service.Dockerfile \
  outbox_service
```

Use `scripts/start-outbox-service.sh` to run the service with the configured
database URL.
