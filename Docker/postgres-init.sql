CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE IF NOT EXISTS customers (
  customer_id uuid PRIMARY KEY,
  first_name text NOT NULL,
  last_name text NOT NULL,
  home_address text NOT NULL,
  phone_number text,
  email_id text,
  payment_id text,
  is_delivery_partner boolean NOT NULL DEFAULT false
);

CREATE TABLE IF NOT EXISTS deliveries (
  id uuid PRIMARY KEY,
  customer_id uuid NOT NULL,
  assigned_partner_id uuid,
  status text NOT NULL CHECK (status IN
    ('pending', 'matching', 'offered', 'assigned', 'picked_up', 'delivered', 'cancelled')),
  pickup_address text NOT NULL,
  pickup_location geography(Point, 4326) NOT NULL,
  dropoff_address text NOT NULL,
  dropoff_location geography(Point, 4326) NOT NULL,
  weight_in_lb double precision NOT NULL DEFAULT 0,
  delivery_fee numeric(10, 2) NOT NULL DEFAULT 0,
  special_instructions text NOT NULL DEFAULT '',
  status_version bigint NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE deliveries
  ADD COLUMN IF NOT EXISTS weight_in_lb double precision NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS delivery_fee numeric(10, 2) NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS special_instructions text NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS deliveries_status_idx
  ON deliveries (status);

CREATE TABLE IF NOT EXISTS deliery_partner_delivery_notifications (
  delivery_id uuid NOT NULL,
  delivery_partner_id uuid NOT NULL,
  status text NOT NULL CHECK (status IN ('notified', 'accepted', 'rejected')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (delivery_id, delivery_partner_id)
);

CREATE INDEX IF NOT EXISTS delivery_partner_delivery_notifications_status_idx
  ON deliery_partner_delivery_notifications (status);

CREATE TABLE IF NOT EXISTS delivery_partner_locations (
  partner_id uuid PRIMARY KEY,
  location geography(Point, 4326) NOT NULL,
  h3_cell text NOT NULL,
  accuracy_m double precision,
  captured_at timestamptz NOT NULL,
  sequence bigint NOT NULL,
  is_available boolean NOT NULL DEFAULT false,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS partner_locations_geo_idx
  ON delivery_partner_locations USING gist (location);

CREATE INDEX IF NOT EXISTS partner_locations_h3_idx
  ON delivery_partner_locations (h3_cell)
  WHERE is_available = true;

CREATE TABLE IF NOT EXISTS processed_events (
  consumer_name text NOT NULL,
  event_id uuid NOT NULL,
  processed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (consumer_name, event_id)
);

CREATE TABLE IF NOT EXISTS outbox_events (
  id uuid PRIMARY KEY,
  aggregate_type text NOT NULL,
  aggregate_id uuid NOT NULL,
  event_type text NOT NULL,
  payload jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  published_at timestamptz
);
