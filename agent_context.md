# RouteRunner Agent Context

This file is a collaborator-facing handoff for future agents working on the RouteRunner project. It records the product shape, architecture, important non-obvious decisions, local operating commands, verification status, and known follow-up work. It contains no secret values.

## Product

RouteRunner is a local delivery marketplace:

- Customers create delivery requests with pickup/dropoff addresses, coordinates, description, and offered price.
- Drivers browse available deliveries, claim jobs, update delivery status, and manage availability/capacity/service radius.
- Users can switch between customer and driver roles when their profile allows it.
- The existing web app remains supported.
- The new Expo/iOS app is intended to provide the same core functionality against the same API and database.

The existing web source still contains some `SwiftShift` labels and copy. The current mobile artifact uses the `RouteRunner` name. Do not change the web branding incidentally while working on mobile unless explicitly asked.

## Workspace layout

This is a PNPM workspace:

```text
artifacts/
  api-server/       Express API and authentication
  routerunner/      Existing React/Vite web app
  routerunner-ios/  Expo Router mobile app
  mockup-sandbox/   Design/component preview server
lib/
  db/               Drizzle/PostgreSQL schema
  api-spec/         OpenAPI source of truth
  api-client-react/ Generated React Query client/hooks
  api-zod/          Generated Zod schemas/types
scripts/            Workspace/post-merge helpers
```

Important source-of-truth locations:

- Web visual tokens: `artifacts/routerunner/src/index.css`
- Mobile app configuration: `artifacts/routerunner-ios/app.json`
- Mobile navigation/root providers: `artifacts/routerunner-ios/app/_layout.tsx`
- Mobile authentication state: `artifacts/routerunner-ios/components/AuthContext.tsx`
- Mobile authentication and registration: `mobile_auth_service/`
- API business routes: `artifacts/api-server/src/routes/routes.ts`
- Database schema: `lib/db/src/schema/models/`
- API contract: `lib/api-spec/openapi.yaml`
- Generated clients: `lib/api-client-react/src/generated/` and `lib/api-zod/src/generated/`

## Run and verify

Use PNPM; do not use npm or yarn.

```bash
# Full workspace checks
pnpm run typecheck
pnpm run build

# Targeted checks
pnpm --filter @workspace/routerunner-ios run typecheck
pnpm --filter @workspace/api-server run typecheck
pnpm run typecheck:libs
pnpm dlx expo-doctor@latest artifacts/routerunner-ios

# Regenerate API clients after changing OpenAPI
pnpm --filter @workspace/api-spec run codegen

# Development database schema flow
pnpm --filter @workspace/db run push
```

The configured workflows are:

- `artifacts/routerunner: web` — existing web app
- `artifacts/api-server: API Server` — API server
- `artifacts/routerunner-ios: expo` — Expo mobile preview
- `artifacts/mockup-sandbox: Component Preview Server` — design preview

The mobile artifact preview path is `/routerunner-ios/`.

The mobile development command injects the API domain through `EXPO_PUBLIC_DOMAIN` from the Replit development domain. Mobile requests use the shared generated client with `setBaseUrl()` and bearer authentication; do not hardcode localhost or a production URL in app code.

## Authentication and identity

iOS apps cannot read the device IMEI. RouteRunner therefore uses:

1. Phone number as the canonical account identity.
2. A cryptographically random installation secret generated with Expo Crypto and stored in iOS Keychain through Expo SecureStore.
3. Only a SHA-256 hash of that installation secret is stored in PostgreSQL.
4. An unknown installation must complete phone OTP verification before the installation is trusted.
5. After verification, the API issues a bearer session token. The raw token is returned to the app and stored in SecureStore; only its SHA-256 hash is stored server-side.
6. Users without a profile are routed to mobile registration after OTP verification.

Mobile authentication and registration are implemented by the standalone Go
service in `mobile_auth_service/`. The mobile client uses the public gateway
origin via the shared client's `setBaseUrl()`; the gateway proxies the mobile
auth and `/api/profiles/me` paths to the private Go service. Web cookie
authentication remains the responsibility of the existing web API service.
Both services use the same PostgreSQL schema.

Relevant endpoints:

- `POST /api/mobile/auth/start`
- `POST /api/mobile/auth/verify`
- `POST /api/mobile/auth/logout`
- Authenticated profile, role, and delivery endpoints under `/api`

Security requirements:

- Never persist or log raw installation secrets, IMEIs, bearer tokens, or OTP codes.
- Never return `debugCode` in production.
- Development may return `debugCode` because real SMS delivery is not currently integrated.
- Mobile bearer sessions expire after the configured mobile session TTL and can be revoked on logout.
- Apply `mobile_auth_service/migrations/001_mobile_auth_challenges.sql` before deployment.
- Production requires an HTTPS SMS provider, `SMS_PROVIDER_BEARER_TOKEN`, and a 32-character-or-longer `OTP_PEPPER`.
- Do not request or expose credentials in chat.

Database tables added for mobile identity/session support:

- `trusted_mobile_devices`
- `mobile_sessions`

The development database already has these new tables applied. A normal Drizzle push encountered an interactive prompt about an existing `users_phone_unique` constraint and possible truncation; do not accept destructive truncation. If schema work is needed, inspect the diff and apply only safe, non-destructive changes.

