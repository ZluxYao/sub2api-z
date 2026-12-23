package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// sub2api-z: 账号生命周期 PostgreSQL 仓储（独立表，不修改官方表结构）。

type accountLifecycleRepository struct {
	db *sql.DB
}

// NewAccountLifecycleRepository constructs a PostgreSQL-backed AccountLifecycleRepository.
func NewAccountLifecycleRepository(db *sql.DB) service.AccountLifecycleRepository {
	return &accountLifecycleRepository{db: db}
}

func (r *accountLifecycleRepository) GetSyncState(ctx context.Context, key string) (string, error) {
	if r == nil || r.db == nil {
		return "", nil
	}
	var val string
	err := r.db.QueryRowContext(ctx, `SELECT value_text FROM account_lifecycle_sync_state WHERE key = $1`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return val, err
}

func (r *accountLifecycleRepository) SetSyncState(ctx context.Context, key, value string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO account_lifecycle_sync_state (key, value_text, updated_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (key) DO UPDATE SET value_text = EXCLUDED.value_text, updated_at = NOW()
	`, key, value)
	return err
}

func (r *accountLifecycleRepository) SyncProfilesFromAccounts(ctx context.Context) error {
	if r == nil || r.db == nil {
		return nil
	}
	const listAccountsSQL = `
		SELECT
			a.id,
			COALESCE(a.name, ''),
			COALESCE(a.platform, ''),
			COALESCE(a.type, ''),
			COALESCE(a.status, ''),
			COALESCE(a.error_message, ''),
			COALESCE(a.temp_unschedulable_reason, ''),
			a.credentials,
			a.extra,
			a.proxy_id,
			COALESCE(pr.name, ''),
			a.created_at,
			a.expires_at,
			a.deleted_at,
			COALESCE((
				SELECT jsonb_agg(jsonb_build_object('id', g.id, 'name', g.name) ORDER BY g.id)
				FROM account_groups ag
				JOIN groups g ON g.id = ag.group_id
				WHERE ag.account_id = a.id
			), '[]'::jsonb) AS groups_json
		FROM accounts a
		LEFT JOIN proxies pr ON pr.id = a.proxy_id
	`

	rows, err := r.db.QueryContext(ctx, listAccountsSQL)
	if err != nil {
		return fmt.Errorf("query accounts for lifecycle sync: %w", err)
	}
	defer func() { _ = rows.Close() }()

	type rawAcct struct {
		id         int64
		name       string
		platform   string
		acctType   string
		status     string
		errMsg     string
		tempReason string
		credsJSON  []byte
		extraJSON  []byte
		proxyID    sql.NullInt64
		proxyName  string
		createdAt  time.Time
		expiresAt  sql.NullTime
		deletedAt  sql.NullTime
		groupsJSON []byte
	}

	batch := make([]rawAcct, 0, 128)
	for rows.Next() {
		var item rawAcct
		if err := rows.Scan(
			&item.id,
			&item.name,
			&item.platform,
			&item.acctType,
			&item.status,
			&item.errMsg,
			&item.tempReason,
			&item.credsJSON,
			&item.extraJSON,
			&item.proxyID,
			&item.proxyName,
			&item.createdAt,
			&item.expiresAt,
			&item.deletedAt,
			&item.groupsJSON,
		); err != nil {
			return fmt.Errorf("scan account for lifecycle sync: %w", err)
		}
		batch = append(batch, item)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// Load existing plan snapshots in one query so we can detect plan upgrades/changes (e.g. free -> plus -> pro200 -> free).
	type prevPlanSnap struct {
		plan         string
		createdAt    time.Time
		firstUsedAt  sql.NullTime
		registeredAt sql.NullTime
		extMeta      map[string]any
	}
	prevMap := make(map[int64]prevPlanSnap, len(batch))
	if pRows, pErr := r.db.QueryContext(ctx, `SELECT account_id, COALESCE(plan_type, ''), created_at, first_used_at, registered_at, external_meta FROM account_lifecycle_profiles`); pErr == nil {
		for pRows.Next() {
			var (
				aid  int64
				p    string
				cat  time.Time
				fuat sql.NullTime
				rat  sql.NullTime
				extB []byte
			)
			if pRows.Scan(&aid, &p, &cat, &fuat, &rat, &extB) == nil {
				meta := map[string]any{}
				if len(extB) > 0 {
					_ = json.Unmarshal(extB, &meta)
				}
				prevMap[aid] = prevPlanSnap{plan: p, createdAt: cat, firstUsedAt: fuat, registeredAt: rat, extMeta: meta}
			}
		}
		_ = pRows.Close()
	}

	now := time.Now().UTC()
	for _, item := range batch {
		acc := buildSyntheticLifecycleAccount(item.id, item.name, item.platform, item.acctType, item.status, item.errMsg, item.tempReason, item.credsJSON, item.extraJSON, item.expiresAt)
		prev, hasPrev := prevMap[item.id]
		email := service.ExtractAccountLifecycleEmail(acc)
		subExpired := service.IsAccountSubscriptionExpired(acc, now)
		plan := service.EffectiveAccountLifecyclePlan(acc, now)
		subExp := service.ExtractAccountLifecycleExpiresAt(acc)

		// Expired OpenAI OAuth accounts (either past subscription expiry or downgraded from paid to free):
		// automatically replace leading channel digit (0/1/2) with 5 and sync to accounts.name.
		wasPaidNowFree := hasPrev && service.IsLifecyclePaidPlan(prev.plan) && plan == "free"
		if !item.deletedAt.Valid && item.platform == service.PlatformOpenAI && item.acctType == service.AccountTypeOAuth && (subExpired || wasPaidNowFree) {
			if renamed, changed := service.RenameExpiredAccountLeadingFive(item.name); changed {
				oldName := item.name
				if _, updErr := r.db.ExecContext(ctx, `UPDATE accounts SET name = $1, updated_at = NOW() WHERE id = $2 AND deleted_at IS NULL`, renamed, item.id); updErr == nil {
					item.name = renamed
					_ = r.InsertEvent(ctx, &service.AccountLifecycleEvent{
						AccountID: item.id,
						EventType: service.LifecycleEventExpired,
						Severity:  service.LifecycleSeverityWarning,
						Source:    service.LifecycleSourceSystem,
						Title:     fmt.Sprintf("订阅到期自动改名：%s → %s", oldName, renamed),
						Detail:    "检测到 OpenAI 订阅已到期（转为 Free），已将账号首位通道码调整为 5",
						Metadata: map[string]any{
							"old_name": oldName,
							"new_name": renamed,
						},
						OccurredAt: now,
					})
				}
			}
		}

		stage := service.LifecycleStageActive
		var archivedAt *time.Time
		inferredReason := ""
		reasonAuto := false
		if item.deletedAt.Valid {
			stage = service.LifecycleStageArchived
			t := item.deletedAt.Time
			archivedAt = &t
			inferredReason = service.InferAccountArchiveReason(acc, 0, 0, now)
			reasonAuto = true
		}

		groupsRaw := "[]"
		if len(item.groupsJSON) > 0 {
			groupsRaw = string(item.groupsJSON)
		}
		var proxyIDPtr *int64
		if item.proxyID.Valid {
			v := item.proxyID.Int64
			proxyIDPtr = &v
		}

		if err := r.upsertLifecycleProfile(
			ctx,
			item.id,
			item.name,
			item.platform,
			item.acctType,
			email,
			plan,
			stage,
			inferredReason,
			reasonAuto,
			archivedAt,
			item.status,
			item.errMsg,
			proxyIDPtr,
			item.proxyName,
			groupsRaw,
		); err != nil {
			return err
		}

		if subExp != nil {
			r.persistSubscriptionExpiresMeta(ctx, item.id, *subExp)
		}

		// Record initial plan stage or automatic plan transition (e.g. free -> plus -> pro200 -> free).
		if plan != "" {
			var existingStages []service.AccountLifecyclePlanStage
			var anchorAt time.Time
			pickEarlier := func(t time.Time) {
				if t.IsZero() {
					return
				}
				utc := t.UTC()
				if anchorAt.IsZero() || utc.Before(anchorAt) {
					anchorAt = utc
				}
			}
			pickEarlier(item.createdAt)
			if hasPrev {
				existingStages = parsePlanHistoryFromMeta(prev.extMeta)
				if prev.registeredAt.Valid {
					pickEarlier(prev.registeredAt.Time)
				}
				if prev.firstUsedAt.Valid {
					pickEarlier(prev.firstUsedAt.Time)
				}
				for _, seg := range parseDegradationTimelineFromMeta(prev.extMeta) {
					pickEarlier(seg.Start)
				}
			}
			if anchorAt.IsZero() {
				anchorAt = now
			}
			r.reconcileAutoPlanStage(ctx, item.id, existingStages, prev.plan, plan, anchorAt, now)
		}
	}

	// Mark profiles whose underlying accounts row was hard-deleted as archived.
	_, _ = r.db.ExecContext(ctx, `
		UPDATE account_lifecycle_profiles p
		SET lifecycle_stage = 'archived',
		    archived_at = COALESCE(p.archived_at, NOW()),
		    archive_reason = CASE WHEN p.archive_reason <> '' THEN p.archive_reason ELSE 'manual' END,
		    archive_reason_auto = CASE WHEN p.archive_reason <> '' THEN p.archive_reason_auto ELSE TRUE END,
		    updated_at = NOW()
		WHERE p.lifecycle_stage = 'active'
		  AND NOT EXISTS (SELECT 1 FROM accounts a WHERE a.id = p.account_id)
	`)

	// Rescue historical accounts that were already deleted from accounts table before lifecycle tracking existed
	// (present in usage_logs or account_monitor_runs) so they remain reviewable under "Archived".
	_, _ = r.db.ExecContext(ctx, `
		INSERT INTO account_lifecycle_profiles (
			account_id, account_name, platform, account_type, account_email, plan_type,
			lifecycle_stage, archive_reason, archive_reason_auto,
			first_used_at, archived_at, snapshot_status, created_at, updated_at
		)
		SELECT
			orphan.account_id,
			'已删除账号 #' || orphan.account_id::text,
			COALESCE(orphan.platform, 'openai'),
			'oauth',
			'',
			'',
			'archived',
			'manual',
			TRUE,
			orphan.first_at,
			orphan.last_at,
			'deleted',
			COALESCE(orphan.first_at, NOW()),
			NOW()
		FROM (
			SELECT
				account_id,
				MAX(platform) AS platform,
				MIN(created_at) AS first_at,
				MAX(created_at) AS last_at
			FROM (
				SELECT account_id, COALESCE(NULLIF(platform, ''), 'openai') AS platform, created_at FROM usage_logs WHERE account_id > 0
				UNION ALL
				SELECT account_id, 'openai' AS platform, created_at FROM account_monitor_runs WHERE account_id > 0
			) src
			GROUP BY account_id
		) orphan
		WHERE NOT EXISTS (SELECT 1 FROM account_lifecycle_profiles p WHERE p.account_id = orphan.account_id)
		ON CONFLICT (account_id) DO NOTHING
	`)

	// Backfill first_used_at from usage_logs (earliest observed traffic).
	_, err = r.db.ExecContext(ctx, `
		UPDATE account_lifecycle_profiles p
		SET first_used_at = LEAST(COALESCE(p.first_used_at, sub.first_used_at), sub.first_used_at),
		    updated_at = NOW()
		FROM (
			SELECT account_id, MIN(created_at) AS first_used_at
			FROM usage_logs
			GROUP BY account_id
		) sub
		WHERE p.account_id = sub.account_id
		  AND (p.first_used_at IS NULL OR sub.first_used_at < p.first_used_at)
	`)
	if err != nil {
		return fmt.Errorf("backfill first_used_at: %w", err)
	}
	return nil
}

func (r *accountLifecycleRepository) CaptureAccountSnapshot(ctx context.Context, accountID int64, markArchived bool, inferredReason string) error {
	if r == nil || r.db == nil || accountID <= 0 {
		return nil
	}
	const singleSQL = `
		SELECT
			a.id,
			COALESCE(a.name, ''),
			COALESCE(a.platform, ''),
			COALESCE(a.type, ''),
			COALESCE(a.status, ''),
			COALESCE(a.error_message, ''),
			COALESCE(a.temp_unschedulable_reason, ''),
			a.credentials,
			a.extra,
			a.proxy_id,
			COALESCE(pr.name, ''),
			a.expires_at,
			a.deleted_at,
			COALESCE((
				SELECT jsonb_agg(jsonb_build_object('id', g.id, 'name', g.name) ORDER BY g.id)
				FROM account_groups ag
				JOIN groups g ON g.id = ag.group_id
				WHERE ag.account_id = a.id
			), '[]'::jsonb) AS groups_json
		FROM accounts a
		LEFT JOIN proxies pr ON pr.id = a.proxy_id
		WHERE a.id = $1
	`
	var (
		id         int64
		name       string
		platform   string
		acctType   string
		status     string
		errMsg     string
		tempReason string
		credsJSON  []byte
		extraJSON  []byte
		proxyID    sql.NullInt64
		proxyName  string
		expiresAt  sql.NullTime
		deletedAt  sql.NullTime
		groupsJSON []byte
	)
	err := r.db.QueryRowContext(ctx, singleSQL, accountID).Scan(
		&id, &name, &platform, &acctType, &status, &errMsg, &tempReason,
		&credsJSON, &extraJSON, &proxyID, &proxyName, &expiresAt, &deletedAt, &groupsJSON,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("query account snapshot %d: %w", accountID, err)
	}

	acc := buildSyntheticLifecycleAccount(id, name, platform, acctType, status, errMsg, tempReason, credsJSON, extraJSON, expiresAt)
	email := service.ExtractAccountLifecycleEmail(acc)
	plan := service.ExtractAccountLifecyclePlan(acc)

	stage := service.LifecycleStageActive
	var archivedAt *time.Time
	reason := ""
	reasonAuto := false
	if markArchived || deletedAt.Valid {
		stage = service.LifecycleStageArchived
		if deletedAt.Valid {
			t := deletedAt.Time
			archivedAt = &t
		} else {
			t := time.Now().UTC()
			archivedAt = &t
		}
		if strings.TrimSpace(inferredReason) != "" {
			reason = strings.TrimSpace(inferredReason)
		} else {
			reason = service.InferAccountArchiveReason(acc, 0, 0, time.Now().UTC())
			if reason == service.ArchiveReasonManual {
				var monStatus string
				if qErr := r.db.QueryRowContext(ctx, `SELECT COALESCE(monitor_status, '') FROM account_monitor_account_state WHERE account_id = $1`, id).Scan(&monStatus); qErr == nil && monStatus == service.AccountMonitorStatusDegraded {
					reason = service.ArchiveReasonDegraded
				}
			}
		}
		reasonAuto = true
	}

	groupsRaw := "[]"
	if len(groupsJSON) > 0 {
		groupsRaw = string(groupsJSON)
	}
	var proxyIDPtr *int64
	if proxyID.Valid {
		v := proxyID.Int64
		proxyIDPtr = &v
	}

	return r.upsertLifecycleProfile(
		ctx, id, name, platform, acctType, email, plan, stage, reason, reasonAuto, archivedAt,
		status, errMsg, proxyIDPtr, proxyName, groupsRaw,
	)
}

func (r *accountLifecycleRepository) upsertLifecycleProfile(
	ctx context.Context,
	accountID int64,
	name, platform, acctType, email, plan, stage, archiveReason string,
	archiveReasonAuto bool,
	archivedAt *time.Time,
	snapshotStatus, snapshotErr string,
	snapshotProxyID *int64,
	snapshotProxyName, groupsJSON string,
) error {
	const upsertSQL = `
		INSERT INTO account_lifecycle_profiles (
			account_id, account_name, platform, account_type, account_email, plan_type,
			lifecycle_stage, archive_reason, archive_reason_auto, archived_at,
			snapshot_status, snapshot_error_message, snapshot_proxy_id, snapshot_proxy_name, snapshot_groups,
			created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10,
			$11, $12, $13, $14, $15::jsonb,
			NOW(), NOW()
		)
		ON CONFLICT (account_id) DO UPDATE SET
			account_name = CASE WHEN EXCLUDED.account_name <> '' THEN EXCLUDED.account_name ELSE account_lifecycle_profiles.account_name END,
			platform = CASE WHEN EXCLUDED.platform <> '' THEN EXCLUDED.platform ELSE account_lifecycle_profiles.platform END,
			account_type = CASE WHEN EXCLUDED.account_type <> '' THEN EXCLUDED.account_type ELSE account_lifecycle_profiles.account_type END,
			account_email = CASE WHEN account_lifecycle_profiles.account_email <> '' THEN account_lifecycle_profiles.account_email ELSE EXCLUDED.account_email END,
			plan_type = CASE WHEN EXCLUDED.plan_type <> '' THEN EXCLUDED.plan_type ELSE account_lifecycle_profiles.plan_type END,
			lifecycle_stage = EXCLUDED.lifecycle_stage,
			archive_reason = CASE
				WHEN EXCLUDED.lifecycle_stage = 'active' THEN account_lifecycle_profiles.archive_reason
				WHEN account_lifecycle_profiles.archive_reason <> '' THEN account_lifecycle_profiles.archive_reason
				ELSE EXCLUDED.archive_reason
			END,
			archive_reason_auto = CASE
				WHEN EXCLUDED.lifecycle_stage = 'active' THEN account_lifecycle_profiles.archive_reason_auto
				WHEN account_lifecycle_profiles.archive_reason <> '' THEN account_lifecycle_profiles.archive_reason_auto
				ELSE EXCLUDED.archive_reason_auto
			END,
			archived_at = CASE
				WHEN EXCLUDED.lifecycle_stage = 'active' THEN NULL
				ELSE COALESCE(account_lifecycle_profiles.archived_at, EXCLUDED.archived_at)
			END,
			snapshot_status = EXCLUDED.snapshot_status,
			snapshot_error_message = EXCLUDED.snapshot_error_message,
			snapshot_proxy_id = EXCLUDED.snapshot_proxy_id,
			snapshot_proxy_name = EXCLUDED.snapshot_proxy_name,
			snapshot_groups = CASE
				WHEN EXCLUDED.lifecycle_stage = 'archived' AND jsonb_array_length(EXCLUDED.snapshot_groups) = 0 AND jsonb_array_length(account_lifecycle_profiles.snapshot_groups) > 0
				THEN account_lifecycle_profiles.snapshot_groups
				ELSE EXCLUDED.snapshot_groups
			END,
			updated_at = NOW()
	`
	_, err := r.db.ExecContext(ctx, upsertSQL,
		accountID, name, platform, acctType, email, plan,
		stage, archiveReason, archiveReasonAuto, archivedAt,
		snapshotStatus, snapshotErr, snapshotProxyID, snapshotProxyName, groupsJSON,
	)
	if err != nil {
		return fmt.Errorf("upsert lifecycle profile %d: %w", accountID, err)
	}
	return nil
}

func (r *accountLifecycleRepository) RollupDailyStats(ctx context.Context, since *time.Time, preserveHigherExisting bool) error {
	if r == nil || r.db == nil {
		return nil
	}

	tzName := strings.TrimSpace(timezone.Name())
	if tzName == "" || strings.EqualFold(tzName, "Local") {
		tzName = "Asia/Shanghai"
	}
	args := []any{tzName}
	usageWhere := ""
	errWhere := "WHERE account_id IS NOT NULL AND " + accountUpstreamErrorPredicate
	if since != nil {
		args = append(args, *since)
		usageWhere = "WHERE created_at >= $2"
		errWhere += " AND created_at >= $2"
	}

	updateClause := `
		success_requests = EXCLUDED.success_requests,
		input_tokens = EXCLUDED.input_tokens,
		output_tokens = EXCLUDED.output_tokens,
		cache_creation_tokens = EXCLUDED.cache_creation_tokens,
		cache_read_tokens = EXCLUDED.cache_read_tokens,
		total_tokens = EXCLUDED.total_tokens,
		standard_cost = EXCLUDED.standard_cost,
		account_cost = EXCLUDED.account_cost,
		user_cost = EXCLUDED.user_cost,
		duration_ms_sum = EXCLUDED.duration_ms_sum,
		duration_samples = EXCLUDED.duration_samples,
		first_token_ms_sum = EXCLUDED.first_token_ms_sum,
		first_token_samples = EXCLUDED.first_token_samples,
		model_mismatch_count = EXCLUDED.model_mismatch_count,
		error_total = EXCLUDED.error_total,
		error_401 = EXCLUDED.error_401,
		error_403 = EXCLUDED.error_403,
		error_429 = EXCLUDED.error_429,
		error_503 = EXCLUDED.error_503,
		error_5xx = EXCLUDED.error_5xx,
		error_other = EXCLUDED.error_other,
		updated_at = NOW()
	`
	if preserveHigherExisting {
		updateClause = `
			success_requests = GREATEST(account_lifecycle_daily_stats.success_requests, EXCLUDED.success_requests),
			input_tokens = GREATEST(account_lifecycle_daily_stats.input_tokens, EXCLUDED.input_tokens),
			output_tokens = GREATEST(account_lifecycle_daily_stats.output_tokens, EXCLUDED.output_tokens),
			cache_creation_tokens = GREATEST(account_lifecycle_daily_stats.cache_creation_tokens, EXCLUDED.cache_creation_tokens),
			cache_read_tokens = GREATEST(account_lifecycle_daily_stats.cache_read_tokens, EXCLUDED.cache_read_tokens),
			total_tokens = GREATEST(account_lifecycle_daily_stats.total_tokens, EXCLUDED.total_tokens),
			standard_cost = GREATEST(account_lifecycle_daily_stats.standard_cost, EXCLUDED.standard_cost),
			account_cost = GREATEST(account_lifecycle_daily_stats.account_cost, EXCLUDED.account_cost),
			user_cost = GREATEST(account_lifecycle_daily_stats.user_cost, EXCLUDED.user_cost),
			duration_ms_sum = GREATEST(account_lifecycle_daily_stats.duration_ms_sum, EXCLUDED.duration_ms_sum),
			duration_samples = GREATEST(account_lifecycle_daily_stats.duration_samples, EXCLUDED.duration_samples),
			first_token_ms_sum = GREATEST(account_lifecycle_daily_stats.first_token_ms_sum, EXCLUDED.first_token_ms_sum),
			first_token_samples = GREATEST(account_lifecycle_daily_stats.first_token_samples, EXCLUDED.first_token_samples),
			model_mismatch_count = GREATEST(account_lifecycle_daily_stats.model_mismatch_count, EXCLUDED.model_mismatch_count),
			error_total = GREATEST(account_lifecycle_daily_stats.error_total, EXCLUDED.error_total),
			error_401 = GREATEST(account_lifecycle_daily_stats.error_401, EXCLUDED.error_401),
			error_403 = GREATEST(account_lifecycle_daily_stats.error_403, EXCLUDED.error_403),
			error_429 = GREATEST(account_lifecycle_daily_stats.error_429, EXCLUDED.error_429),
			error_503 = GREATEST(account_lifecycle_daily_stats.error_503, EXCLUDED.error_503),
			error_5xx = GREATEST(account_lifecycle_daily_stats.error_5xx, EXCLUDED.error_5xx),
			error_other = GREATEST(account_lifecycle_daily_stats.error_other, EXCLUDED.error_other),
			updated_at = NOW()
		`
	}

	query := fmt.Sprintf(`
		WITH u AS (
			SELECT
				account_id,
				TO_CHAR(created_at AT TIME ZONE $1, 'YYYY-MM-DD')::date AS stat_date,
				COUNT(*) AS success_requests,
				COALESCE(SUM(input_tokens), 0) AS input_tokens,
				COALESCE(SUM(output_tokens), 0) AS output_tokens,
				COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation_tokens,
				COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens,
				COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0) AS total_tokens,
				COALESCE(SUM(total_cost), 0) AS standard_cost,
				COALESCE(SUM(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1)), 0) AS account_cost,
				COALESCE(SUM(actual_cost), 0) AS user_cost,
				COALESCE(SUM(CASE WHEN duration_ms IS NOT NULL AND duration_ms > 0 THEN duration_ms ELSE 0 END), 0) AS duration_ms_sum,
				COUNT(CASE WHEN duration_ms IS NOT NULL AND duration_ms > 0 THEN 1 END) AS duration_samples,
				COALESCE(SUM(CASE WHEN first_token_ms IS NOT NULL AND first_token_ms > 0 THEN first_token_ms ELSE 0 END), 0) AS first_token_ms_sum,
				COUNT(CASE WHEN first_token_ms IS NOT NULL AND first_token_ms > 0 THEN 1 END) AS first_token_samples,
				COUNT(CASE WHEN upstream_model_mismatch IS TRUE THEN 1 END) AS model_mismatch_count
			FROM usage_logs
			%s
			GROUP BY account_id, stat_date
		),
		e AS (
			SELECT
				account_id,
				TO_CHAR(created_at AT TIME ZONE $1, 'YYYY-MM-DD')::date AS stat_date,
				COUNT(*) AS error_total,
				COUNT(CASE WHEN COALESCE(NULLIF(upstream_status_code, 0), status_code) = 401 THEN 1 END) AS error_401,
				COUNT(CASE WHEN COALESCE(NULLIF(upstream_status_code, 0), status_code) = 403 THEN 1 END) AS error_403,
				COUNT(CASE WHEN COALESCE(NULLIF(upstream_status_code, 0), status_code) = 429 THEN 1 END) AS error_429,
				COUNT(CASE WHEN COALESCE(NULLIF(upstream_status_code, 0), status_code) IN (503, 529) THEN 1 END) AS error_503,
				COUNT(CASE WHEN COALESCE(NULLIF(upstream_status_code, 0), status_code) >= 500 AND COALESCE(NULLIF(upstream_status_code, 0), status_code) NOT IN (503, 529) THEN 1 END) AS error_5xx,
				COUNT(CASE WHEN COALESCE(NULLIF(upstream_status_code, 0), status_code) NOT IN (401, 403, 429, 503, 529) AND COALESCE(NULLIF(upstream_status_code, 0), status_code) < 500 THEN 1 END) AS error_other
			FROM ops_error_logs
			%s
			GROUP BY account_id, stat_date
		)
		INSERT INTO account_lifecycle_daily_stats (
			account_id, stat_date,
			success_requests, input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens, total_tokens,
			standard_cost, account_cost, user_cost,
			duration_ms_sum, duration_samples, first_token_ms_sum, first_token_samples, model_mismatch_count,
			error_total, error_401, error_403, error_429, error_503, error_5xx, error_other,
			updated_at
		)
		SELECT
			COALESCE(u.account_id, e.account_id) AS account_id,
			COALESCE(u.stat_date, e.stat_date) AS stat_date,
			COALESCE(u.success_requests, 0),
			COALESCE(u.input_tokens, 0),
			COALESCE(u.output_tokens, 0),
			COALESCE(u.cache_creation_tokens, 0),
			COALESCE(u.cache_read_tokens, 0),
			COALESCE(u.total_tokens, 0),
			COALESCE(u.standard_cost, 0),
			COALESCE(u.account_cost, 0),
			COALESCE(u.user_cost, 0),
			COALESCE(u.duration_ms_sum, 0),
			COALESCE(u.duration_samples, 0),
			COALESCE(u.first_token_ms_sum, 0),
			COALESCE(u.first_token_samples, 0),
			COALESCE(u.model_mismatch_count, 0),
			COALESCE(e.error_total, 0),
			COALESCE(e.error_401, 0),
			COALESCE(e.error_403, 0),
			COALESCE(e.error_429, 0),
			COALESCE(e.error_503, 0),
			COALESCE(e.error_5xx, 0),
			COALESCE(e.error_other, 0),
			NOW()
		FROM u
		FULL OUTER JOIN e ON u.account_id = e.account_id AND u.stat_date = e.stat_date
		ON CONFLICT (account_id, stat_date) DO UPDATE SET %s
	`, usageWhere, errWhere, updateClause)

	if _, err := r.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("rollup account lifecycle daily stats: %w", err)
	}
	return nil
}

func (r *accountLifecycleRepository) InsertEvent(ctx context.Context, event *service.AccountLifecycleEvent) error {
	if r == nil || r.db == nil || event == nil || event.AccountID <= 0 {
		return nil
	}
	metaBytes := []byte("{}")
	if len(event.Metadata) > 0 {
		if b, err := json.Marshal(event.Metadata); err == nil {
			metaBytes = b
		}
	}
	occurredAt := event.OccurredAt
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO account_lifecycle_events (
			account_id, event_type, severity, source, title, detail, metadata, occurred_at, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, NOW())
	`, event.AccountID, event.EventType, event.Severity, event.Source, event.Title, event.Detail, string(metaBytes), occurredAt)
	return err
}

