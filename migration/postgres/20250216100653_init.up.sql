BEGIN;

CREATE TABLE IF NOT EXISTS candidates (
    id UUID PRIMARY KEY,
    created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP NOT NULL,
    slug TEXT,
    nft TEXT,
    hash_l TEXT,
    hash_o TEXT,
    price_l TEXT,
    price_o TEXT,
    profit TEXT
);

COMMIT;