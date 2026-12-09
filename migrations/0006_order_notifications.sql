CREATE TABLE order_notifications (
    order_number bigint PRIMARY KEY REFERENCES guest_orders(number) ON DELETE CASCADE,
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    sent_at timestamptz
);

CREATE INDEX order_notifications_due ON order_notifications (next_attempt_at, order_number)
    WHERE sent_at IS NULL;

CREATE TABLE order_notification_attempts (
    order_number bigint NOT NULL REFERENCES order_notifications(order_number) ON DELETE CASCADE,
    attempt integer NOT NULL,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz,
    result text,
    PRIMARY KEY (order_number, attempt)
);

CREATE FUNCTION queue_order_notification() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO order_notifications (order_number) VALUES (NEW.number);
    RETURN NEW;
END
$$;

CREATE TRIGGER guest_order_notification AFTER INSERT ON guest_orders
    FOR EACH ROW EXECUTE FUNCTION queue_order_notification();
