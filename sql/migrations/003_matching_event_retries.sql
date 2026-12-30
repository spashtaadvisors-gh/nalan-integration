CREATE TABLE IF NOT EXISTS matching_event_retries (
    delivery_id UUID PRIMARY KEY REFERENCES deliveries(delivery_id) ON DELETE CASCADE,
    event_id VARCHAR(256) NOT NULL,
    payload JSONB NOT NULL,
    retry_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS matching_event_retries_due_idx
    ON matching_event_retries(retry_at);
