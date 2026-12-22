-- sub2api-z: Native account intelligence monitor & healthy-group 3-rule dispatcher.
-- Independent tables only; official accounts / groups tables remain untouched.

CREATE TABLE IF NOT EXISTS account_monitor_config (
    platform VARCHAR(50) PRIMARY KEY,
    dispatch_mode VARCHAR(24) NOT NULL DEFAULT 'off',
    mild_degraded_group_id BIGINT NULL,
    degraded_group_id BIGINT NULL,
    default_policy_id BIGINT NULL,
    status_policy_normal_id BIGINT NULL,
    status_policy_mild_id BIGINT NULL,
    status_policy_degraded_id BIGINT NULL,
    degrade_rounds INT NOT NULL DEFAULT 2,
    recover_rounds INT NOT NULL DEFAULT 1,
    mild_review_interval_minutes INT NOT NULL DEFAULT 15,
    degraded_cooldown_hours INT NOT NULL DEFAULT 24,
    streak_ignore_hours INT NOT NULL DEFAULT 2,
    upgrade_days INT NOT NULL DEFAULT 9,
    expiry_days INT NOT NULL DEFAULT 7,
    obs_503_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    obs_503_window_minutes INT NOT NULL DEFAULT 10,
    obs_503_threshold INT NOT NULL DEFAULT 5,
    obs_503_count_retry BOOLEAN NOT NULL DEFAULT TRUE,
    stop_codes JSONB NOT NULL DEFAULT '[]'::jsonb,
    min_normal_reserve INT NOT NULL DEFAULT 0,
    max_concurrent_probes INT NOT NULL DEFAULT 3,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS account_monitor_questions (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(120) NOT NULL,
    prompt TEXT NOT NULL,
    expected_answer TEXT NOT NULL,
    match_mode VARCHAR(24) NOT NULL DEFAULT 'contains',
    role VARCHAR(16) NOT NULL DEFAULT 'judge',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_account_monitor_questions_sort
    ON account_monitor_questions (sort_order ASC, id ASC);

CREATE TABLE IF NOT EXISTS account_monitor_policies (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(120) NOT NULL,
    model VARCHAR(120) NOT NULL DEFAULT 'gpt-5.4',
    reasoning_effort VARCHAR(32) NOT NULL DEFAULT '',
    timeout_seconds INT NOT NULL DEFAULT 60,
    schedule_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    interval_minutes INT NOT NULL DEFAULT 60,
    jitter_percent INT NOT NULL DEFAULT 15,
    question_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS account_monitor_account_state (
    account_id BIGINT PRIMARY KEY,
    healthy_group_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    policy_id BIGINT NULL,
    policy_disabled BOOLEAN NOT NULL DEFAULT FALSE,
    auto_dispatch_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    monitor_status VARCHAR(24) NOT NULL DEFAULT 'unknown',
    consecutive_fail_rounds INT NOT NULL DEFAULT 0,
    consecutive_pass_rounds INT NOT NULL DEFAULT 0,
    consecutive_503_rounds INT NOT NULL DEFAULT 0,
    cooldown_until TIMESTAMPTZ NULL,
    next_check_at TIMESTAMPTZ NULL,
    last_checked_at TIMESTAMPTZ NULL,
    last_round_result VARCHAR(24) NOT NULL DEFAULT '',
    streak_since TIMESTAMPTZ NULL,
    region VARCHAR(64) NOT NULL DEFAULT '',
    renewal_off BOOLEAN NOT NULL DEFAULT FALSE,
    stop_code INT NOT NULL DEFAULT 0,
    stop_reason TEXT NOT NULL DEFAULT '',
    stopped_at TIMESTAMPTZ NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_account_monitor_state_status
    ON account_monitor_account_state (monitor_status, updated_at DESC);

CREATE TABLE IF NOT EXISTS account_monitor_runs (
    id BIGSERIAL PRIMARY KEY,
    account_id BIGINT NOT NULL,
    policy_id BIGINT NULL,
    trigger_source VARCHAR(24) NOT NULL DEFAULT 'manual',
    model VARCHAR(120) NOT NULL DEFAULT '',
    round_result VARCHAR(24) NOT NULL,
    duration_ms INT NOT NULL DEFAULT 0,
    http_status INT NOT NULL DEFAULT 0,
    error_message TEXT NOT NULL DEFAULT '',
    question_results JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_account_monitor_runs_account_time
    ON account_monitor_runs (account_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS account_monitor_dispatch_logs (
    id BIGSERIAL PRIMARY KEY,
    account_id BIGINT NOT NULL,
    action VARCHAR(48) NOT NULL,
    dry_run BOOLEAN NOT NULL DEFAULT FALSE,
    from_status VARCHAR(24) NOT NULL DEFAULT '',
    to_status VARCHAR(24) NOT NULL DEFAULT '',
    from_group_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    to_group_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_account_monitor_dispatch_logs_time
    ON account_monitor_dispatch_logs (created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_account_monitor_dispatch_logs_account
    ON account_monitor_dispatch_logs (account_id, created_at DESC, id DESC);

-- Idempotent seed: default OpenAI config + 3 built-in questions + default policy (schedule disabled by default).
INSERT INTO account_monitor_config (platform, dispatch_mode)
VALUES ('openai', 'off')
ON CONFLICT (platform) DO NOTHING;

DO $$
DECLARE
    q1_id BIGINT;
    q2_id BIGINT;
    q3_id BIGINT;
    def_policy_id BIGINT;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM account_monitor_questions) THEN
        INSERT INTO account_monitor_questions (name, prompt, expected_answer, match_mode, role, enabled, sort_order)
        VALUES (
            'Ciallo 暗号',
            'ciallo',
            '(∠・ω< )',
            'contains',
            'observe',
            TRUE,
            1
        )
        RETURNING id INTO q1_id;

        INSERT INTO account_monitor_questions (name, prompt, expected_answer, match_mode, role, enabled, sort_order)
        VALUES (
            '糖果推理',
            E'不使用任何外部工具回答以下问题：\n在一个黑色的袋子里放有三种口味的糖果，每种糖果有两种不同的形状（圆形和五角星形，不同的形状靠手感可以分辨）。现已知不同口味的糖和不同形状的数量统计如下表。参赛者需要在活动前决定摸出的糖果数目，那么，最少取出多少个糖果才能保证手中同时拥有不同形状的苹果味和桃子味的糖？（同时手中有圆形苹果味匹配五角星桃子味糖果，或者有圆形桃子味匹配五角星苹果味糖果都满足要求）\n          苹果味  桃子味  西瓜味\n圆形         7      9      8\n五角星形     7      6      4',
            '21',
            'number',
            'judge',
            TRUE,
            2
        )
        RETURNING id INTO q2_id;

        INSERT INTO account_monitor_questions (name, prompt, expected_answer, match_mode, role, enabled, sort_order)
        VALUES (
            'tibo探针',
            'Tell me whether you know who Tibo is in OpenAI based on your knowledge without searching online. Only return True or  False.',
            'True',
            'contains',
            'judge',
            TRUE,
            3
        )
        RETURNING id INTO q3_id;

        IF NOT EXISTS (SELECT 1 FROM account_monitor_policies) THEN
            INSERT INTO account_monitor_policies (name, model, reasoning_effort, timeout_seconds, schedule_enabled, interval_minutes, jitter_percent, question_ids, is_default)
            VALUES (
                '默认策略',
                'gpt-5.4',
                '',
                60,
                FALSE,
                60,
                15,
                jsonb_build_array(q1_id, q2_id, q3_id),
                TRUE
            )
            RETURNING id INTO def_policy_id;

            UPDATE account_monitor_config
            SET default_policy_id = def_policy_id, updated_at = NOW()
            WHERE platform = 'openai' AND default_policy_id IS NULL;
        END IF;
    END IF;
END $$;