func (r *accountLifecycleRepository) GetRecentAccountErrorCounts(ctx context.Context, accountID int64, since time.Time) (int64, int64, error) {
	if r == nil || r.db == nil || accountID <= 0 {
		return 0, 0, nil
	}
	var c403, c401 int64
	err := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(CASE WHEN COALESCE(NULLIF(upstream_status_code, 0), status_code) = 403 THEN 1 END),
			COUNT(CASE WHEN COALESCE(NULLIF(upstream_status_code, 0), status_code) = 401 THEN 1 END)
		FROM ops_error_logs
		WHERE account_id = $1 AND created_at >= $2 AND `+accountUpstreamErrorPredicate,
		accountID, since,
	).Scan(&c403, &c401)
	if err != nil {
		return 0, 0, err
	}
	return c403, c401, nil
}

func (r *accountLifecycleRepository) ListAccounts(ctx context.Context, filter service.AccountLifecycleListFilter) (*service.AccountLifecycleListResponse, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("db not initialized")
	}

	args := make([]any, 0, 12)
	nextArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	// Build date range predicate for daily stats aggregation CTE.
	dateConds := make([]string, 0, 2)
	startStr := ""
	endStr := ""
	if filter.StartDate != nil {
		startStr = filter.StartDate.Format("2006-01-02")
		dateConds = append(dateConds, "stat_date >= "+nextArg(startStr)+"::date")
	}
	if filter.EndDate != nil {
		endStr = filter.EndDate.Format("2006-01-02")
		dateConds = append(dateConds, "stat_date <= "+nextArg(endStr)+"::date")
	}
	dateWhere := ""
	if len(dateConds) > 0 {
		dateWhere = "WHERE " + strings.Join(dateConds, " AND ")
	}

	// Build profile WHERE predicate.
	const paidActiveCond = `(p.lifecycle_stage = 'active' AND p.account_type <> 'apikey' AND p.plan_type IN ('go','plus','team','pro100','pro200','pro500','enterprise','edu') AND COALESCE(a.status, p.snapshot_status) <> 'disabled' AND (a.expires_at IS NULL OR a.expires_at > NOW()))`
	whereConds := []string{"1=1"}
	switch filter.Stage {
	case service.LifecycleStagePaidActive:
		whereConds = append(whereConds, paidActiveCond)
	case service.LifecycleStageExpiredFree:
		whereConds = append(whereConds, "(p.lifecycle_stage = 'active' AND p.account_type <> 'apikey' AND NOT "+paidActiveCond+")")
	case service.LifecycleStageActive:
		whereConds = append(whereConds, "p.lifecycle_stage = 'active'")
	case service.LifecycleStageArchived:
		whereConds = append(whereConds, "p.lifecycle_stage = 'archived'")
	}
	if filter.Platform != "" {
		whereConds = append(whereConds, "p.platform = "+nextArg(filter.Platform))
	}
	if filter.AccountType != "" {
		whereConds = append(whereConds, "p.account_type = "+nextArg(filter.AccountType))
	}
	if filter.Status != "" {
		whereConds = append(whereConds, "COALESCE(a.status, p.snapshot_status) = "+nextArg(filter.Status))
	}
	if filter.MonitorStatus != "" {
		switch filter.MonitorStatus {
		case "ever_degraded":
			whereConds = append(whereConds, "(COALESCE(ms.monitor_status, 'unknown') IN ('mild_degraded', 'degraded') OR COALESCE(mr.degraded_runs, 0) > 0 OR COALESCE(de.degraded_events, 0) > 0)")
		default:
			whereConds = append(whereConds, "COALESCE(ms.monitor_status, 'unknown') = "+nextArg(filter.MonitorStatus))
		}
	}
	if filter.ArchiveReason != "" {
		whereConds = append(whereConds, "p.archive_reason = "+nextArg(filter.ArchiveReason))
	}
	if filter.SourceBatch != "" {
		whereConds = append(whereConds, "p.source_batch ILIKE "+nextArg("%"+filter.SourceBatch+"%"))
	}
	if filter.Search != "" {
		like := "%" + filter.Search + "%"
		pLike := nextArg(like)
		if idVal, err := strconv.ParseInt(filter.Search, 10, 64); err == nil {
			pID := nextArg(idVal)
			whereConds = append(whereConds, fmt.Sprintf("(p.account_id = %s OR p.account_name ILIKE %s OR p.account_email ILIKE %s OR p.source_batch ILIKE %s OR p.review_notes ILIKE %s)", pID, pLike, pLike, pLike, pLike))
		} else {
			whereConds = append(whereConds, fmt.Sprintf("(p.account_name ILIKE %s OR p.account_email ILIKE %s OR p.source_batch ILIKE %s OR p.review_notes ILIKE %s)", pLike, pLike, pLike, pLike))
		}
	}
	whereSQL := strings.Join(whereConds, " AND ")

	ctePrefix := fmt.Sprintf(`
		WITH agg AS (
			SELECT
				account_id,
				COALESCE(SUM(success_requests), 0) AS success_requests,
				COALESCE(SUM(input_tokens), 0) AS input_tokens,
				COALESCE(SUM(output_tokens), 0) AS output_tokens,
				COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation_tokens,
				COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens,
				COALESCE(SUM(total_tokens), 0) AS total_tokens,
				COALESCE(SUM(standard_cost), 0) AS standard_cost,
				COALESCE(SUM(account_cost), 0) AS account_cost,
				COALESCE(SUM(user_cost), 0) AS user_cost,
				COALESCE(SUM(duration_ms_sum), 0) AS duration_ms_sum,
				COALESCE(SUM(duration_samples), 0) AS duration_samples,
				COALESCE(SUM(first_token_ms_sum), 0) AS first_token_ms_sum,
				COALESCE(SUM(first_token_samples), 0) AS first_token_samples,
				COALESCE(SUM(model_mismatch_count), 0) AS model_mismatch_count,
				COALESCE(SUM(error_total), 0) AS error_total,
				COALESCE(SUM(error_401), 0) AS error_401,
				COALESCE(SUM(error_403), 0) AS error_403,
				COALESCE(SUM(error_429), 0) AS error_429,
				COALESCE(SUM(error_503), 0) AS error_503,
				COALESCE(SUM(error_5xx), 0) AS error_5xx,
				COALESCE(SUM(error_other), 0) AS error_other,
				COUNT(CASE WHEN success_requests > 0 THEN 1 END) AS active_days
			FROM account_lifecycle_daily_stats
			%s
			GROUP BY account_id
		),
		mr AS (
			SELECT
				account_id,
				COUNT(*) AS total_runs,
				COUNT(CASE WHEN round_result = 'degraded' THEN 1 END) AS degraded_runs,
				COUNT(CASE WHEN round_result = 'wobble' THEN 1 END) AS wobble_runs,
				COUNT(CASE WHEN round_result IN ('normal', 'wobble', 'degraded') THEN 1 END) AS decisive_runs,
				COUNT(CASE WHEN round_result IN ('normal', 'wobble') THEN 1 END) AS pass_runs,
				MAX(CASE WHEN round_result = 'degraded' THEN created_at END) AS last_degraded_run_at
			FROM account_monitor_runs
			GROUP BY account_id
		),
		de AS (
			SELECT
				account_id,
				COUNT(*) AS degraded_events,
				MAX(occurred_at) AS last_degraded_event_at
			FROM account_lifecycle_events
			WHERE event_type = 'degradation_changed'
			  AND COALESCE(metadata->>'to_status', '') IN ('mild_degraded', 'degraded')
			GROUP BY account_id
		),
		base AS (
			SELECT
				p.account_id,
				COALESCE(NULLIF(a.name, ''), p.account_name) AS account_name,
				COALESCE(NULLIF(a.platform, ''), p.platform) AS platform,
				COALESCE(NULLIF(a.type, ''), p.account_type) AS account_type,
				p.account_email,
				p.plan_type,
				p.lifecycle_stage,
				COALESCE(a.status, p.snapshot_status) AS live_status,
				COALESCE(a.schedulable, FALSE) AS live_schedulable,
				COALESCE(a.error_message, p.snapshot_error_message, '') AS live_error_message,
				p.archive_reason,
				p.archive_reason_auto,
				p.review_notes,
				p.registered_at,
				p.upgrade_status,
				p.source_batch,
				p.monthly_cost,
				p.monthly_cost_currency,
				COALESCE(a.created_at, p.created_at) AS created_at,
				p.first_used_at,
				a.last_used_at,
				a.expires_at,
				COALESCE(p.archived_at, a.deleted_at) AS archived_at,
				p.snapshot_status,
				p.snapshot_error_message,
				COALESCE(a.proxy_id, p.snapshot_proxy_id) AS snapshot_proxy_id,
				COALESCE(NULLIF(pr.name, ''), p.snapshot_proxy_name, '') AS snapshot_proxy_name,
				p.snapshot_groups,
				p.external_meta,
				GREATEST(EXTRACT(EPOCH FROM (COALESCE(p.archived_at, a.deleted_at, NOW()) - COALESCE(a.created_at, p.created_at))) / 86400.0, 0) AS survival_days,
				COALESCE(agg.success_requests, 0) AS success_requests,
				COALESCE(agg.input_tokens, 0) AS input_tokens,
				COALESCE(agg.output_tokens, 0) AS output_tokens,
				COALESCE(agg.cache_creation_tokens, 0) AS cache_creation_tokens,
				COALESCE(agg.cache_read_tokens, 0) AS cache_read_tokens,
				COALESCE(agg.total_tokens, 0) AS total_tokens,
				COALESCE(agg.standard_cost, 0)::double precision AS standard_cost,
				COALESCE(agg.account_cost, 0)::double precision AS account_cost,
				COALESCE(agg.user_cost, 0)::double precision AS user_cost,
				COALESCE(agg.duration_ms_sum, 0) AS duration_ms_sum,
				COALESCE(agg.duration_samples, 0) AS duration_samples,
				COALESCE(agg.first_token_ms_sum, 0) AS first_token_ms_sum,
				COALESCE(agg.first_token_samples, 0) AS first_token_samples,
				COALESCE(agg.model_mismatch_count, 0) AS model_mismatch_count,
				COALESCE(agg.error_total, 0) AS error_total,
				COALESCE(agg.error_401, 0) AS error_401,
				COALESCE(agg.error_403, 0) AS error_403,
				COALESCE(agg.error_429, 0) AS error_429,
				COALESCE(agg.error_503, 0) AS error_503,
				COALESCE(agg.error_5xx, 0) AS error_5xx,
				COALESCE(agg.error_other, 0) AS error_other,
				COALESCE(agg.active_days, 0) AS active_days,
				COALESCE(ms.monitor_status, 'unknown') AS monitor_status,
				COALESCE(ms.last_round_result, '') AS last_round_result,
				ms.last_checked_at AS monitor_last_probe_at,
				GREATEST(mr.last_degraded_run_at, de.last_degraded_event_at) AS monitor_last_degraded_at,
				ms.streak_since AS monitor_normal_streak_start_at,
				COALESCE(ms.region, '') AS monitor_region,
				COALESCE(ms.stop_code, 0) AS monitor_stop_code,
				COALESCE(mr.total_runs, 0) AS monitor_total_runs,
				COALESCE(mr.degraded_runs, 0) AS monitor_degraded_runs,
				COALESCE(mr.wobble_runs, 0) AS monitor_wobble_runs,
				COALESCE(mr.decisive_runs, 0) AS monitor_decisive_runs,
				COALESCE(mr.pass_runs, 0) AS monitor_pass_runs,
				COALESCE(de.degraded_events, 0) AS monitor_degraded_events
			FROM account_lifecycle_profiles p
			LEFT JOIN accounts a ON a.id = p.account_id
			LEFT JOIN proxies pr ON pr.id = COALESCE(a.proxy_id, p.snapshot_proxy_id)
			LEFT JOIN agg ON agg.account_id = p.account_id
			LEFT JOIN account_monitor_account_state ms ON ms.account_id = p.account_id
			LEFT JOIN mr ON mr.account_id = p.account_id
			LEFT JOIN de ON de.account_id = p.account_id
			WHERE %s
		)
	`, dateWhere, whereSQL)

	// 1. Overview query across all filtered rows.
	overviewSQL := ctePrefix + `
		SELECT
			COUNT(*) AS total_accounts,
			COUNT(CASE WHEN lifecycle_stage = 'active' THEN 1 END) AS active_accounts,
			COUNT(CASE WHEN lifecycle_stage = 'archived' THEN 1 END) AS archived_accounts,
			COUNT(CASE WHEN monitor_status = 'normal' THEN 1 END) AS normal_monitor_accounts,
			COUNT(CASE WHEN monitor_status = 'mild_degraded' THEN 1 END) AS mild_degraded_accounts,
			COUNT(CASE WHEN monitor_status = 'degraded' THEN 1 END) AS degraded_accounts,
			COALESCE(AVG(survival_days), 0)::double precision AS avg_survival_days,
			COALESCE(SUM(success_requests), 0),
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_creation_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(total_tokens), 0),
			COALESCE(SUM(standard_cost), 0)::double precision,
			COALESCE(SUM(account_cost), 0)::double precision,
			COALESCE(SUM(user_cost), 0)::double precision,
			COALESCE(SUM(duration_ms_sum), 0),
			COALESCE(SUM(duration_samples), 0),
			COALESCE(SUM(first_token_ms_sum), 0),
			COALESCE(SUM(first_token_samples), 0),
			COALESCE(SUM(model_mismatch_count), 0),
			COALESCE(SUM(error_total), 0),
			COALESCE(SUM(error_401), 0),
			COALESCE(SUM(error_403), 0),
			COALESCE(SUM(error_429), 0),
			COALESCE(SUM(error_503), 0),
			COALESCE(SUM(error_5xx), 0),
			COALESCE(SUM(error_other), 0)
		FROM base
	`

	var (
		overview          service.AccountLifecycleOverview
		ovDurSum          int64
		ovDurSamples      int64
		ovTTFTSum         int64
		ovTTFTSamples     int64
	)
	if err := r.db.QueryRowContext(ctx, overviewSQL, args...).Scan(
		&overview.TotalAccounts,
		&overview.ActiveAccounts,
		&overview.ArchivedAccounts,
		&overview.NormalMonitorAccounts,
		&overview.MildDegradedAccounts,
		&overview.DegradedAccounts,
		&overview.AvgSurvivalDays,
		&overview.Metrics.SuccessRequests,
		&overview.Metrics.InputTokens,
		&overview.Metrics.OutputTokens,
		&overview.Metrics.CacheCreationTokens,
		&overview.Metrics.CacheReadTokens,
		&overview.Metrics.TotalTokens,
		&overview.Metrics.StandardCost,
		&overview.Metrics.AccountCost,
		&overview.Metrics.UserCost,
		&ovDurSum,
		&ovDurSamples,
		&ovTTFTSum,
		&ovTTFTSamples,
		&overview.Metrics.ModelMismatchCount,
		&overview.Metrics.ErrorTotal,
		&overview.Metrics.Error401,
		&overview.Metrics.Error403,
		&overview.Metrics.Error429,
		&overview.Metrics.Error503,
		&overview.Metrics.Error5xx,
		&overview.Metrics.ErrorOther,
	); err != nil {
		return nil, fmt.Errorf("query lifecycle overview: %w", err)
	}
	overview.AvgSurvivalDays = float64(int64(overview.AvgSurvivalDays*10+0.5)) / 10
	if overview.TotalAccounts > 0 {
		overview.AvgStandardCostPerAcct = overview.Metrics.StandardCost / float64(overview.TotalAccounts)
	}
	service.ComputeLifecycleDerivedMetrics(&overview.Metrics, ovDurSum, ovDurSamples, ovTTFTSum, ovTTFTSamples, nil)
	overview.ArchiveReasonCounts = make(map[string]int64)

	// Global tab counts (independent of current stage tab) so the 4 stage pills show live totals.
	var tabPaidActive, tabExpiredFree, tabArchived, tabAll int64
	if tabErr := r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(CASE WHEN `+paidActiveCond+` THEN 1 END),
			COUNT(CASE WHEN p.lifecycle_stage = 'active' AND p.account_type <> 'apikey' AND NOT `+paidActiveCond+` THEN 1 END),
			COUNT(CASE WHEN p.lifecycle_stage = 'archived' THEN 1 END),
			COUNT(*)
		FROM account_lifecycle_profiles p
		LEFT JOIN accounts a ON a.id = p.account_id
	`).Scan(&tabPaidActive, &tabExpiredFree, &tabArchived, &tabAll); tabErr == nil {
		overview.PaidActiveAccounts = tabPaidActive
		overview.ExpiredFreeAccounts = tabExpiredFree
		overview.ArchivedAccounts = tabArchived
		overview.AllAccounts = tabAll
	}

	// Archive reason counts for filtered cohort.
	reasonRows, err := r.db.QueryContext(ctx, ctePrefix+`
		SELECT archive_reason, COUNT(*)
		FROM base
		WHERE lifecycle_stage = 'archived' AND archive_reason <> ''
		GROUP BY archive_reason
	`, args...)
	if err == nil {
		defer func() { _ = reasonRows.Close() }()
		for reasonRows.Next() {
			var rKey string
			var rCnt int64
			if scanErr := reasonRows.Scan(&rKey, &rCnt); scanErr == nil {
				overview.ArchiveReasonCounts[rKey] = rCnt
			}
		}
	}

	// 2. Paginated list query with safe ORDER BY mapping.
	orderExpr := resolveLifecycleOrderExpr(filter.SortBy, filter.Stage)
	orderDir := "DESC"
	if strings.EqualFold(filter.SortOrder, "asc") {
		orderDir = "ASC"
	}

	offset := (filter.Page - 1) * filter.PageSize
	listArgs := append(append([]any{}, args...), filter.PageSize, offset)
	limitPlaceholder := fmt.Sprintf("$%d", len(args)+1)
	offsetPlaceholder := fmt.Sprintf("$%d", len(args)+2)

	listSQL := ctePrefix + fmt.Sprintf(`
		SELECT
			account_id, account_name, platform, account_type, account_email, plan_type,
			lifecycle_stage, live_status, live_schedulable, live_error_message,
			archive_reason, archive_reason_auto, review_notes, registered_at,
			upgrade_status, source_batch, monthly_cost, monthly_cost_currency,
			created_at, first_used_at, last_used_at, expires_at, archived_at,
			snapshot_status, snapshot_error_message, snapshot_proxy_id, snapshot_proxy_name,
			snapshot_groups, external_meta,
			success_requests, input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens, total_tokens,
			standard_cost, account_cost, user_cost,
			duration_ms_sum, duration_samples, first_token_ms_sum, first_token_samples, model_mismatch_count,
			error_total, error_401, error_403, error_429, error_503, error_5xx, error_other, active_days,
			monitor_status, last_round_result, monitor_last_probe_at, monitor_last_degraded_at, monitor_normal_streak_start_at,
			monitor_region, monitor_stop_code, monitor_total_runs, monitor_degraded_runs, monitor_wobble_runs,
			monitor_decisive_runs, monitor_pass_runs, monitor_degraded_events
		FROM base
		ORDER BY %s %s NULLS LAST, account_id DESC
		LIMIT %s OFFSET %s
	`, orderExpr, orderDir, limitPlaceholder, offsetPlaceholder)

	rows, err := r.db.QueryContext(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, fmt.Errorf("query lifecycle list: %w", err)
	}
	defer func() { _ = rows.Close() }()

	now := time.Now().UTC()
	items := make([]service.AccountLifecycleListItem, 0, filter.PageSize)
	for rows.Next() {
		var (
			item         service.AccountLifecycleListItem
			regAt        sql.NullTime
			monthlyCost  sql.NullFloat64
			firstUsedAt  sql.NullTime
			lastUsedAt   sql.NullTime
			expiresAt    sql.NullTime
			archivedAt   sql.NullTime
			proxyID      sql.NullInt64
			groupsBytes  []byte
			extBytes     []byte
			durSum         int64
			durSamples     int64
			ttftSum        int64
			ttftSamples    int64
			monStatus      string
			monLastRound   string
			monLastProbe   sql.NullTime
			monLastDeg     sql.NullTime
			monStreakStart sql.NullTime
			monRegion      string
			monStopCode    int
			monTotalRuns   int64
			monDegRuns     int64
			monWobbleRuns  int64
			monDecisive    int64
			monPassRuns    int64
			monDegEvents   int64
		)
		if err := rows.Scan(
			&item.Profile.AccountID,
			&item.Profile.AccountName,
			&item.Profile.Platform,
			&item.Profile.AccountType,
			&item.Profile.AccountEmail,
			&item.Profile.PlanType,
			&item.Profile.LifecycleStage,
			&item.Profile.LiveStatus,
			&item.Profile.LiveSchedulable,
			&item.Profile.LiveErrorMessage,
			&item.Profile.ArchiveReason,
			&item.Profile.ArchiveReasonAuto,
			&item.Profile.ReviewNotes,
			&regAt,
			&item.Profile.UpgradeStatus,
			&item.Profile.SourceBatch,
			&monthlyCost,
			&item.Profile.MonthlyCostCurrency,
			&item.Profile.CreatedAt,
			&firstUsedAt,
			&lastUsedAt,
			&expiresAt,
			&archivedAt,
			&item.Profile.SnapshotStatus,
			&item.Profile.SnapshotErrorMessage,
			&proxyID,
			&item.Profile.SnapshotProxyName,
			&groupsBytes,
			&extBytes,
			&item.Metrics.SuccessRequests,
			&item.Metrics.InputTokens,
			&item.Metrics.OutputTokens,
			&item.Metrics.CacheCreationTokens,
			&item.Metrics.CacheReadTokens,
			&item.Metrics.TotalTokens,
			&item.Metrics.StandardCost,
			&item.Metrics.AccountCost,
			&item.Metrics.UserCost,
			&durSum,
			&durSamples,
			&ttftSum,
			&ttftSamples,
			&item.Metrics.ModelMismatchCount,
			&item.Metrics.ErrorTotal,
			&item.Metrics.Error401,
			&item.Metrics.Error403,
			&item.Metrics.Error429,
			&item.Metrics.Error503,
			&item.Metrics.Error5xx,
			&item.Metrics.ErrorOther,
			&item.Metrics.ActiveDays,
			&monStatus,
			&monLastRound,
			&monLastProbe,
			&monLastDeg,
			&monStreakStart,
			&monRegion,
			&monStopCode,
			&monTotalRuns,
			&monDegRuns,
			&monWobbleRuns,
			&monDecisive,
			&monPassRuns,
			&monDegEvents,
		); err != nil {
			return nil, fmt.Errorf("scan lifecycle list item: %w", err)
		}
		hydrateLifecycleProfileNulls(&item.Profile, regAt, monthlyCost, firstUsedAt, lastUsedAt, expiresAt, archivedAt, proxyID, groupsBytes, extBytes, now)
		service.ComputeLifecycleDerivedMetrics(&item.Metrics, durSum, durSamples, ttftSum, ttftSamples, item.Profile.MonthlyCost)
		item.Degradation = buildLifecycleDegradationSummary(
			monStatus, monLastRound, monLastProbe, monLastDeg, monStreakStart,
			monRegion, monStopCode, monTotalRuns, monDegRuns, monWobbleRuns, monDecisive, monPassRuns, monDegEvents, now,
		)
		if segs := parseDegradationTimelineFromMeta(item.Profile.ExternalMeta); len(segs) > 0 {
			service.HydrateDegradationTimelineStats(item.Degradation, segs, item.Profile.ArchivedAt, now)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	lastSyncedAt := r.parseLastSyncedAt(ctx)

	return &service.AccountLifecycleListResponse{
		Items:        items,
		Total:        overview.TotalAccounts,
		Page:         filter.Page,
		PageSize:     filter.PageSize,
		Range:        filter.Range,
		StartDate:    startStr,
		EndDate:      endStr,
		Overview:     overview,
		LastSyncedAt: lastSyncedAt,
	}, nil
}

func (r *accountLifecycleRepository) GetDetail(ctx context.Context, accountID int64, rangeKey string, startDate, endDate *time.Time, eventLimit int) (*service.AccountLifecycleDetailResponse, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("db not initialized")
	}

	profile, err := r.getProfileByAccountID(ctx, accountID)
	if err != nil {
		return nil, err
	}

	summary, err := r.aggregateMetricsForAccount(ctx, accountID, startDate, endDate, profile.MonthlyCost)
	if err != nil {
		return nil, err
	}
	lifetime, err := r.aggregateMetricsForAccount(ctx, accountID, nil, nil, profile.MonthlyCost)
	if err != nil {
		return nil, err
	}
	trend, err := r.getDailyTrendForAccount(ctx, accountID, startDate, endDate)
	if err != nil {
		return nil, err
	}
	events, eventsTotal, err := r.ListEvents(ctx, accountID, "", 1, eventLimit)
	if err != nil {
		return nil, err
	}
	related, err := r.listRelatedByEmail(ctx, accountID, profile.AccountEmail)
	if err != nil {
		related = []service.AccountLifecycleRelatedAccount{}
	}
	degradation := r.getDegradationSummaryForAccount(ctx, accountID)
	now := time.Now().UTC()
	if degradation != nil && profile != nil {
		segs := parseDegradationTimelineFromMeta(profile.ExternalMeta)
		if len(segs) == 0 && len(degradation.RecentRuns) > 0 {
			segs = buildFallbackSegmentsFromRuns(degradation.RecentRuns)
		}
		if len(segs) > 0 {
			service.HydrateDegradationTimelineStats(degradation, segs, profile.ArchivedAt, now)
		}
	}

	lifetimeTrend := trend
	if startDate != nil || endDate != nil {
		if fullTrend, ftErr := r.getDailyTrendForAccount(ctx, accountID, nil, nil); ftErr == nil {
			lifetimeTrend = fullTrend
		}
	}
	dailyHealth := service.BuildLifecycleDailyHealth(profile, degradation, lifetimeTrend, now)
	planStageMetrics := service.BuildLifecyclePlanStageMetrics(profile, degradation, lifetimeTrend, now)

	startStr := ""
	endStr := ""
	if startDate != nil {
		startStr = startDate.Format("2006-01-02")
	}
	if endDate != nil {
		endStr = endDate.Format("2006-01-02")
	}

	return &service.AccountLifecycleDetailResponse{
		Profile:          *profile,
		Degradation:      degradation,
		Range:            rangeKey,
		StartDate:        startStr,
		EndDate:          endStr,
		Summary:          summary,
		Lifetime:         lifetime,
		DailyTrend:       trend,
		DailyHealth:      dailyHealth,
		PlanStageMetrics: planStageMetrics,
		Events:           events,
		EventsTotal:      eventsTotal,
		RelatedAccounts:  related,
		LastSyncedAt:     r.parseLastSyncedAt(ctx),
	}, nil
}

