# Mobile Registration and Login Flow

The Go mobile auth service implements phone verification, trusted installation
recognition, bearer-session issuance, and initial profile registration. The
mobile client calls the public HTTPS origin of `websocket_gateway`; the gateway
proxies those REST requests to the private mobile auth service. The same bearer
token is used when the client opens its WebSocket connection.
Authenticated delivery partners also send location pings to the gateway at
`POST /api/partners/me/location`; the gateway proxies these requests to the
private Location Service.

## Identity and credentials

- Phone numbers are normalized to international E.164 form and identify
  accounts.
- The app creates a cryptographically random installation secret and stores it
  in iOS Keychain (or equivalent secure storage). It sends that value as
  `deviceId`; the service stores only its SHA-256 hash.
- Session tokens are opaque bearer credentials. The app stores them securely;
  the service stores only their SHA-256 hashes.
- Use HTTPS for service requests and `wss://` for WebSocket connections.

## New user or untrusted installation

1. The app uses the gateway's public HTTPS origin as its API base URL, generates
   or loads its installation secret, then calls
   `POST /api/mobile/auth/start`:

   ```ts
   import {
     mobileAuthStart,
     mobileAuthVerify,
     setAuthTokenGetter,
     setBaseUrl,
     updateMyPartnerLocation,
     updateMyProfile,
   } from "@workspace/api-client-react";
   import * as SecureStore from "expo-secure-store";

   setBaseUrl("https://<public-gateway-origin>");
   setAuthTokenGetter(() => SecureStore.getItemAsync("mobile-access-token"));

   const started = await mobileAuthStart({ phone, deviceId });
   ```

   ```json
   {
     "phone": "+14155550123",
     "deviceId": "<secure random installation secret, at least 32 characters>"
   }
   ```

2. For an untrusted installation, the service creates a five-minute,
   single-use OTP challenge and sends the code using the configured SMS
   provider. In development only, the response includes `debugCode`.
3. The user enters the code. The app calls `POST /api/mobile/auth/verify` with
   `phone`, `deviceId`, and the six-digit `code`, then securely saves the
   returned token:

   ```ts
   const verified = await mobileAuthVerify({ phone, deviceId, code });
   await SecureStore.setItemAsync("mobile-access-token", verified.token);
   ```

   For a trusted installation, `started.next === "authenticated"` and
   `started.token` contains the newly issued token, which the app should also
   securely save. For a new installation, the response has `next === "otp"`.
4. The service verifies the code, finds or creates the user using the normalized
   phone number, trusts the installation, and issues a bearer token. Its
   response includes `needsRegistration`.
5. If `needsRegistration` is true, the app completes setup with an authenticated
   `PUT /api/profiles/me` request. Initial registration requires a role
   (`customer` or `driver`) and `displayName`:

   ```json
   {
     "role": "customer",
     "displayName": "Alex"
   }
   ```

   ```ts
   await updateMyProfile({ role: "customer", displayName: "Alex" });
   ```

6. The app uses the secure-store token for authenticated API calls and WebSocket
   connection setup. The shared client adds the bearer token to profile calls;
   the gateway forwards it to the auth service, which validates the session.
7. When a delivery partner shares a location update, the app calls the public
   gateway with only coordinates. The Location Service validates the bearer
   session and derives the partner identity from it:

   ```ts
   await updateMyPartnerLocation({ latitude, longitude });
   ```

   The endpoint rejects users without a `driver` profile. Do not send a user or
   partner ID; the server stamps the update time and uses an ordered Redis
   upsert to prevent stale coordinates from replacing a newer location.

## Returning user

On a previously trusted installation, `POST /api/mobile/auth/start` returns
`next: "authenticated"` and a new bearer token. For an unrecognized or revoked
installation, the user verifies a new OTP; the service returns the existing
account rather than creating a duplicate.

The same phone number always resolves to the same user ID. A device secret
already associated with a different account cannot be transferred merely by
verifying another phone number.

## Sessions and logout

Mobile sessions are device-scoped and expire after the configured session TTL
(30 days by default). `POST /api/mobile/auth/logout` revokes the current
session. The WebSocket gateway checks the same `mobile_sessions` and
`trusted_mobile_devices` records and disconnects revoked or expired sessions.
When a token expires, the app should start phone verification again.

## Service and SMS configuration

The service lives in `mobile_auth_service/`. The consolidated
`sql/postgres-ddl.sql` includes the mobile authentication challenge table for
new database setups; apply
`mobile_auth_service/migrations/001_mobile_auth_challenges.sql` to existing
databases that do not yet have the table. In production, configure
`SMS_PROVIDER_URL`, `SMS_PROVIDER_BEARER_TOKEN`, and a secret `OTP_PEPPER` of
at least 32 characters. The SMS endpoint must use HTTPS and accept a JSON body
containing `phone` and `code`.

Requests need HTTPS to the public gateway. Never expose OTPs, installation
secrets, or bearer tokens in logs; do not put bearer tokens in WebSocket URLs.

## Customer and driver operations

The mobile client calls the public gateway with the session bearer token:

- `POST /api/deliveries` creates a delivery for a customer profile. The gateway
  checks the account role and forwards the request to Delivery Service using its
  configured internal authentication.
- `POST /api/partners/me/offers/accept` accepts an offer for a driver profile.
  The client sends only `offerId`; the gateway derives the partner user ID from
  the authenticated session before calling Matching Service.
- `POST /api/partners/me/location` forwards driver coordinates to Location
  Service. Drivers explicitly start and stop location sharing in the app.
- Native WebSocket clients connect to `/ws` with the bearer token in the
  `Authorization` header. Browser clients first call
  `POST /api/mobile/ws-ticket`, then pass the short-lived, one-use ticket as an
  `rr-ticket.<ticket>` WebSocket subprotocol. Never put a session token or
  ticket in the WebSocket URL. Add browser preview origins to
  `WEBSOCKET_ALLOWED_ORIGINS`.

Delivery status and driver offers arrive as live notification callbacks. The
current backend does not expose a delivery history or missed-event replay
endpoint, so the app stores the deliveries and offers it has already received
on the device.
