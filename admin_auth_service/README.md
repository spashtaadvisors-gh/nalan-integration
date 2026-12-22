# Admin Auth and Driver Admin Service

This Go service serves the driver Admin webpage and provides email-code
authentication plus bearer-session APIs.

## Flow

1. Matching assigns a delivery and emails the partner a six-digit code and
   Admin webpage link.
2. The driver opens `/admin`, enters the email and code, and receives a bearer
   session valid for 12 hours by default.
3. The webpage lists only deliveries assigned to that partner in `ASSIGNED`
   or `PICKED_UP` state.
4. The driver moves a delivery through `ASSIGNED` -> `PICKED_UP` ->
   `DELIVERED`. The service forwards each milestone to Delivery Service over
   mTLS and includes the authenticated partner identity.

## API

- `POST /api/admin/auth/verify`
- `GET /api/admin/deliveries`
- `POST /api/admin/deliveries/{delivery_id}/picked-up`
- `POST /api/admin/deliveries/{delivery_id}/delivered`
- `GET /healthz`

Protected endpoints require `Authorization: Bearer <session-token>`.

## Configuration

Required:

- `DATABASE_URL`
- Delivery mTLS client certificate and key
- Delivery server CA certificate

Optional:

- `LISTEN_ADDR` (default `:8446`)
- `DELIVERY_SERVICE_URL` (default `https://delivery-service:8443`)
- `ADMIN_SESSION_TTL` (default `12h`)