func (r *accountLifecycleRepository) getProfileByAccountID(ctx context.Context, accountID int64) (*service.AccountLifecycleProfile, error) {
	const sqlQuery = `
		SELECT
			p.account_id,
			COALESCE(NULLIF(a.name, ''), p.account_name),
			COALESCE(NULLIF(a.platform, ''), p.platform),
			COALESCE(NULLIF(a.type, ''), p.account_type),
			p.account_email,
			p.plan_type,
			p.lifecycle_stage,
			COALESCE(a.status, p.snapshot_status),
			COALESCE(a.schedulable, FALSE),
			COALESCE(a.error_message, p.snapshot_error_message, ''),
			p.archive_reason,
			p.archive_reason_auto,
			p.review_notes,
			p.registered_at,
			p.upgrade_status,
			p.source_batch,
			p.monthly_cost,
			p.monthly_cost_currency,
			COALESCE(a.created_at, p.created_at),
			p.first_used_at,
			a.last_used_at,
			a.expires_at,
			COALESCE(p.archived_at, a.deleted_at),
			p.snapshot_status,
			p.snapshot_error_message,
			COALESCE(a.proxy_id, p.snapshot_proxy_id),
			COALESCE(NULLIF(pr.name, ''), p.snapshot_proxy_name, ''),
			CASE
				WHEN p.lifecycle_stage = 'active' THEN COALESCE((
					SELECT jsonb_agg(jsonb_build_object('id', g.id, 'name', g.name) ORDER BY g.id)
					FROM account_groups ag
					JOIN groups g ON g.id = ag.group_id
					WHERE ag.account_id = p.account_id
				), p.snapshot_groups)
				ELSE p.snapshot_groups
			END,
			p.external_meta
		FROM account_lifecycle_profiles p
		LEFT JOIN accounts a ON a.id = p.account_id
		LEFT JOIN proxies pr ON pr.id = COALESCE(a.proxy_id, p.snapshot_proxy_id)
		WHERE p.account_id = $1
	`

	var (
		profile     service.AccountLifecycleProfile
		regAt       sql.NullTime
		monthlyCost sql.NullFloat64
		firstUsedAt sql.NullTime
		lastUsedAt  sql.NullTime
		expiresAt   sql.NullTime
		archivedAt  sql.NullTime
		proxyID     sql.NullInt64
		groupsBytes []byte
		extBytes    []byte
	)
	err := r.db.QueryRowContext(ctx, sqlQuery, accountID).Scan(
		&profile.AccountID,
		&profile.AccountName,
		&profile.Platform,
		&profile.AccountType,
		&profile.AccountEmail,
		&profile.PlanType,
		&profile.LifecycleStage,
		&profile.LiveStatus,
		&profile.LiveSchedulable,
		&profile.LiveErrorMessage,
		&profile.ArchiveReason,
		&profile.ArchiveReasonAuto,
		&profile.ReviewNotes,
		&regAt,
		&profile.UpgradeStatus,
		&profile.SourceBatch,
		&monthlyCost,
		&profile.MonthlyCostCurrency,
		&profile.CreatedAt,
		&firstUsedAt,
		&lastUsedAt,
		&expiresAt,
		&archivedAt,
		&profile.SnapshotStatus,
		&profile.SnapshotErrorMessage,
		&proxyID,
		&profile.SnapshotProxyName,
		&groupsBytes,
		&extBytes,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrAccountNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query lifecycle profile %d: %w", accountID, err)
	}
	hydrateLifecycleProfileNulls(&profile, regAt, monthlyCost, firstUsedAt, lastUsedAt, expiresAt, archivedAt, proxyID, groupsBytes, extBytes, time.Now().UTC())
	return &profile, nil
}

