-- sub2api-z: Cost & Yield monthly ledger (two-level cost allocation + default FX rate).
-- Independent tables so official accounts / api_keys / usage_logs remain untouched.

CREATE TABLE IF NOT EXISTS cost_yield_settings (
    id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    default_usd_to_cny NUMERIC(12,4) NOT NULL DEFAULT 7.2500,
    default_discount_zhe NUMERIC(8,4) NOT NULL DEFAULT 3.0000,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE cost_yield_settings
    ADD COLUMN IF NOT EXISTS default_discount_zhe NUMERIC(8,4) NOT NULL DEFAULT 3.0000;

INSERT INTO cost_yield_settings (id, default_usd_to_cny, default_discount_zhe)
VALUES (1, 7.2500, 3.0000)
ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS cost_ledger_entries (
    id BIGSERIAL PRIMARY KEY,
    billing_month VARCHAR(7) NOT NULL,
    entry_date DATE NOT NULL,
    title VARCHAR(200) NOT NULL DEFAULT '',
    default_category VARCHAR(32) NOT NULL DEFAULT 'account',
    input_currency VARCHAR(8) NOT NULL DEFAULT 'CNY',
    amount_cny NUMERIC(16,4) NOT NULL DEFAULT 0,
    amount_usd NUMERIC(16,4) NOT NULL DEFAULT 0,
    exchange_rate NUMERIC(12,4) NOT NULL DEFAULT 7.2500,
    scope_type VARCHAR(16) NOT NULL DEFAULT 'global',
    scope_id BIGINT NULL,
    scope_name VARCHAR(200) NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_cost_ledger_entries_month
    ON cost_ledger_entries (billing_month, entry_date DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_cost_ledger_entries_scope
    ON cost_ledger_entries (scope_type, scope_id, billing_month)
    WHERE scope_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS cost_ledger_items (
    id BIGSERIAL PRIMARY KEY,
    entry_id BIGINT NOT NULL REFERENCES cost_ledger_entries(id) ON DELETE CASCADE,
    category VARCHAR(32) NOT NULL DEFAULT 'account',
    label VARCHAR(200) NOT NULL DEFAULT '',
    input_currency VARCHAR(8) NOT NULL DEFAULT 'CNY',
    amount_cny NUMERIC(16,4) NOT NULL DEFAULT 0,
    amount_usd NUMERIC(16,4) NOT NULL DEFAULT 0,
    exchange_rate NUMERIC(12,4) NOT NULL DEFAULT 7.2500,
    scope_type VARCHAR(16) NOT NULL DEFAULT 'global',
    scope_id BIGINT NULL,
    scope_name VARCHAR(200) NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_cost_ledger_items_entry
    ON cost_ledger_items (entry_id, sort_order ASC, id ASC);

CREATE INDEX IF NOT EXISTS idx_cost_ledger_items_scope
    ON cost_ledger_items (scope_type, scope_id)
    WHERE scope_id IS NOT NULL;
