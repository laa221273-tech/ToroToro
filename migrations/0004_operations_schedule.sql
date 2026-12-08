CREATE TABLE restaurant_schedule (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    settings jsonb NOT NULL
);

INSERT INTO restaurant_schedule (settings)
SELECT jsonb_build_object(
    'weekly', jsonb_object_agg(day::text, '{"open":"14:00","close":"23:00"}'::jsonb),
    'exceptions', '{}'::jsonb,
    'paused', false,
    'preordersEnabled', true,
    'preordersWhenClosed', false,
    'prepMinutes', 40,
    'intervalMinutes', 15,
    'contactPhone', '+7 (909) 542-77-74'
) FROM generate_series(1, 7) AS day;

CREATE TABLE restaurant_delivery_tariff (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    city_fee_kopecks bigint NOT NULL CHECK (city_fee_kopecks BETWEEN 0 AND 9007199254740991)
);
INSERT INTO restaurant_delivery_tariff (city_fee_kopecks) VALUES (15000);

ALTER TABLE guest_orders
    ADD COLUMN scheduled_for timestamptz,
    ADD COLUMN delivery_message text;

ALTER TABLE menu_items
    ADD COLUMN discount_price_kopecks bigint
    CHECK (discount_price_kopecks BETWEEN 0 AND price_kopecks);