func (r *accountLifecycleRepository) aggregateMetricsForAccount(ctx context.Context, accountID int64, startDate, endDate *time.Time, monthlyCost *float64) (service.AccountLifecycleMetrics, error) {
	args := []any{accountID}
	where := "WHERE account_id = $1"
	if startDate != nil {
		args = append(args, startDate.Format("2006-01-02"))
		where += fmt.Sprintf(" AND stat_date >= $%d::date", len(args))
	}
	if endDate != nil {
		args = append(args, endDate.Format("2006-01-02"))
		where += fmt.Sprintf(" AND stat_date <= $%d::date", len(args))
	}

	var (
		m           service.AccountLifecycleMetrics
		durSum      int64
		durSamples  int64
		ttftSum     int64
		ttftSamples int64
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(success_requests), 0),
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_creation_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(total_tokens), 0),
			COALESCE(SUM(standard_cost), 0)::double precision,
			COALESCE(SUM(account_cost), 0)::double precision,
			COALESCE(SUM(user_cost), 0)::double precision,
			COALESCE(SUM(duration_ms_sum), 0),
			COALESCE(SUM(duration_samples), 0),
			COALESCE(SUM(first_token_ms_sum), 0),
			COALESCE(SUM(first_token_samples), 0),
			COALESCE(SUM(model_mismatch_count), 0),
			COALESCE(SUM(error_total), 0),
			COALESCE(SUM(error_401), 0),
			COALESCE(SUM(error_403), 0),
			COALESCE(SUM(error_429), 0),
			COALESCE(SUM(error_503), 0),
			COALESCE(SUM(error_5xx), 0),
			COALESCE(SUM(error_other), 0),
			COUNT(CASE WHEN success_requests > 0 THEN 1 END)
		FROM account_lifecycle_daily_stats
	`+where, args...).Scan(
		&m.SuccessRequests,
		&m.InputTokens,
		&m.OutputTokens,
		&m.CacheCreationTokens,
		&m.CacheReadTokens,
		&m.TotalTokens,
		&m.StandardCost,
		&m.AccountCost,
		&m.UserCost,
		&durSum,
		&durSamples,
		&ttftSum,
		&ttftSamples,
		&m.ModelMismatchCount,
		&m.ErrorTotal,
		&m.Error401,
		&m.Error403,
		&m.Error429,
		&m.Error503,
		&m.Error5xx,
		&m.ErrorOther,
		&m.ActiveDays,
	)
	if err != nil {
		return m, fmt.Errorf("aggregate lifecycle metrics %d: %w", accountID, err)
	}
	service.ComputeLifecycleDerivedMetrics(&m, durSum, durSamples, ttftSum, ttftSamples, monthlyCost)
	return m, nil
}

func (r *accountLifecycleRepository) getDailyTrendForAccount(ctx context.Context, accountID int64, startDate, endDate *time.Time) ([]service.AccountLifecycleDailyPoint, error) {
	args := []any{accountID}
	where := "WHERE account_id = $1"
	if startDate != nil {
		args = append(args, startDate.Format("2006-01-02"))
		where += fmt.Sprintf(" AND stat_date >= $%d::date", len(args))
	}
	if endDate != nil {
		args = append(args, endDate.Format("2006-01-02"))
		where += fmt.Sprintf(" AND stat_date <= $%d::date", len(args))
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			TO_CHAR(stat_date, 'YYYY-MM-DD') AS stat_date,
			success_requests, input_tokens, output_tokens, cache_creation_tokens, cache_read_tokens, total_tokens,
			standard_cost::double precision, account_cost::double precision, user_cost::double precision,
			duration_ms_sum, duration_samples, first_token_ms_sum, first_token_samples,
			error_total, error_401, error_403, error_429, error_503, error_5xx, error_other
		FROM account_lifecycle_daily_stats
	`+where+` ORDER BY stat_date ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("query lifecycle daily trend %d: %w", accountID, err)
	}
	defer func() { _ = rows.Close() }()

	points := make([]service.AccountLifecycleDailyPoint, 0, 32)
	for rows.Next() {
		var (
			pt          service.AccountLifecycleDailyPoint
			durSum      int64
			durSamples  int64
			ttftSum     int64
			ttftSamples int64
		)
		if err := rows.Scan(
			&pt.Date,
			&pt.SuccessRequests,
			&pt.InputTokens,
			&pt.OutputTokens,
			&pt.CacheCreationTokens,
			&pt.CacheReadTokens,
			&pt.TotalTokens,
			&pt.StandardCost,
			&pt.AccountCost,
			&pt.UserCost,
			&durSum,
			&durSamples,
			&ttftSum,
			&ttftSamples,
			&pt.ErrorTotal,
			&pt.Error401,
			&pt.Error403,
			&pt.Error429,
			&pt.Error503,
			&pt.Error5xx,
			&pt.ErrorOther,
		); err != nil {
			return nil, err
		}
		if t, parseErr := time.Parse("2006-01-02", pt.Date); parseErr == nil {
			pt.Label = t.Format("01/02")
		} else {
			pt.Label = pt.Date
		}
		var tmp service.AccountLifecycleMetrics
		tmp.SuccessRequests = pt.SuccessRequests
		tmp.ErrorTotal = pt.ErrorTotal
		tmp.Error429 = pt.Error429
		service.ComputeLifecycleDerivedMetrics(&tmp, durSum, durSamples, ttftSum, ttftSamples, nil)
		pt.EffectiveSuccessRate = tmp.EffectiveSuccessRate
		pt.TotalSuccessRate = tmp.TotalSuccessRate
		pt.AvgDurationMs = tmp.AvgDurationMs
		pt.AvgFirstTokenMs = tmp.AvgFirstTokenMs
		points = append(points, pt)
	}
	return points, rows.Err()
}

func (r *accountLifecycleRepository) ListEvents(ctx context.Context, accountID int64, eventType string, page, pageSize int) ([]service.AccountLifecycleEvent, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, fmt.Errorf("db not initialized")
	}
	args := []any{accountID}
	where := "WHERE account_id = $1"
	if eventType != "" {
		args = append(args, eventType)
		where += fmt.Sprintf(" AND event_type = $%d", len(args))
	}

	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM account_lifecycle_events "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	listArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT id, account_id, event_type, severity, source, title, detail, metadata, occurred_at
		FROM account_lifecycle_events
		%s
		ORDER BY occurred_at DESC, id DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	events := make([]service.AccountLifecycleEvent, 0, pageSize)
	for rows.Next() {
		var ev service.AccountLifecycleEvent
		var metaBytes []byte
		if err := rows.Scan(&ev.ID, &ev.AccountID, &ev.EventType, &ev.Severity, &ev.Source, &ev.Title, &ev.Detail, &metaBytes, &ev.OccurredAt); err != nil {
			return nil, 0, err
		}
		if len(metaBytes) > 0 {
			_ = json.Unmarshal(metaBytes, &ev.Metadata)
		}
		if ev.Metadata == nil {
			ev.Metadata = map[string]any{}
		}
		events = append(events, ev)
	}
	return events, total, rows.Err()
}

func (r *accountLifecycleRepository) listRelatedByEmail(ctx context.Context, excludeAccountID int64, email string) ([]service.AccountLifecycleRelatedAccount, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return []service.AccountLifecycleRelatedAccount{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			p.account_id,
			COALESCE(NULLIF(a.name, ''), p.account_name),
			COALESCE(NULLIF(a.platform, ''), p.platform),
			p.plan_type,
			p.lifecycle_stage,
			p.archive_reason,
			COALESCE(a.created_at, p.created_at) AS created_at,
			COALESCE(p.archived_at, a.deleted_at) AS archived_at,
			COALESCE(SUM(d.standard_cost), 0)::double precision AS standard_cost,
			COALESCE(SUM(d.total_tokens), 0) AS total_tokens
		FROM account_lifecycle_profiles p
		LEFT JOIN accounts a ON a.id = p.account_id
		LEFT JOIN account_lifecycle_daily_stats d ON d.account_id = p.account_id
		WHERE p.account_email = $1 AND p.account_id <> $2
		GROUP BY p.account_id, a.name, a.platform, p.account_name, p.platform, p.plan_type,
		         p.lifecycle_stage, p.archive_reason, a.created_at, p.created_at, p.archived_at, a.deleted_at
		ORDER BY COALESCE(a.created_at, p.created_at) DESC
		LIMIT 20
	`, email, excludeAccountID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	now := time.Now().UTC()
	out := make([]service.AccountLifecycleRelatedAccount, 0)
	for rows.Next() {
		var item service.AccountLifecycleRelatedAccount
		var archivedAt sql.NullTime
		if err := rows.Scan(
			&item.AccountID,
			&item.AccountName,
			&item.Platform,
			&item.PlanType,
			&item.LifecycleStage,
			&item.ArchiveReason,
			&item.CreatedAt,
			&archivedAt,
			&item.StandardCost,
			&item.TotalTokens,
		); err != nil {
			return nil, err
		}
		if archivedAt.Valid {
			t := archivedAt.Time
			item.ArchivedAt = &t
		}
		item.SurvivalDays = service.ComputeSurvivalDays(item.CreatedAt, item.ArchivedAt, now)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *accountLifecycleRepository) UpdateProfile(ctx context.Context, accountID int64, input *service.UpdateAccountLifecycleProfileInput) (*service.AccountLifecycleProfile, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("db not initialized")
	}

	// Ensure profile row exists (e.g. brand-new account before first rollup).
	_ = r.CaptureAccountSnapshot(ctx, accountID, false, "")

	sets := []string{"updated_at = NOW()"}
	args := make([]any, 0, 10)
	nextArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	if input.ArchiveReason != nil {
		sets = append(sets, "archive_reason = "+nextArg(*input.ArchiveReason))
		sets = append(sets, "archive_reason_auto = FALSE")
	}
	if input.ReviewNotes != nil {
		sets = append(sets, "review_notes = "+nextArg(*input.ReviewNotes))
	}
	if input.ClearRegisteredAt {
		sets = append(sets, "registered_at = NULL")
	} else if input.RegisteredAt != nil {
		sets = append(sets, "registered_at = "+nextArg(*input.RegisteredAt))
	}
	if input.UpgradeStatus != nil {
		sets = append(sets, "upgrade_status = "+nextArg(strings.TrimSpace(*input.UpgradeStatus)))
	}
	if input.SourceBatch != nil {
		sets = append(sets, "source_batch = "+nextArg(strings.TrimSpace(*input.SourceBatch)))
	}
	if input.ClearMonthlyCost {
		sets = append(sets, "monthly_cost = NULL")
	} else if input.MonthlyCost != nil {
		sets = append(sets, "monthly_cost = "+nextArg(*input.MonthlyCost))
	}
	if input.MonthlyCostCurrency != nil {
		sets = append(sets, "monthly_cost_currency = "+nextArg(*input.MonthlyCostCurrency))
	}
	if input.AccountEmail != nil {
		sets = append(sets, "account_email = "+nextArg(*input.AccountEmail))
	}
	if input.UpdatePlanHistory {
		phJSON, mErr := json.Marshal(input.PlanHistory)
		if mErr != nil {
			return nil, fmt.Errorf("marshal plan_history: %w", mErr)
		}
		sets = append(sets, "external_meta = jsonb_set(COALESCE(external_meta, '{}'::jsonb), '{plan_history}', "+nextArg(string(phJSON))+"::jsonb, true)")
		if len(input.PlanHistory) > 0 {
			latestPlan := input.PlanHistory[len(input.PlanHistory)-1].Plan
			if latestPlan != "" {
				sets = append(sets, "plan_type = "+nextArg(latestPlan))
			}
		}
	}

	idArg := nextArg(accountID)
	res, err := r.db.ExecContext(ctx, "UPDATE account_lifecycle_profiles SET "+strings.Join(sets, ", ")+" WHERE account_id = "+idArg, args...)
	if err != nil {
		return nil, fmt.Errorf("update lifecycle profile %d: %w", accountID, err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return nil, service.ErrAccountNotFound
	}
	return r.getProfileByAccountID(ctx, accountID)
}

