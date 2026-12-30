-- sub2api-z: 凭据管理与候补号池（Team 自动补位 / 最小在线水位 / 本地 2FA 自动登录队列）
-- 独立业务表，零修改官方既有表结构，幂等可重复执行。

CREATE TABLE IF NOT EXISTS credential_pool_settings (
    id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    target_group_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    min_online_count INT NOT NULL DEFAULT 5,
    kick_on_dead BOOLEAN NOT NULL DEFAULT TRUE,
    kick_on_degraded BOOLEAN NOT NULL DEFAULT TRUE,
    kick_on_quota_exhausted BOOLEAN NOT NULL DEFAULT FALSE,
    kick_action VARCHAR(32) NOT NULL DEFAULT 'pause',
    kick_target_group_id BIGINT NOT NULL DEFAULT 0,
    verify_before_online BOOLEAN NOT NULL DEFAULT TRUE,
    login_engine VARCHAR(32) NOT NULL DEFAULT 'local_worker',
    session_studio_url TEXT NOT NULL DEFAULT '',
    session_studio_headers_enc TEXT NOT NULL DEFAULT '',
    proxy_mode VARCHAR(32) NOT NULL DEFAULT 'auto_pool',
    fixed_proxy_id BIGINT NOT NULL DEFAULT 0,
    require_proxy BOOLEAN NOT NULL DEFAULT FALSE,
    max_replenish_per_hour INT NOT NULL DEFAULT 5,
    max_consecutive_failures INT NOT NULL DEFAULT 3,
    default_concurrency INT NOT NULL DEFAULT 5,
    default_priority INT NOT NULL DEFAULT 10,
    check_interval_seconds INT NOT NULL DEFAULT 60,
    worker_concurrency INT NOT NULL DEFAULT 2,
    consecutive_failures INT NOT NULL DEFAULT 0,
    auto_paused_reason TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO credential_pool_settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS credential_pool_items (
    id BIGSERIAL PRIMARY KEY,
    email TEXT NOT NULL,
    label TEXT NOT NULL DEFAULT '',
    plan_hint VARCHAR(32) NOT NULL DEFAULT 'team',
    source_kind VARCHAR(32) NOT NULL DEFAULT 'password_2fa',
    password_enc TEXT NOT NULL DEFAULT '',
    totp_secret_enc TEXT NOT NULL DEFAULT '',
    bound_account_id BIGINT NOT NULL DEFAULT 0,
    proxy_id BIGINT NOT NULL DEFAULT 0,
    status VARCHAR(32) NOT NULL DEFAULT 'candidate',
    sort_order INT NOT NULL DEFAULT 0,
    fail_count INT NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    kicked_reason VARCHAR(64) NOT NULL DEFAULT '',
    promoted_at TIMESTAMPTZ,
    kicked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_credential_pool_items_status_order
    ON credential_pool_items (status, sort_order ASC, id ASC);

CREATE INDEX IF NOT EXISTS idx_credential_pool_items_email
    ON credential_pool_items (LOWER(email));

CREATE INDEX IF NOT EXISTS idx_credential_pool_items_bound_account
    ON credential_pool_items (bound_account_id)
    WHERE bound_account_id > 0;

CREATE TABLE IF NOT EXISTS credential_pool_jobs (
    id BIGSERIAL PRIMARY KEY,
    item_id BIGINT NOT NULL REFERENCES credential_pool_items(id) ON DELETE CASCADE,
    trigger_type VARCHAR(32) NOT NULL DEFAULT 'manual',
    engine VARCHAR(32) NOT NULL DEFAULT 'local_worker',
    status VARCHAR(32) NOT NULL DEFAULT 'queued',
    stage VARCHAR(64) NOT NULL DEFAULT 'queued',
    worker_id TEXT NOT NULL DEFAULT '',
    proxy_id BIGINT NOT NULL DEFAULT 0,
    error_code TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_credential_pool_jobs_status_created
    ON credential_pool_jobs (status, created_at ASC, id ASC);

CREATE INDEX IF NOT EXISTS idx_credential_pool_jobs_item
    ON credential_pool_jobs (item_id, id DESC);

CREATE TABLE IF NOT EXISTS credential_pool_events (
    id BIGSERIAL PRIMARY KEY,
    event_type VARCHAR(32) NOT NULL,
    item_id BIGINT NOT NULL DEFAULT 0,
    account_id BIGINT NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT '',
    detail JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_credential_pool_events_created
    ON credential_pool_events (created_at DESC, id DESC);
