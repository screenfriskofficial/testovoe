CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE IF NOT EXISTS balances (
    user_id    UUID PRIMARY KEY,
    amount     NUMERIC(20, 8) NOT NULL DEFAULT 0 CHECK (amount >= 0),
    currency   VARCHAR(10)    NOT NULL DEFAULT 'USDT',
    updated_at TIMESTAMPTZ    NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS withdrawals (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID           NOT NULL REFERENCES balances(user_id),
    amount          NUMERIC(20, 8) NOT NULL CHECK (amount > 0),
    currency        VARCHAR(10)    NOT NULL,
    destination     VARCHAR(256)   NOT NULL,
    status          VARCHAR(20)    NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'confirmed', 'failed')),
    idempotency_key VARCHAR(128)   NOT NULL UNIQUE,
    request_hash    VARCHAR(64)    NOT NULL,
    created_at      TIMESTAMPTZ    NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ    NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_withdrawals_user_id ON withdrawals(user_id);
CREATE INDEX IF NOT EXISTS idx_withdrawals_idempotency_key ON withdrawals(idempotency_key);

CREATE TABLE IF NOT EXISTS ledger_entries (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID           NOT NULL REFERENCES balances(user_id),
    withdrawal_id UUID           NOT NULL REFERENCES withdrawals(id),
    type          VARCHAR(10)    NOT NULL CHECK (type IN ('debit', 'credit')),
    amount        NUMERIC(20, 8) NOT NULL,
    balance_after NUMERIC(20, 8) NOT NULL,
    description   VARCHAR(256)   NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ    NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_ledger_entries_user_id ON ledger_entries(user_id);
CREATE INDEX IF NOT EXISTS idx_ledger_entries_withdrawal_id ON ledger_entries(withdrawal_id);

-- Seed: one user with 1000 USDT
INSERT INTO balances (user_id, amount, currency)
VALUES ('00000000-0000-0000-0000-000000000001', 1000.00000000, 'USDT')
ON CONFLICT (user_id) DO NOTHING;