func (r *accountLifecycleRepository) parseLastSyncedAt(ctx context.Context) *time.Time {
	raw, err := r.GetSyncState(ctx, "last_synced_at")
	if err != nil || strings.TrimSpace(raw) == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(raw)); err == nil {
		return &t
	}
	return nil
}

func resolveLifecycleOrderExpr(sortBy, stage string) string {
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "account_name":
		return "LOWER(account_name)"
	case "email":
		return "LOWER(COALESCE(NULLIF(account_email, ''), account_name))"
	case "standard_cost":
		return "standard_cost"
	case "account_cost":
		return "account_cost"
	case "user_cost":
		return "user_cost"
	case "total_tokens":
		return "total_tokens"
	case "success_requests":
		return "success_requests"
	case "error_total":
		return "error_total"
	case "error_403":
		return "error_403"
	case "error_503":
		return "error_503"
	case "effective_success_rate":
		return "CASE WHEN (success_requests + GREATEST(error_total - error_429, 0)) > 0 THEN success_requests::double precision / (success_requests + GREATEST(error_total - error_429, 0)) ELSE NULL END"
	case "total_success_rate":
		return "CASE WHEN (success_requests + error_total) > 0 THEN success_requests::double precision / (success_requests + error_total) ELSE NULL END"
	case "cache_hit_rate":
		return "CASE WHEN (input_tokens + cache_read_tokens + cache_creation_tokens) > 0 THEN cache_read_tokens::double precision / (input_tokens + cache_read_tokens + cache_creation_tokens) ELSE NULL END"
	case "survival_days":
		return "survival_days"
	case "active_days":
		return "active_days"
	case "archived_at":
		return "archived_at"
	case "created_at":
		return "created_at"
	case "last_used_at":
		return "last_used_at"
	default:
		if stage == service.LifecycleStageArchived {
			return "archived_at"
		}
		return "LOWER(account_name)"
	}
}