## Mobile app behavior

The Expo app currently includes:

- Phone number start flow
- OTP verification
- Registration routing for users without profiles
- Customer and driver role-aware delivery dashboard
- Pull-to-refresh and loading/empty/error states
- Customer delivery creation
- GPS permission handling
- Native map pins for pickup/dropoff with manual coordinate inputs when GPS is unavailable
- Delivery detail screen
- Customer cancellation
- Driver claiming
- Delivery status progression
- Profile editing
- Driver availability, capacity, and service radius
- Role switching
- Bearer logout/revocation

Navigation uses `NativeTabs` when Expo Liquid Glass support is available and classic Expo Router `Tabs` with BlurView fallback otherwise. The Create tab remains routable for native-tab compatibility; the create screen must gate non-customer users with a clear role-aware state.

Native maps are isolated behind:

- `artifacts/routerunner-ios/components/MapComponents.tsx`
- `artifacts/routerunner-ios/components/MapComponents.web.tsx`

Keep this separation. Importing `react-native-maps` directly into an Expo web bundle causes Metro to resolve React Native internals and fail.

## Mobile brand system

The mobile app should match the web app:

- Body font: Plus Jakarta Sans
- Display/headings: Outfit
- Background: approximately `#F8FAFB`
- Foreground: approximately `#0F1729`
- Primary: approximately `#613CDC`
- Accent: approximately `#7A19E6`
- Destructive: approximately `#EB4747`
- Border: approximately `#DDE2EA`
- Base radius: approximately 12px

Use the existing RouteRunner favicon mark from `artifacts/routerunner/public/` for the mobile icon/splash. The mobile icon is stored at `artifacts/routerunner-ios/assets/images/icon.png`.

## Replit and Expo notes

The mobile workflow can use `REPLIT_EXPO_SESSION_SECRET` to authenticate `create-launch` before starting Expo. Never print or inspect the secret value.

If Expo Go reports that a user is signed into Expo Go but not the Expo CLI:

- Do not ask the user to paste credentials or session values into chat.
- Prefer restarting the configured `artifacts/routerunner-ios: expo` workflow so its managed session-login step runs.
- Treat Expo Go account state and the Replit workflow’s managed CLI session as separate concerns.
- The app code itself should not contain Expo account credentials.

Expo compatibility:

- Expo SDK is 57.
- `react-native-maps` is intentionally pinned to the version currently used by this app and excluded from Expo’s automatic install-version check because upgrading it can change native behavior.
- `expo-doctor` should still pass after dependency or configuration changes.
- The app config uses the `expo-splash-screen` plugin rather than an obsolete top-level splash field.

## API and generated-code rules

When changing an endpoint:

1. Update `lib/api-spec/openapi.yaml`.
2. Regenerate `api-client-react` and `api-zod`.
3. Update server routes and mobile/web consumers.
4. Run workspace typechecks.

Do not hand-edit generated code unless fixing a generated-output formatting artifact that will not survive regeneration. A generated client change must remain consistent with the OpenAPI contract.

Delivery prices are represented in the server’s expected unit. The mobile create flow accepts a user-facing dollar decimal and converts it to cents before sending the request, matching existing web/server behavior. Do not invent coordinates, prices, delivery records, or fallback location values.

## Current verification status

Completed checks:

- Mobile TypeScript check passed.
- API TypeScript check passed.
- Shared library TypeScript build passed.
- Expo Doctor passed all checks after configuration cleanup.
- API smoke flow passed through the shared proxy:
  - Unknown device returned OTP challenge.
  - OTP verification issued a bearer token and registration state.
  - Profile registration succeeded.
  - Delivery listing returned an array.
  - Logout revoked the bearer token.
  - The same trusted device was recognized on the next auth start.
- Metro successfully bundled the Expo web entry after maps were isolated by platform.

The latest root-layout change allows the web preview to render immediately while fonts load. The preview now shows the branded login screen. Expo’s browser runtime still displays a development-only React Native Web warning about an unexpected text node; native iOS navigation is unaffected. The workflow also reports that the optional React Native DevTools binary cannot load `libglib-2.0.so.0`; Metro itself starts and bundles successfully.

## Known deferred work

These are genuine follow-ups, not reasons to add mock behavior to the current app:

- Integrate a real SMS provider for production phone OTP delivery. Development `debugCode` is intentional until that integration exists.
- Add automated API tests for OTP replay protection, trusted-device recognition, bearer revocation, role routing, and delivery authorization.
- Normalize remaining web-facing `SwiftShift` copy to RouteRunner in a dedicated branding pass.
- Existing product follow-up ideas include warning users before switching roles with active deliveries and allowing a custom map-drawn driver service area.

Avoid duplicating or recreating existing follow-up tasks when adding new tasks.

## Working principles

- Preserve existing web behavior while extending the API for mobile.
- Prefer real API/database behavior over mock or placeholder data.
- Keep changes narrow and conventional for the workspace.
- Verify the entire request after a coherent batch of edits.
- Restart only the relevant configured workflow after code, dependency, or run-command changes.
- Read current code before relying on this handoff; this file is a guide, not a substitute for source inspection.