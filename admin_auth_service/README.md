# Admin Auth and Driver Admin Service

This Go service serves the driver Admin webpage and provides email-code
authentication plus bearer-session APIs.

## Flow

1. Matching assigns a delivery and emails the partner a six-digit code and
   Admin webpage link.
2. The driver opens `/admin`, requests a one-time email code, verifies it, and
   receives a bearer session that expires after 24 hours.
3. The webpage displays the authenticated partner's name, active requests in
   the **Pending** tab, and completed requests in **Delivery History**. State
   badges show pending in maroon, picked up in yellow, and delivered in green.
   Selecting a delivery opens its customer name, order date, and delivery
   address.
4. The driver moves a delivery through `ASSIGNED` (shown as Pending) ->
   `PICKED_UP` -> `DELIVERED`. Completed deliveries appear in Delivery History.
   The service forwards milestones to Delivery Service over mTLS and includes
   the authenticated partner identity.

## API

- `POST /api/admin/auth/verify`
- `POST /api/admin/auth/request-code`
- `POST /api/admin/auth/logout`
- `GET /api/admin/profile`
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
- `SMTP_HOST` for sign-in code delivery

Optional:

- `LISTEN_ADDR` (default `:8446`)
- `DELIVERY_SERVICE_URL` (default `https://delivery-service:8443`)
- `SMTP_PORT` (default `587`)
- `SMTP_FROM` (default `no-reply@routerunner.local`)
- `SMTP_USERNAME` and `SMTP_PASSWORD` when the SMTP server requires authentication

With `APP_ENV=dev` or `APP_ENV=development` (the default), the service logs the
sign-in code and does not send it over SMTP, even if `SMTP_HOST` is configured.
In other environments, configure SMTP before requesting codes. Codes expire
after 10 minutes, allow up to five verification attempts, and new codes are
limited to one per partner per minute.
Existing databases must allow login challenges with no associated delivery:

```sh
psql "$PSQL_DATABASE_URL" -f sql/migrations/001_admin_login_otp.sql
```