func hydrateLifecycleProfileNulls(
	profile *service.AccountLifecycleProfile,
	regAt sql.NullTime,
	monthlyCost sql.NullFloat64,
	firstUsedAt, lastUsedAt, expiresAt, archivedAt sql.NullTime,
	proxyID sql.NullInt64,
	groupsBytes, extBytes []byte,
	now time.Time,
) {
	if regAt.Valid {
		t := regAt.Time
		profile.RegisteredAt = &t
	}
	if monthlyCost.Valid {
		v := monthlyCost.Float64
		profile.MonthlyCost = &v
	}
	if firstUsedAt.Valid {
		t := firstUsedAt.Time
		profile.FirstUsedAt = &t
	}
	if lastUsedAt.Valid {
		t := lastUsedAt.Time
		profile.LastUsedAt = &t
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		profile.ExpiresAt = &t
	}
	if archivedAt.Valid {
		t := archivedAt.Time
		profile.ArchivedAt = &t
	}
	if proxyID.Valid {
		v := proxyID.Int64
		profile.SnapshotProxyID = &v
	}
	if len(groupsBytes) > 0 {
		_ = json.Unmarshal(groupsBytes, &profile.SnapshotGroups)
	}
	if profile.SnapshotGroups == nil {
		profile.SnapshotGroups = []service.AccountLifecycleGroupSnapshot{}
	}
	if len(extBytes) > 0 {
		_ = json.Unmarshal(extBytes, &profile.ExternalMeta)
	}
	if profile.ExternalMeta == nil {
		profile.ExternalMeta = map[string]any{}
	}
	if profile.ExpiresAt == nil {
		if rawExp, ok := profile.ExternalMeta["subscription_expires_at"].(string); ok && strings.TrimSpace(rawExp) != "" {
			if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(rawExp)); err == nil {
				utc := parsed.UTC()
				profile.ExpiresAt = &utc
			}
		}
	}
	profile.PlanType = service.NormalizeLifecyclePlan(profile.PlanType)
	profile.PlanHistory = parsePlanHistoryFromMeta(profile.ExternalMeta)
	if len(profile.PlanHistory) == 0 && profile.PlanType != "" {
		anchor := profile.CreatedAt
		if profile.RegisteredAt != nil && !profile.RegisteredAt.IsZero() && (anchor.IsZero() || profile.RegisteredAt.Before(anchor)) {
			anchor = *profile.RegisteredAt
		}
		if profile.FirstUsedAt != nil && !profile.FirstUsedAt.IsZero() && (anchor.IsZero() || profile.FirstUsedAt.Before(anchor)) {
			anchor = *profile.FirstUsedAt
		}
		if anchor.IsZero() {
			anchor = now
		}
		profile.PlanHistory = []service.AccountLifecyclePlanStage{
			{Plan: profile.PlanType, At: anchor.UTC(), Source: "auto"},
		}
	}
	profile.SurvivalDays = service.ComputeSurvivalDays(profile.CreatedAt, profile.ArchivedAt, now)
	if profile.MonthlyCostCurrency == "" {
		profile.MonthlyCostCurrency = "USD"
	}
	// Ensure timezone package is linked/used cleanly if needed.
	_ = timezone.Location()
}

func buildSyntheticLifecycleAccount(
	id int64,
	name, platform, acctType, status, errMsg, tempReason string,
	credsJSON, extraJSON []byte,
	expiresAt sql.NullTime,
) *service.Account {
	acc := &service.Account{
		ID:                      id,
		Name:                    name,
		Platform:                platform,
		Type:                    acctType,
		Status:                  status,
		ErrorMessage:            errMsg,
		TempUnschedulableReason: tempReason,
	}
	if len(credsJSON) > 0 {
		_ = json.Unmarshal(credsJSON, &acc.Credentials)
	}
	if len(extraJSON) > 0 {
		_ = json.Unmarshal(extraJSON, &acc.Extra)
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		acc.ExpiresAt = &t
	}
	return acc
}

func buildLifecycleDegradationSummary(
	status, lastRound string,
	lastProbe, lastDegraded, streakStart sql.NullTime,
	region string,
	stopCode int,
	totalRuns, degradedRuns, wobbleRuns, decisiveRuns, passRuns, degradedEvents int64,
	now time.Time,
) *service.AccountLifecycleDegradationSummary {
	if status == "" {
		status = service.AccountMonitorStatusUnknown
	}
	out := &service.AccountLifecycleDegradationSummary{
		MonitorStatus:     status,
		LastRoundResult:   lastRound,
		DegradedEvents:    degradedEvents,
		TotalProbeRuns:    totalRuns,
		DegradedProbeRuns: degradedRuns,
		WobbleProbeRuns:   wobbleRuns,
		Region:            region,
		StopCode:          stopCode,
	}
	if lastProbe.Valid {
		t := lastProbe.Time
		out.LastProbeAt = &t
	}
	if lastDegraded.Valid {
		t := lastDegraded.Time
		out.LastDegradedAt = &t
	}
	if streakStart.Valid && status == service.AccountMonitorStatusNormal {
		days := now.Sub(streakStart.Time).Hours() / 24.0
		if days < 0 {
			days = 0
		}
		out.NormalStreakDays = float64(int64(days*10+0.5)) / 10
	}
	if decisiveRuns > 0 {
		rate := float64(passRuns) * 100.0 / float64(decisiveRuns)
		rate = float64(int64(rate*10+0.5)) / 10
		out.ProbePassRate = &rate
	}
	return out
}

func (r *accountLifecycleRepository) getDegradationSummaryForAccount(ctx context.Context, accountID int64) *service.AccountLifecycleDegradationSummary {
	if r == nil || r.db == nil || accountID <= 0 {
		return nil
	}
	var (
		status      string
		lastRound   string
		lastProbe   sql.NullTime
		lastDeg     sql.NullTime
		streakStart sql.NullTime
		region      string
		stopCode    int
	)
	_ = r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(monitor_status, 'unknown'),
			COALESCE(last_round_result, ''),
			last_checked_at,
			streak_since,
			COALESCE(region, ''),
			COALESCE(stop_code, 0)
		FROM account_monitor_account_state
		WHERE account_id = $1
	`, accountID).Scan(&status, &lastRound, &lastProbe, &streakStart, &region, &stopCode)

	var (
		totalRuns, degRuns, wobbleRuns, decisiveRuns, passRuns int64
		lastDegRun                                             sql.NullTime
	)
	_ = r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COUNT(CASE WHEN round_result = 'degraded' THEN 1 END),
			COUNT(CASE WHEN round_result = 'wobble' THEN 1 END),
			COUNT(CASE WHEN round_result IN ('normal', 'wobble', 'degraded') THEN 1 END),
			COUNT(CASE WHEN round_result IN ('normal', 'wobble') THEN 1 END),
			MAX(CASE WHEN round_result = 'degraded' THEN created_at END)
		FROM account_monitor_runs
		WHERE account_id = $1
	`, accountID).Scan(&totalRuns, &degRuns, &wobbleRuns, &decisiveRuns, &passRuns, &lastDegRun)

	var (
		degEvents    int64
		lastDegEvent sql.NullTime
	)
	_ = r.db.QueryRowContext(ctx, `
		SELECT COUNT(*), MAX(occurred_at)
		FROM account_lifecycle_events
		WHERE account_id = $1
		  AND event_type = 'degradation_changed'
		  AND COALESCE(metadata->>'to_status', '') IN ('mild_degraded', 'degraded')
	`, accountID).Scan(&degEvents, &lastDegEvent)

	if lastDegRun.Valid && (!lastDegEvent.Valid || lastDegRun.Time.After(lastDegEvent.Time)) {
		lastDeg = lastDegRun
	} else if lastDegEvent.Valid {
		lastDeg = lastDegEvent
	}

	summary := buildLifecycleDegradationSummary(
		status, lastRound, lastProbe, lastDeg, streakStart,
		region, stopCode, totalRuns, degRuns, wobbleRuns, decisiveRuns, passRuns, degEvents, time.Now().UTC(),
	)

	// Load latest 15 probe runs for IQ color bars in Lifecycle Detail Modal.
	runRows, err := r.db.QueryContext(ctx, `
		SELECT id, account_id, policy_id, trigger_source, model, round_result, duration_ms, http_status, error_message, question_results, created_at
		FROM account_monitor_runs
		WHERE account_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT 15
	`, accountID)
	if err == nil {
		defer func() { _ = runRows.Close() }()
		recent := make([]service.AccountMonitorRun, 0, 15)
		for runRows.Next() {
			var (
				run      service.AccountMonitorRun
				policyID sql.NullInt64
				qrBytes  []byte
			)
			if sErr := runRows.Scan(
				&run.ID, &run.AccountID, &policyID, &run.TriggerSource, &run.Model,
				&run.RoundResult, &run.DurationMs, &run.HTTPStatus, &run.ErrorMessage, &qrBytes, &run.CreatedAt,
			); sErr == nil {
				if policyID.Valid {
					v := policyID.Int64
					run.PolicyID = &v
				}
				if len(qrBytes) > 0 {
					_ = json.Unmarshal(qrBytes, &run.QuestionResults)
				}
				recent = append(recent, run)
			}
		}
		summary.RecentRuns = recent
	}
	return summary
}

