-- sub2api-z: Account lifecycle archival stats, review profiles, and event timeline.
-- Independent tables so official accounts / usage_logs / ops_error_logs remain untouched.

CREATE TABLE IF NOT EXISTS account_lifecycle_profiles (
    account_id BIGINT PRIMARY KEY,
    account_name VARCHAR(200) NOT NULL DEFAULT '',
    platform VARCHAR(50) NOT NULL DEFAULT '',
    account_type VARCHAR(30) NOT NULL DEFAULT '',
    account_email VARCHAR(255) NOT NULL DEFAULT '',
    plan_type VARCHAR(64) NOT NULL DEFAULT '',
    lifecycle_stage VARCHAR(32) NOT NULL DEFAULT 'active',
    archive_reason VARCHAR(64) NOT NULL DEFAULT '',
    archive_reason_auto BOOLEAN NOT NULL DEFAULT FALSE,
    review_notes TEXT NOT NULL DEFAULT '',
    registered_at TIMESTAMPTZ NULL,
    upgrade_status VARCHAR(64) NOT NULL DEFAULT '',
    source_batch VARCHAR(128) NOT NULL DEFAULT '',
    monthly_cost NUMERIC(14,4) NULL,
    monthly_cost_currency VARCHAR(16) NOT NULL DEFAULT 'USD',
    first_used_at TIMESTAMPTZ NULL,
    archived_at TIMESTAMPTZ NULL,
    snapshot_status VARCHAR(32) NOT NULL DEFAULT '',
    snapshot_error_message TEXT NOT NULL DEFAULT '',
    snapshot_proxy_id BIGINT NULL,
    snapshot_proxy_name VARCHAR(128) NOT NULL DEFAULT '',
    snapshot_groups JSONB NOT NULL DEFAULT '[]'::jsonb,
    external_meta JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_account_lifecycle_profiles_stage
    ON account_lifecycle_profiles (lifecycle_stage, archived_at DESC, account_id DESC);

CREATE INDEX IF NOT EXISTS idx_account_lifecycle_profiles_email
    ON account_lifecycle_profiles (account_email)
    WHERE account_email <> '';

CREATE INDEX IF NOT EXISTS idx_account_lifecycle_profiles_archive_reason
    ON account_lifecycle_profiles (archive_reason)
    WHERE archive_reason <> '';

CREATE INDEX IF NOT EXISTS idx_account_lifecycle_profiles_source_batch
    ON account_lifecycle_profiles (source_batch)
    WHERE source_batch <> '';

CREATE TABLE IF NOT EXISTS account_lifecycle_daily_stats (
    account_id BIGINT NOT NULL,
    stat_date DATE NOT NULL,
    success_requests BIGINT NOT NULL DEFAULT 0,
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    cache_creation_tokens BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens BIGINT NOT NULL DEFAULT 0,
    total_tokens BIGINT NOT NULL DEFAULT 0,
    standard_cost NUMERIC(20,10) NOT NULL DEFAULT 0,
    account_cost NUMERIC(20,10) NOT NULL DEFAULT 0,
    user_cost NUMERIC(20,10) NOT NULL DEFAULT 0,
    duration_ms_sum BIGINT NOT NULL DEFAULT 0,
    duration_samples BIGINT NOT NULL DEFAULT 0,
    first_token_ms_sum BIGINT NOT NULL DEFAULT 0,
    first_token_samples BIGINT NOT NULL DEFAULT 0,
    model_mismatch_count BIGINT NOT NULL DEFAULT 0,
    error_total BIGINT NOT NULL DEFAULT 0,
    error_401 BIGINT NOT NULL DEFAULT 0,
    error_403 BIGINT NOT NULL DEFAULT 0,
    error_429 BIGINT NOT NULL DEFAULT 0,
    error_503 BIGINT NOT NULL DEFAULT 0,
    error_5xx BIGINT NOT NULL DEFAULT 0,
    error_other BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (account_id, stat_date)
);

CREATE INDEX IF NOT EXISTS idx_account_lifecycle_daily_stats_date
    ON account_lifecycle_daily_stats (stat_date DESC, account_id);

CREATE TABLE IF NOT EXISTS account_lifecycle_events (
    id BIGSERIAL PRIMARY KEY,
    account_id BIGINT NOT NULL,
    event_type VARCHAR(64) NOT NULL,
    severity VARCHAR(16) NOT NULL DEFAULT 'info',
    source VARCHAR(32) NOT NULL DEFAULT 'system',
    title VARCHAR(200) NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_account_lifecycle_events_account_time
    ON account_lifecycle_events (account_id, occurred_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_account_lifecycle_events_type_time
    ON account_lifecycle_events (event_type, occurred_at DESC);

CREATE TABLE IF NOT EXISTS account_lifecycle_sync_state (
    key VARCHAR(64) PRIMARY KEY,
    value_text TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
