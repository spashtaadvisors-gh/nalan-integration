# SwiftShift — Delivery App

## Overview
A full-stack location-enabled delivery platform connecting customers, drivers, and admins in real time.

## Tech Stack
- **Frontend**: React + Vite, TanStack Query, shadcn/ui, Tailwind CSS, Leaflet/OpenStreetMap, Wouter
- **Backend**: Express.js, Drizzle ORM, Drizzle-Zod
- **Database**: PostgreSQL (Replit managed)
- **Auth**: Replit Auth (Log in with Replit)
- **Geocoding**: Nominatim (OpenStreetMap) for address autocomplete
- **Geolocation**: Browser Geolocation API (`watchPosition`) for live driver tracking

## Architecture
- `shared/schema.ts` — Drizzle schema + Zod insert schemas for both frontend and backend
- `shared/routes.ts` — Typed API route definitions shared across client/server
- `server/storage.ts` — `IStorage` interface + `DatabaseStorage` class for all DB operations
- `server/routes.ts` — Express route handlers (thin, delegate to storage)
- `client/src/` — React SPA

## Key Features

### Customer Role
- Create delivery requests with Nominatim address autocomplete and map pin picker
- Set pickup/dropoff with optional package weight and driver instructions (notes)
- Distance-based price estimation (auto-suggest: $3 base + $1.80/km)
- Real-time order tracking with live driver position on embedded map
- Status-change toast notifications when driver accepts, picks up, or delivers
- Cancel pending deliveries (only before a driver accepts)
- Delivery history tab

### Driver Role
- Toggle availability on/off
- See pending orders (only when available) with haversine-based distance chips
- Location filters: pickup radius (km) + max package weight (kg)
- Atomic delivery claiming — concurrency-safe `POST /api/deliveries/:id/claim`; race conditions show "Already taken" toast
- Confirm pickup → confirm delivery flow
- Live map: driver position + pickup/dropoff markers for active jobs
- Earnings strip showing total payout (90%), completed count, active jobs
- "My Tasks" tab split into Active / Completed sections

### Admin Role
- System overview stats (total deliveries, pending/in-progress/delivered, users, drivers)
- Hanging delivery alert with one-click bulk reconciliation (reset to pending)
- Deliveries table with text search + status filter; per-row status change, unassign driver, delete
- Users table with text search and inline role change (customer/driver/admin)
- Transactions table: gross, 10% platform fee, driver payout

## Database Schema
### `profiles`
userId, role (customer/driver/admin), isAvailable, currentLat/Lng, displayName, phone, defaultAddress + coords, serviceRadiusKm, maxWeightKg

### `deliveries`
customerId, driverId, pickupAddress + lat/lng, dropoffAddress + lat/lng, status (pending/assigned/picked_up/delivered), description, price (cents), weightKg, notes, createdAt

## Polling
- Customer/driver delivery lists: 5 seconds (background polling disabled)
- Admin data: 15 seconds

## Running
Workflow `Start application` runs `npm run dev` — serves Express backend + Vite frontend on port 5000.