func (r *accountLifecycleRepository) SyncDegradationTimeline(ctx context.Context, accountID int64, segments []service.AccountLifecycleDegradationSegment) error {
	if r == nil || r.db == nil || accountID <= 0 || len(segments) == 0 {
		return nil
	}
	// Cap stored segments to the latest 120 chronological segments to keep JSONB compact.
	if len(segments) > 120 {
		segments = segments[len(segments)-120:]
	}
	raw, err := json.Marshal(segments)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `
		UPDATE account_lifecycle_profiles
		SET external_meta = jsonb_set(COALESCE(external_meta, '{}'::jsonb), '{degradation_timeline}', $1::jsonb, true),
		    updated_at = NOW()
		WHERE account_id = $2
	`, string(raw), accountID)
	return err
}

func (r *accountLifecycleRepository) reconcileAutoPlanStage(
	ctx context.Context,
	accountID int64,
	existingStages []service.AccountLifecyclePlanStage,
	prevPlanRaw, newPlanRaw string,
	anchorAt, now time.Time,
) {
	newPlan := service.NormalizeLifecyclePlan(newPlanRaw)
	if newPlan == "" {
		return
	}
	prevPlan := service.NormalizeLifecyclePlan(prevPlanRaw)
	if len(existingStages) == 0 {
		initial := []service.AccountLifecyclePlanStage{
			{Plan: newPlan, At: anchorAt.UTC(), Source: "auto"},
		}
		if prevPlan != "" && prevPlan != newPlan {
			initial = []service.AccountLifecyclePlanStage{
				{Plan: prevPlan, At: anchorAt.UTC(), Source: "auto"},
				{Plan: newPlan, At: now.UTC(), Source: "auto"},
			}
			r.insertPlanChangedEvent(ctx, accountID, prevPlan, newPlan, now)
		}
		r.persistPlanHistoryMeta(ctx, accountID, initial)
		return
	}

	last := existingStages[len(existingStages)-1]
	lastPlan := service.NormalizeLifecyclePlan(last.Plan)
	if lastPlan == newPlan {
		// Fix legacy v0.2.31-z.9 auto-seeded single stage whose timestamp was initialized to sync time instead of earliest history anchor.
		if len(existingStages) == 1 && existingStages[0].Source == "auto" && !anchorAt.IsZero() && anchorAt.Before(existingStages[0].At.Add(-time.Hour)) {
			fixed := []service.AccountLifecyclePlanStage{
				{Plan: newPlan, At: anchorAt.UTC(), Note: existingStages[0].Note, Source: "auto"},
			}
			r.persistPlanHistoryMeta(ctx, accountID, fixed)
		}
		return
	}
	updated := append(append([]service.AccountLifecyclePlanStage(nil), existingStages...), service.AccountLifecyclePlanStage{
		Plan:   newPlan,
		At:     now.UTC(),
		Source: "auto",
	})
	if len(updated) > 30 {
		updated = updated[len(updated)-30:]
	}
	r.persistPlanHistoryMeta(ctx, accountID, updated)
	r.insertPlanChangedEvent(ctx, accountID, lastPlan, newPlan, now)
}

func (r *accountLifecycleRepository) persistSubscriptionExpiresMeta(ctx context.Context, accountID int64, expiresAt time.Time) {
	raw, err := json.Marshal(expiresAt.UTC().Format(time.RFC3339))
	if err != nil {
		return
	}
	_, _ = r.db.ExecContext(ctx, `
		UPDATE account_lifecycle_profiles
		SET external_meta = jsonb_set(COALESCE(external_meta, '{}'::jsonb), '{subscription_expires_at}', $1::jsonb, true),
		    updated_at = NOW()
		WHERE account_id = $2
	`, string(raw), accountID)
}

func (r *accountLifecycleRepository) persistPlanHistoryMeta(ctx context.Context, accountID int64, stages []service.AccountLifecyclePlanStage) {
	raw, err := json.Marshal(stages)
	if err != nil {
		return
	}
	_, _ = r.db.ExecContext(ctx, `
		UPDATE account_lifecycle_profiles
		SET external_meta = jsonb_set(COALESCE(external_meta, '{}'::jsonb), '{plan_history}', $1::jsonb, true),
		    updated_at = NOW()
		WHERE account_id = $2
	`, string(raw), accountID)
}

func (r *accountLifecycleRepository) insertPlanChangedEvent(ctx context.Context, accountID int64, fromPlan, toPlan string, occurredAt time.Time) {
	sev := service.LifecycleSeverityInfo
	if service.LifecyclePlanRank(toPlan) > service.LifecyclePlanRank(fromPlan) {
		sev = service.LifecycleSeveritySuccess
	}
	_ = r.InsertEvent(ctx, &service.AccountLifecycleEvent{
		AccountID: accountID,
		EventType: service.LifecycleEventPlanChanged,
		Severity:  sev,
		Source:    service.LifecycleSourceSystem,
		Title:     fmt.Sprintf("套餐变更：%s → %s", service.FormatLifecyclePlanLabel(fromPlan), service.FormatLifecyclePlanLabel(toPlan)),
		Detail:    fmt.Sprintf("自动检测到套餐从 %s 变为 %s", service.FormatLifecyclePlanLabel(fromPlan), service.FormatLifecyclePlanLabel(toPlan)),
		Metadata: map[string]any{
			"from_plan": fromPlan,
			"to_plan":   toPlan,
		},
		OccurredAt: occurredAt.UTC(),
	})
}

