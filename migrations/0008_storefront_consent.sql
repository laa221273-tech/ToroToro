ALTER TABLE storefront_content
    ADD COLUMN consent text NOT NULL DEFAULT '';

ALTER TABLE guest_orders
    ADD COLUMN consent_recorded_at timestamptz,
    ADD COLUMN consent_version text,
    ADD COLUMN consent_text text,
    ADD CONSTRAINT guest_orders_consent_snapshot_check CHECK (
        (consent_version IS NULL AND consent_text IS NULL)
        OR (
            consent_recorded_at IS NOT NULL AND consent_version IS NOT NULL AND consent_text IS NOT NULL
            AND consent_version ~ '^[0-9a-f]{64}$' AND btrim(consent_text) <> ''
        )
    );
