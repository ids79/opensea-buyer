BEGIN;

CREATE TABLE IF NOT EXISTS operations (
    id UUID PRIMARY KEY,
    created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP NOT NULL,
    slug TEXT,
    nft TEXT,
    hash TEXT,
    address TEXT,
    price_l TEXT,
    price_o TEXT,
    builder_tip TEXT,
    gas_total TEXT,
    profit TEXT
);

COMMIT;