func parsePlanHistoryFromMeta(meta map[string]any) []service.AccountLifecyclePlanStage {
	if len(meta) == 0 {
		return nil
	}
	raw, ok := meta["plan_history"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var stages []service.AccountLifecyclePlanStage
	if json.Unmarshal(b, &stages) != nil || len(stages) == 0 {
		return nil
	}
	out := make([]service.AccountLifecyclePlanStage, 0, len(stages))
	for _, st := range stages {
		p := service.NormalizeLifecyclePlan(st.Plan)
		if p == "" || st.At.IsZero() {
			continue
		}
		st.Plan = p
		out = append(out, st)
	}
	return out
}

func parseDegradationTimelineFromMeta(meta map[string]any) []service.AccountLifecycleDegradationSegment {
	if len(meta) == 0 {
		return nil
	}
	raw, ok := meta["degradation_timeline"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var segs []service.AccountLifecycleDegradationSegment
	if json.Unmarshal(b, &segs) != nil || len(segs) == 0 {
		return nil
	}
	return segs
}

func buildFallbackSegmentsFromRuns(runs []service.AccountMonitorRun) []service.AccountLifecycleDegradationSegment {
	if len(runs) == 0 {
		return nil
	}
	// runs are newest-first; walk oldest-first.
	segs := make([]service.AccountLifecycleDegradationSegment, 0, 8)
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.RoundResult != service.MonitorRoundNormal && run.RoundResult != service.MonitorRoundWobble && run.RoundResult != service.MonitorRoundDegraded {
			continue
		}
		state := "normal"
		wobble := 0
		if run.RoundResult == service.MonitorRoundDegraded {
			state = "degraded"
		} else if run.RoundResult == service.MonitorRoundWobble {
			wobble = 1
		}
		at := run.CreatedAt.UTC()
		if n := len(segs); n > 0 && segs[n-1].State == state {
			segs[n-1].Rounds++
			segs[n-1].Wobble += wobble
			if at.After(segs[n-1].Last) {
				segs[n-1].Last = at
			}
			continue
		}
		if n := len(segs); n > 0 {
			end := at
			segs[n-1].End = &end
		}
		segs = append(segs, service.AccountLifecycleDegradationSegment{
			State:  state,
			Start:  at,
			Last:   at,
			Rounds: 1,
			Wobble: wobble,
		})
	}
	return segs
}

func (r *accountLifecycleRepository) GetWeComDailyReportData(ctx context.Context, reportDate time.Time, expiringDays, upgradeStreakDays int) (*service.WeComDailyReportData, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("db not initialized")
	}
	if expiringDays <= 0 {
		expiringDays = 3
	}
	if upgradeStreakDays <= 0 {
		upgradeStreakDays = 7
	}
	loc := timezone.Location()
	dayStart := time.Date(reportDate.In(loc).Year(), reportDate.In(loc).Month(), reportDate.In(loc).Day(), 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1)
	dateStr := dayStart.Format("2006-01-02")

	out := &service.WeComDailyReportData{
		ReportDate:        dateStr,
		PlanCounts:        make(map[string]int64),
		ExpiringDays:      expiringDays,
		UpgradeStreakDays: upgradeStreakDays,
	}

	// 1. Yesterday's aggregated production, tokens, requests, and errors.
	var m service.AccountLifecycleMetrics
	if err := r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(standard_cost), 0)::double precision,
			COALESCE(SUM(account_cost), 0)::double precision,
			COALESCE(SUM(user_cost), 0)::double precision,
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_creation_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(total_tokens), 0),
			COALESCE(SUM(success_requests), 0),
			COALESCE(SUM(error_total), 0),
			COALESCE(SUM(error_401), 0),
			COALESCE(SUM(error_403), 0),
			COALESCE(SUM(error_429), 0),
			COALESCE(SUM(error_503), 0),
			COALESCE(SUM(error_5xx), 0),
			COALESCE(SUM(error_other), 0)
		FROM account_lifecycle_daily_stats
		WHERE stat_date = $1::date
	`, dateStr).Scan(
		&m.StandardCost, &m.AccountCost, &m.UserCost,
		&m.InputTokens, &m.OutputTokens, &m.CacheCreationTokens, &m.CacheReadTokens, &m.TotalTokens,
		&m.SuccessRequests, &m.ErrorTotal,
		&m.Error401, &m.Error403, &m.Error429, &m.Error503, &m.Error5xx, &m.ErrorOther,
	); err != nil {
		return nil, fmt.Errorf("query yesterday daily stats: %w", err)
	}
	service.ComputeLifecycleDerivedMetrics(&m, 0, 0, 0, 0, nil)
	out.StandardCost = m.StandardCost
	out.AccountCost = m.AccountCost
	out.UserCost = m.UserCost
	out.InputTokens = m.InputTokens
	out.OutputTokens = m.OutputTokens
	out.CacheCreationTokens = m.CacheCreationTokens
	out.CacheReadTokens = m.CacheReadTokens
	out.TotalTokens = m.TotalTokens
	out.CacheHitRate = m.CacheHitRate
	out.SuccessRequests = m.SuccessRequests
	out.ErrorTotal = m.ErrorTotal
	out.Error401 = m.Error401
	out.Error403 = m.Error403
	out.Error429 = m.Error429
	out.Error503 = m.Error503
	out.Error5xx = m.Error5xx
	out.ErrorOther = m.ErrorOther
	out.Non429Errors = m.Non429Errors
	out.TotalAttempts = m.TotalAttempts
	out.EffectiveSuccessRate = m.EffectiveSuccessRate
	out.TotalSuccessRate = m.TotalSuccessRate

	// 1b. Today's real-time output (Asia/Shanghai 00:00 -> now), taking MAX with daily_stats rollup.
	nowLocal := time.Now().In(loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	todayEnd := todayStart.AddDate(0, 0, 1)
	out.TodayDate = todayStart.Format("2006-01-02")
	_ = r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(total_cost), 0)::double precision,
			COALESCE(SUM(actual_cost), 0)::double precision
		FROM usage_logs
		WHERE created_at >= $1 AND created_at < $2
	`, todayStart.UTC(), todayEnd.UTC()).Scan(&out.TodayStandardCost, &out.TodayUserCost)
	var todayRollupStd, todayRollupUser float64
	if r.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(standard_cost), 0)::double precision,
			COALESCE(SUM(user_cost), 0)::double precision
		FROM account_lifecycle_daily_stats
		WHERE stat_date = $1::date
	`, out.TodayDate).Scan(&todayRollupStd, &todayRollupUser) == nil {
		if todayRollupStd > out.TodayStandardCost {
			out.TodayStandardCost = todayRollupStd
		}
		if todayRollupUser > out.TodayUserCost {
			out.TodayUserCost = todayRollupUser
		}
	}

	// 2. Top error reasons yesterday from ops_error_logs (sanitized executive content, zero emails).
	out.ExpiringPlanCounts = make(map[string]int64)
	if errRows, err := r.db.QueryContext(ctx, `
		SELECT
			COALESCE(upstream_status_code, status_code, 0) AS eff_code,
			COALESCE(NULLIF(BTRIM(upstream_error_message), ''), NULLIF(BTRIM(error_message), ''), '') AS raw_msg,
			COALESCE(provider_error_code, '') AS prov_code,
			COALESCE(error_type, '') AS err_type,
			COUNT(*) AS cnt
		FROM ops_error_logs
		WHERE created_at >= $1 AND created_at < $2
		  AND COALESCE(is_count_tokens, FALSE) = FALSE
		GROUP BY 1, 2, 3, 4
		ORDER BY cnt DESC
		LIMIT 40
	`, dayStart.UTC(), dayEnd.UTC()); err == nil {
		defer func() { _ = errRows.Close() }()
		type reasonKey struct {
			code    int
			summary string
		}
		merged := make(map[reasonKey]int64)
		var totalOpsErr int64
		for errRows.Next() {
			var code int
			var rawMsg, provCode, errType string
			var cnt int64
			if errRows.Scan(&code, &rawMsg, &provCode, &errType, &cnt) == nil && cnt > 0 {
				summary := service.SanitizeWeComErrorReason(code, rawMsg, provCode, errType)
				merged[reasonKey{code: code, summary: summary}] += cnt
				totalOpsErr += cnt
			}
		}
		denom := out.ErrorTotal
		if totalOpsErr > denom {
			denom = totalOpsErr
		}
		reasons := make([]service.WeComDailyReportErrorReason, 0, len(merged))
		for k, cnt := range merged {
			share := 0.0
			if denom > 0 {
				share = float64(cnt) * 100.0 / float64(denom)
			}
			reasons = append(reasons, service.WeComDailyReportErrorReason{
				StatusCode: k.code,
				Summary:    k.summary,
				Count:      cnt,
				SharePct:   share,
			})
		}
		sort.Slice(reasons, func(i, j int) bool {
			if reasons[i].Count != reasons[j].Count {
				return reasons[i].Count > reasons[j].Count
			}
			return reasons[i].StatusCode < reasons[j].StatusCode
		})
		if len(reasons) > 5 {
			reasons = reasons[:5]
		}
		out.TopErrorReasons = reasons
	}

	// 3. Current paid-active pool plan & IQ distribution.
	const paidActiveWhere = `(p.lifecycle_stage = 'active' AND p.account_type <> 'apikey' AND p.plan_type IN ('go','plus','team','pro100','pro200','pro500','enterprise','edu') AND COALESCE(a.status, p.snapshot_status) <> 'disabled' AND (a.expires_at IS NULL OR a.expires_at > NOW()))`
	if poolRows, err := r.db.QueryContext(ctx, `
		SELECT
			COALESCE(p.plan_type, ''),
			COALESCE(ms.monitor_status, 'unknown'),
			COUNT(*)
		FROM account_lifecycle_profiles p
		LEFT JOIN accounts a ON a.id = p.account_id
		LEFT JOIN account_monitor_account_state ms ON ms.account_id = p.account_id
		WHERE `+paidActiveWhere+`
		GROUP BY COALESCE(p.plan_type, ''), COALESCE(ms.monitor_status, 'unknown')
	`); err == nil {
		defer func() { _ = poolRows.Close() }()
		for poolRows.Next() {
			var plan, monStatus string
			var cnt int64
			if poolRows.Scan(&plan, &monStatus, &cnt) == nil {
				normPlan := service.NormalizeLifecyclePlan(plan)
				out.PaidActiveTotal += cnt
				out.PlanCounts[normPlan] += cnt
				isPro := normPlan == "pro100" || normPlan == "pro200" || normPlan == "pro500"
				isPlus := normPlan == "plus"
				if isPro {
					out.ProTotalCount += cnt
				} else if isPlus {
					out.PlusTotalCount += cnt
				}
				switch monStatus {
				case service.AccountMonitorStatusNormal:
					out.NormalCount += cnt
					if isPro {
						out.ProNormalCount += cnt
					} else if isPlus {
						out.PlusNormalCount += cnt
					}
				case service.AccountMonitorStatusMildDegraded:
					out.MildCount += cnt
					if isPro {
						out.ProDegradedCount += cnt
					} else if isPlus {
						out.PlusDegradedCount += cnt
					}
				case service.AccountMonitorStatusDegraded:
					out.DegradedCount += cnt
					if isPro {
						out.ProDegradedCount += cnt
					} else if isPlus {
						out.PlusDegradedCount += cnt
					}
				}
			}
		}
	}

	// 4. Yesterday's degradation & expiry changes.
	_ = r.db.QueryRowContext(ctx, `
		SELECT
			COUNT(DISTINCT CASE WHEN event_type = 'degradation_changed' AND COALESCE(metadata->>'to_status', '') IN ('mild_degraded', 'degraded') THEN account_id END),
			COUNT(DISTINCT CASE WHEN event_type = 'degradation_changed' AND COALESCE(metadata->>'to_status', '') = 'normal' THEN account_id END),
			COUNT(DISTINCT CASE WHEN (event_type = 'plan_changed' AND COALESCE(metadata->>'to_plan', '') = 'free') OR event_type = 'expired' THEN account_id END)
		FROM account_lifecycle_events
		WHERE occurred_at >= $1 AND occurred_at < $2
	`, dayStart.UTC(), dayEnd.UTC()).Scan(
		&out.YesterdayNewDegraded,
		&out.YesterdayRecovered,
		&out.YesterdayExpiredToFree,
	)

	// 5. Expiring soon paid-active accounts (within expiringDays).
	nowUTC := time.Now().UTC()
	expDeadline := nowUTC.AddDate(0, 0, expiringDays)
	if expRows, err := r.db.QueryContext(ctx, `
		WITH exp_cte AS (
			SELECT
				p.account_id,
				COALESCE(NULLIF(a.name, ''), p.account_name) AS account_name,
				p.plan_type,
				COALESCE(
					a.expires_at,
					CASE
						WHEN COALESCE(p.external_meta->>'subscription_expires_at', '') ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}'
						THEN (p.external_meta->>'subscription_expires_at')::timestamptz
						ELSE NULL
					END
				) AS effective_expires_at
			FROM account_lifecycle_profiles p
			LEFT JOIN accounts a ON a.id = p.account_id
			WHERE `+paidActiveWhere+`
		)
		SELECT account_id, account_name, plan_type, effective_expires_at
		FROM exp_cte
		WHERE effective_expires_at IS NOT NULL
		  AND effective_expires_at > $1
		  AND effective_expires_at <= $2
		ORDER BY effective_expires_at ASC, account_id ASC
	`, nowUTC, expDeadline); err == nil {
		defer func() { _ = expRows.Close() }()
		for expRows.Next() {
			var aid int64
			var name, plan string
			var expAt time.Time
			if expRows.Scan(&aid, &name, &plan, &expAt) == nil {
				out.ExpiringCount++
				out.ExpiringPlanCounts[service.NormalizeLifecyclePlan(plan)]++
				if len(out.ExpiringTop) < 5 {
					daysLeft := expAt.Sub(nowUTC).Hours() / 24.0
					out.ExpiringTop = append(out.ExpiringTop, service.WeComDailyReportAccountBrief{
						AccountID:   aid,
						AccountName: name,
						PlanType:    plan,
						Value:       daysLeft,
						Detail:      expAt.In(loc).Format("01-02"),
					})
				}
			}
		}
	}

	// 6. Upgrade candidates: paid-active Plus accounts continuously normal >= upgradeStreakDays.
	streakCutoff := nowUTC.AddDate(0, 0, -upgradeStreakDays)
	if upRows, err := r.db.QueryContext(ctx, `
		SELECT
			p.account_id,
			COALESCE(NULLIF(a.name, ''), p.account_name),
			p.plan_type,
			ms.streak_since
		FROM account_lifecycle_profiles p
		LEFT JOIN accounts a ON a.id = p.account_id
		JOIN account_monitor_account_state ms ON ms.account_id = p.account_id
		WHERE `+paidActiveWhere+`
		  AND p.plan_type = 'plus'
		  AND ms.monitor_status = 'normal'
		  AND ms.streak_since IS NOT NULL
		  AND ms.streak_since <= $1
		ORDER BY ms.streak_since ASC, p.account_id ASC
	`, streakCutoff); err == nil {
		defer func() { _ = upRows.Close() }()
		for upRows.Next() {
			var aid int64
			var name, plan string
			var streakSince time.Time
			if upRows.Scan(&aid, &name, &plan, &streakSince) == nil {
				out.UpgradeCount++
				if len(out.UpgradeTop) < 5 {
					days := int(nowUTC.Sub(streakSince).Hours() / 24.0)
					out.UpgradeTop = append(out.UpgradeTop, service.WeComDailyReportAccountBrief{
						AccountID:   aid,
						AccountName: name,
						PlanType:    plan,
						Value:       float64(days),
						Detail:      fmt.Sprintf("%d天", days),
					})
				}
			}
		}
	}

	return out, nil
}

func (r *accountLifecycleRepository) GetPanoramaData(ctx context.Context, days int) (*service.AccountLifecyclePanoramaData, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("db not initialized")
	}
	if days <= 0 || days > 90 {
		days = 30
	}
	now := time.Now().UTC()
	loc := timezone.Location()
	localNow := now.In(loc)
	endDay := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)
	startDay := endDay.AddDate(0, 0, -(days - 1))
	startDateStr := startDay.Format("2006-01-02")
	endDateStr := endDay.Format("2006-01-02")

	// 1. Load strictly paid active accounts (excludes free, API keys, disabled, expired, archived).
	const paidActiveWhere = `(p.lifecycle_stage = 'active' AND p.account_type <> 'apikey' AND p.plan_type IN ('go','plus','team','pro100','pro200','pro500','enterprise','edu') AND COALESCE(a.status, p.snapshot_status) <> 'disabled' AND (a.expires_at IS NULL OR a.expires_at > NOW()))`
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			p.account_id,
			COALESCE(NULLIF(a.name, ''), p.account_name),
			COALESCE(p.plan_type, ''),
			COALESCE(ms.region, ''),
			COALESCE(ms.monitor_status, 'unknown'),
			p.external_meta,
			COALESCE(cost_agg.std_cost, 0)::double precision
		FROM account_lifecycle_profiles p
		LEFT JOIN accounts a ON a.id = p.account_id
		LEFT JOIN account_monitor_account_state ms ON ms.account_id = p.account_id
		LEFT JOIN (
			SELECT account_id, SUM(standard_cost) AS std_cost
			FROM account_lifecycle_daily_stats
			WHERE stat_date >= $1::date AND stat_date <= $2::date
			GROUP BY account_id
		) cost_agg ON cost_agg.account_id = p.account_id
		WHERE `+paidActiveWhere+`
		ORDER BY p.account_id ASC
	`, startDateStr, endDateStr)
	if err != nil {
		return nil, fmt.Errorf("query paid accounts for panorama: %w", err)
	}
	defer func() { _ = rows.Close() }()

	accounts := make([]service.AccountLifecyclePanoramaAccount, 0, 128)
	missingSegIDs := make([]int64, 0, 16)
	idxByID := make(map[int64]int, 128)
	for rows.Next() {
		var (
			acct     service.AccountLifecyclePanoramaAccount
			extBytes []byte
		)
		if scanErr := rows.Scan(
			&acct.AccountID,
			&acct.AccountName,
			&acct.PlanType,
			&acct.Region,
			&acct.MonitorStatus,
			&extBytes,
			&acct.StandardCost,
		); scanErr != nil {
			return nil, fmt.Errorf("scan panorama account: %w", scanErr)
		}
		if len(extBytes) > 0 {
			var meta map[string]any
			if json.Unmarshal(extBytes, &meta) == nil {
				acct.Segments = parseDegradationTimelineFromMeta(meta)
			}
		}
		if len(acct.Segments) == 0 {
			missingSegIDs = append(missingSegIDs, acct.AccountID)
		}
		idxByID[acct.AccountID] = len(accounts)
		accounts = append(accounts, acct)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Fallback: synthesize timeline segments from account_monitor_runs for any paid account lacking persisted segments.
	if len(missingSegIDs) > 0 {
		for _, aid := range missingSegIDs {
			runRows, rErr := r.db.QueryContext(ctx, `
				SELECT round_result, created_at
				FROM account_monitor_runs
				WHERE account_id = $1 AND created_at >= $2
				ORDER BY created_at DESC
				LIMIT 120
			`, aid, startDay.UTC())
			if rErr != nil {
				continue
			}
			runs := make([]service.AccountMonitorRun, 0, 32)
			for runRows.Next() {
				var run service.AccountMonitorRun
				if runRows.Scan(&run.RoundResult, &run.CreatedAt) == nil {
					runs = append(runs, run)
				}
			}
			_ = runRows.Close()
			if segs := buildFallbackSegmentsFromRuns(runs); len(segs) > 0 {
				if idx, ok := idxByID[aid]; ok {
					accounts[idx].Segments = segs
				}
			}
		}
	}

	// 2. Load daily total standard cost across ALL paid-history OAuth accounts in the window
	// (including accounts that were paid earlier in the 30d window and later expired/archived,
	// so historical daily output does not artificially drop to $0 on earlier dates).
	const paidHistoryCostWhere = `(p.account_type <> 'apikey' AND (p.plan_type IN ('go','plus','team','pro100','pro200','pro500','enterprise','edu') OR p.lifecycle_stage = 'archived' OR COALESCE(jsonb_array_length(p.external_meta->'plan_history'), 0) > 1))`
	dailyCosts := make([]service.AccountLifecyclePanoramaDailyCost, 0, days)
	if costRows, cErr := r.db.QueryContext(ctx, `
		SELECT
			d.stat_date,
			COALESCE(SUM(d.standard_cost), 0)::double precision
		FROM account_lifecycle_daily_stats d
		JOIN account_lifecycle_profiles p ON p.account_id = d.account_id
		WHERE d.stat_date >= $1::date AND d.stat_date <= $2::date
		  AND `+paidHistoryCostWhere+`
		GROUP BY d.stat_date
		ORDER BY d.stat_date ASC
	`, startDateStr, endDateStr); cErr == nil {
		defer func() { _ = costRows.Close() }()
		for costRows.Next() {
			var dt time.Time
			var stdCost float64
			if costRows.Scan(&dt, &stdCost) == nil {
				ds := dt.Format("2006-01-02")
				dailyCosts = append(dailyCosts, service.AccountLifecyclePanoramaDailyCost{
					Date:         ds,
					Label:        ds[5:],
					StandardCost: stdCost,
				})
			}
		}
	}

	return service.BuildPanoramaData(accounts, dailyCosts, days, now), nil
}
