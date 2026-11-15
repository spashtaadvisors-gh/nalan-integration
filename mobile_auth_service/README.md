# Mobile Auth Service

This Go service implements mobile phone verification, user/session creation,
and profile registration. Mobile clients call the public gateway; the
`websocket_gateway` proxies the documented auth and profile HTTP routes here.
Keep the service private on the internal service network and do not expose its
HTTP listener publicly.

## Endpoints

- `POST /api/mobile/auth/start` accepts `phone` and `deviceId`. It returns an
  OTP challenge for an untrusted installation, or a session token for a
  recognized trusted installation.
- `POST /api/mobile/auth/verify` accepts `phone`, `deviceId`, and a six-digit
  `code`. A successful verification finds or creates the user by normalized
  international phone number, trusts the installation, issues a bearer token,
  and returns `needsRegistration`.
- `PUT /api/profiles/me` completes registration for an authenticated user.
  First-time registration requires a `role` (`customer` or `driver`) and
  `displayName`. Registering as a driver also creates a `delivery_partners`
  row with vehicle type `CAR` and status `ACTIVE`, unless one already exists.
  The endpoint also supports the fields in the API `ProfileInput` schema.
- `GET /api/profiles/me` returns the authenticated user's profile.
- `POST /api/mobile/auth/logout` revokes the bearer session.
- `GET /healthz` checks the database connection.

Requests must use HTTPS to the public gateway. The gateway forwards requests
to this service over the private Docker network using HTTP.

## Database

The service uses the current application schema from `lib/db`, including
`users`, `profiles`, `trusted_mobile_devices`, and `mobile_sessions`.
`users.user_id` is the canonical UUID used across the services. The auth
response retains its existing `user.id` JSON field for client compatibility.
The consolidated `sql/postgres-ddl.sql` also creates
`mobile_auth_challenges` for new database setups. Apply the migration to an
existing database that does not yet have the table, from the repository root:

```sh
psql "$PSQL_DATABASE_URL" -f mobile_auth_service/migrations/001_mobile_auth_challenges.sql
```

The challenge table stores only an HMAC-SHA-256 of each OTP; challenges expire
after five minutes, allow at most five verification attempts, and are deleted
after 24 hours.

Point the service at the shared PostgreSQL database used by the mobile auth
and delivery services.

## Configuration

Required:

- `DATABASE_URL`

Optional:

- `LISTEN_ADDR` (default `:8080`)
- `APP_ENV` (`production` by default; use `development` only for local testing)
- `MOBILE_SESSION_TTL` (default `720h`, Go duration format)
- `OTP_PEPPER` (required in production; at least 32 characters, used to HMAC
  OTPs before storage)
- `SMS_PROVIDER_URL` (required in production; HTTPS endpoint receiving a JSON
  body with `phone` and `code`)
- `SMS_PROVIDER_BEARER_TOKEN` (required in production; sent as bearer auth)

The SMS provider must return a 2xx response in production. In development,
external SMS delivery is skipped; `/api/mobile/auth/start` logs the OTP and
returns it as `debugCode` for local testing. Never use development mode in
production, because development OTPs are exposed in logs and responses.

## Run

```sh
APP_ENV=development DATABASE_URL='postgres://...' go run .
go test ./...
```

The mobile app should store the installation secret and bearer token using
platform-secure storage. The service stores only their SHA-256 hashes.
