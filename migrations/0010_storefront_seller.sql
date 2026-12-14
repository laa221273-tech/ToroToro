CREATE TABLE storefront_seller_profile (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    legal_name varchar(300) NOT NULL CHECK (btrim(legal_name) <> ''),
    ogrnip varchar(15) NOT NULL CHECK (ogrnip ~ '^[0-9]{15}$'),
    registering_authority varchar(300) NOT NULL CHECK (btrim(registering_authority) <> ''),
    registered_address varchar(500) NOT NULL CHECK (btrim(registered_address) <> ''),
    appeal_email varchar(254) NOT NULL DEFAULT '',
    appeal_postal_address varchar(500) NOT NULL DEFAULT '',
    phone varchar(40) NOT NULL DEFAULT '',
    CHECK (btrim(appeal_email) <> '' OR btrim(appeal_postal_address) <> '')
);
