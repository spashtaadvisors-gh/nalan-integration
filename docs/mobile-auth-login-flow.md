# Mobile App Login Flow

This document describes authentication for the Routerunner iOS/mobile app.
Phone-number verification is the user-facing login method. The server-generated
`user_id` identifies the account permanently, while each device receives its own
session and tokens.

## Identity and credentials

- Normalize phone numbers to a consistent international format before lookup.
- Use the verified phone number to find or create an account.
- Generate an immutable server-side `user_id` for every account.
- Never use a device identifier as the account identity.
- Store access and refresh tokens in the iOS Keychain (or the equivalent secure
  platform storage).
- Use HTTPS for authentication and `wss://` for WebSocket connections.

An access token should be short-lived. A refresh token should be long-lived,
revocable, and associated with a specific device session.

## 1. New user installs and registers

1. The user installs and opens the app.
2. The app asks for the user's phone number.
3. The app sends an HTTPS request:

   ```http
   POST /api/auth/send-phone-otp
   ```

4. The server normalizes the number, generates a short-lived one-time code,
   stores a rate-limited OTP record, and sends the code by SMS.
5. The user enters the code in the app.
6. The app sends:

   ```http
   POST /api/auth/verify-phone-otp
   ```

7. The server verifies that the code is valid, unused, and unexpired. It creates
   a `users` row when the phone number is not already registered and returns the
   new `user_id`.
8. The app completes required profile setup, such as display name and role.
9. The server creates a device session and returns an access token and refresh
   token.
10. The app stores the tokens securely and uses the access token for API calls.

The server must not create a second account if the same normalized phone number
is submitted again.

## 2. Existing user logs in

1. The user opens the app and enters the phone number associated with the
   account.
2. The app requests an OTP using:

   ```http
   POST /api/auth/send-phone-otp
   ```

3. The user enters the received code.
4. The app submits the code to:

   ```http
   POST /api/auth/verify-phone-otp
   ```

5. The server finds the existing user by normalized phone number and obtains
   the existing `user_id`.
6. The server creates or refreshes a device session and returns new access and
   refresh tokens.
7. The app stores the tokens in the Keychain and loads the user's profile and
   deliveries.

The login flow must not replace the user's `user_id`. Existing deliveries,
profile data, and history remain associated with the same account.

## 3. Existing user moves to a new device

1. The user installs the app on the new device.
2. The app requests an OTP for the user's existing phone number.
3. The user verifies the OTP.
4. The server looks up the existing account:

   ```text
   normalized phone number -> existing user_id
   ```

5. The server creates a new device session and issues new tokens for the new
   device. The old device session remains active unless the user signs out of
   all devices or an administrator revokes it.
6. The new app stores its tokens securely and loads the existing account data.
7. The app registers the new device's push-notification token separately from
   the account identity.

The old and new devices may therefore have different session and refresh-token
records while sharing the same `user_id`:

```text
old device -> session A -> user_id
new device -> session B -> user_id
```

If the old device is lost, the user should be able to revoke that device
session without deleting the account.

## Token and WebSocket usage

For authenticated API requests, send the access token as a bearer token:

```http
Authorization: Bearer <access-token>
```

When opening the WebSocket, authenticate the connection with the access token.
After the gateway verifies the token, the app can subscribe to authorized
deliveries:

```json
{
  "type": "subscribe",
  "delivery_id": "123"
}
```

The gateway derives `user_id` from the verified token, checks authorization for
the delivery, and never trusts a client-supplied user ID.

When an access token expires, the app refreshes it over HTTPS. If refreshing
fails, it clears the stored credentials and requires phone verification again.
After a network disconnect, it reconnects with a valid access token and
resubscribes to its authorized deliveries.

## Security and recovery requirements

- Expire OTPs quickly and allow each OTP to be used only once.
- Rate-limit OTP requests, verification attempts, and phone numbers.
- Avoid logging OTP values, access tokens, or refresh tokens.
- Use secure transport in every non-local environment.
- Support explicit logout, refresh-token rotation, and session revocation.
- Treat a changed or recycled phone number as an account-recovery case; do not
  automatically merge accounts.
- Do not put access tokens in WebSocket URL query parameters because URLs may be
  logged.

The current server already implements phone and email OTP endpoints and stores
the authenticated user ID in a server session. A mobile-token implementation
can preserve the same OTP verification steps while replacing the browser-style
session cookie with device-scoped access and refresh tokens.
