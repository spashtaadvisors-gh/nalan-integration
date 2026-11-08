CREATE INDEX IF NOT EXISTS idx_deliveries_customer_history
    ON deliveries(customer_user_id, created_at DESC, delivery_id DESC);
CREATE INDEX IF NOT EXISTS idx_deliveries_partner_history
    ON deliveries(partner_user_id, created_at DESC, delivery_id DESC);
CREATE INDEX IF NOT EXISTS idx_deliveries_customer_active
    ON deliveries(customer_user_id, created_at DESC, delivery_id DESC)
    WHERE lower(status) NOT IN ('delivered', 'cancelled', 'failed');
CREATE INDEX IF NOT EXISTS idx_deliveries_partner_active
    ON deliveries(partner_user_id, created_at DESC, delivery_id DESC)
    WHERE lower(status) NOT IN ('delivered', 'cancelled', 'failed');
