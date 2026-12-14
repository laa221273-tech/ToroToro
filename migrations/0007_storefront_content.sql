CREATE TABLE storefront_content (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    message text NOT NULL DEFAULT '',
    delivery text NOT NULL DEFAULT '',
    contacts text NOT NULL DEFAULT '',
    privacy text NOT NULL DEFAULT '',
    terms text NOT NULL DEFAULT ''
);

INSERT INTO storefront_content DEFAULT VALUES;

CREATE TABLE storefront_partner_banners (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    title text NOT NULL CHECK (btrim(title) <> ''),
    image_url text NOT NULL CHECK (btrim(image_url) <> ''),
    link_url text NOT NULL CHECK (btrim(link_url) <> ''),
    starts_at timestamptz,
    ends_at timestamptz,
    enabled boolean NOT NULL,
    impressions bigint NOT NULL DEFAULT 0 CHECK (impressions >= 0),
    clicks bigint NOT NULL DEFAULT 0 CHECK (clicks >= 0),
    CHECK (starts_at < ends_at)
);

ALTER TABLE menu_items
    ADD COLUMN promotion_price_kopecks bigint,
    ADD COLUMN promotion_starts_at timestamptz,
    ADD COLUMN promotion_ends_at timestamptz,
    ADD CONSTRAINT menu_items_promotion_check CHECK (
        (promotion_price_kopecks IS NULL AND promotion_starts_at IS NULL AND promotion_ends_at IS NULL)
        OR (promotion_price_kopecks IS NOT NULL AND promotion_price_kopecks >= 0
            AND promotion_starts_at IS NOT NULL AND promotion_ends_at IS NOT NULL
            AND promotion_starts_at < promotion_ends_at)
    );
