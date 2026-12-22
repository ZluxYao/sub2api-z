package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// sub2api-z: 原生账号智商监控与健康分组调度 PostgreSQL 仓储（全独立表，零修改官方表结构）。

type accountMonitorRepository struct {
	db *sql.DB
}

func NewAccountMonitorRepository(db *sql.DB) service.AccountMonitorRepository {
	return &accountMonitorRepository{db: db}
}

func (r *accountMonitorRepository) GetConfig(ctx context.Context, platform string) (*service.AccountMonitorConfig, error) {
	if strings.TrimSpace(platform) == "" {
		platform = service.MonitorPlatformOpenAI
	}
	var (
		cfg             service.AccountMonitorConfig
		mildGroupID     sql.NullInt64
		degradedGroupID sql.NullInt64
		defaultPolicyID sql.NullInt64
		normalPolicyID  sql.NullInt64
		mildPolicyID    sql.NullInt64
		degPolicyID     sql.NullInt64
		stopCodesBytes  []byte
	)
	err := r.db.QueryRowContext(ctx, `
		SELECT
			platform, dispatch_mode,
			mild_degraded_group_id, degraded_group_id,
			default_policy_id, status_policy_normal_id, status_policy_mild_id, status_policy_degraded_id,
			degrade_rounds, recover_rounds, mild_review_interval_minutes, degraded_cooldown_hours,
			streak_ignore_hours, upgrade_days, expiry_days,
			obs_503_enabled, obs_503_window_minutes, obs_503_threshold, obs_503_count_retry,
			stop_codes, min_normal_reserve, max_concurrent_probes, updated_at
		FROM account_monitor_config
		WHERE platform = $1
	`, platform).Scan(
		&cfg.Platform, &cfg.DispatchMode,
		&mildGroupID, &degradedGroupID,
		&defaultPolicyID, &normalPolicyID, &mildPolicyID, &degPolicyID,
		&cfg.DegradeRounds, &cfg.RecoverRounds, &cfg.MildReviewIntervalMinutes, &cfg.DegradedCooldownHours,
		&cfg.StreakIgnoreHours, &cfg.UpgradeDays, &cfg.ExpiryDays,
		&cfg.Obs503Enabled, &cfg.Obs503WindowMinutes, &cfg.Obs503Threshold, &cfg.Obs503CountRetry,
		&stopCodesBytes, &cfg.MinNormalReserve, &cfg.MaxConcurrentProbes, &cfg.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return &service.AccountMonitorConfig{
			Platform:                  platform,
			DispatchMode:              service.MonitorDispatchOff,
			DegradeRounds:             2,
			RecoverRounds:             1,
			MildReviewIntervalMinutes: 15,
			DegradedCooldownHours:     24,
			StreakIgnoreHours:         2,
			UpgradeDays:               9,
			ExpiryDays:                7,
			Obs503WindowMinutes:       10,
			Obs503Threshold:           5,
			Obs503CountRetry:          true,
			StopCodes:                 []int{},
			MaxConcurrentProbes:       3,
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get account monitor config: %w", err)
	}
	cfg.MildDegradedGroupID = monitorNullInt64Ptr(mildGroupID)
	cfg.DegradedGroupID = monitorNullInt64Ptr(degradedGroupID)
	cfg.DefaultPolicyID = monitorNullInt64Ptr(defaultPolicyID)
	cfg.StatusPolicyNormalID = monitorNullInt64Ptr(normalPolicyID)
	cfg.StatusPolicyMildID = monitorNullInt64Ptr(mildPolicyID)
	cfg.StatusPolicyDegradedID = monitorNullInt64Ptr(degPolicyID)
	if len(stopCodesBytes) > 0 {
		_ = json.Unmarshal(stopCodesBytes, &cfg.StopCodes)
	}
	if cfg.StopCodes == nil {
		cfg.StopCodes = []int{}
	}
	return &cfg, nil
}

func (r *accountMonitorRepository) SaveConfig(ctx context.Context, cfg *service.AccountMonitorConfig) (*service.AccountMonitorConfig, error) {
	if cfg == nil {
		return nil, fmt.Errorf("nil config")
	}
	if strings.TrimSpace(cfg.Platform) == "" {
		cfg.Platform = service.MonitorPlatformOpenAI
	}
	stopCodesJSON, _ := json.Marshal(cfg.StopCodes)
	if len(stopCodesJSON) == 0 || string(stopCodesJSON) == "null" {
		stopCodesJSON = []byte("[]")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO account_monitor_config (
			platform, dispatch_mode,
			mild_degraded_group_id, degraded_group_id,
			default_policy_id, status_policy_normal_id, status_policy_mild_id, status_policy_degraded_id,
			degrade_rounds, recover_rounds, mild_review_interval_minutes, degraded_cooldown_hours,
			streak_ignore_hours, upgrade_days, expiry_days,
			obs_503_enabled, obs_503_window_minutes, obs_503_threshold, obs_503_count_retry,
			stop_codes, min_normal_reserve, max_concurrent_probes, updated_at
		) VALUES (
			$1, $2,
			$3, $4,
			$5, $6, $7, $8,
			$9, $10, $11, $12,
			$13, $14, $15,
			$16, $17, $18, $19,
			$20::jsonb, $21, $22, NOW()
		)
		ON CONFLICT (platform) DO UPDATE SET
			dispatch_mode = EXCLUDED.dispatch_mode,
			mild_degraded_group_id = EXCLUDED.mild_degraded_group_id,
			degraded_group_id = EXCLUDED.degraded_group_id,
			default_policy_id = EXCLUDED.default_policy_id,
			status_policy_normal_id = EXCLUDED.status_policy_normal_id,
			status_policy_mild_id = EXCLUDED.status_policy_mild_id,
			status_policy_degraded_id = EXCLUDED.status_policy_degraded_id,
			degrade_rounds = EXCLUDED.degrade_rounds,
			recover_rounds = EXCLUDED.recover_rounds,
			mild_review_interval_minutes = EXCLUDED.mild_review_interval_minutes,
			degraded_cooldown_hours = EXCLUDED.degraded_cooldown_hours,
			streak_ignore_hours = EXCLUDED.streak_ignore_hours,
			upgrade_days = EXCLUDED.upgrade_days,
			expiry_days = EXCLUDED.expiry_days,
			obs_503_enabled = EXCLUDED.obs_503_enabled,
			obs_503_window_minutes = EXCLUDED.obs_503_window_minutes,
			obs_503_threshold = EXCLUDED.obs_503_threshold,
			obs_503_count_retry = EXCLUDED.obs_503_count_retry,
			stop_codes = EXCLUDED.stop_codes,
			min_normal_reserve = EXCLUDED.min_normal_reserve,
			max_concurrent_probes = EXCLUDED.max_concurrent_probes,
			updated_at = NOW()
	`,
		cfg.Platform, cfg.DispatchMode,
		cfg.MildDegradedGroupID, cfg.DegradedGroupID,
		cfg.DefaultPolicyID, cfg.StatusPolicyNormalID, cfg.StatusPolicyMildID, cfg.StatusPolicyDegradedID,
		cfg.DegradeRounds, cfg.RecoverRounds, cfg.MildReviewIntervalMinutes, cfg.DegradedCooldownHours,
		cfg.StreakIgnoreHours, cfg.UpgradeDays, cfg.ExpiryDays,
		cfg.Obs503Enabled, cfg.Obs503WindowMinutes, cfg.Obs503Threshold, cfg.Obs503CountRetry,
		string(stopCodesJSON), cfg.MinNormalReserve, cfg.MaxConcurrentProbes,
	)
	if err != nil {
		return nil, fmt.Errorf("save account monitor config: %w", err)
	}
	return r.GetConfig(ctx, cfg.Platform)
}

func (r *accountMonitorRepository) ListQuestions(ctx context.Context) ([]service.AccountMonitorQuestion, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, prompt, expected_answer, match_mode, role, enabled, sort_order, created_at, updated_at
		FROM account_monitor_questions
		ORDER BY sort_order ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.AccountMonitorQuestion, 0)
	for rows.Next() {
		var q service.AccountMonitorQuestion
		if err := rows.Scan(&q.ID, &q.Name, &q.Prompt, &q.ExpectedAnswer, &q.MatchMode, &q.Role, &q.Enabled, &q.SortOrder, &q.CreatedAt, &q.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func (r *accountMonitorRepository) CreateQuestion(ctx context.Context, q *service.AccountMonitorQuestion) (*service.AccountMonitorQuestion, error) {
	if q.SortOrder <= 0 {
		var maxOrder int
		_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(sort_order), 0) FROM account_monitor_questions`).Scan(&maxOrder)
		q.SortOrder = maxOrder + 1
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO account_monitor_questions (name, prompt, expected_answer, match_mode, role, enabled, sort_order, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())
		RETURNING id, created_at, updated_at
	`, q.Name, q.Prompt, q.ExpectedAnswer, q.MatchMode, q.Role, q.Enabled, q.SortOrder).Scan(&q.ID, &q.CreatedAt, &q.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return q, nil
}

func (r *accountMonitorRepository) UpdateQuestion(ctx context.Context, q *service.AccountMonitorQuestion) (*service.AccountMonitorQuestion, error) {
	res, err := r.db.ExecContext(ctx, `
		UPDATE account_monitor_questions
		SET name = $2, prompt = $3, expected_answer = $4, match_mode = $5, role = $6, enabled = $7, sort_order = $8, updated_at = NOW()
		WHERE id = $1
	`, q.ID, q.Name, q.Prompt, q.ExpectedAnswer, q.MatchMode, q.Role, q.Enabled, q.SortOrder)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	q.UpdatedAt = time.Now().UTC()
	return q, nil
}

func (r *accountMonitorRepository) DeleteQuestion(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM account_monitor_questions WHERE id = $1`, id)
	return err
}

func (r *accountMonitorRepository) ReorderQuestions(ctx context.Context, orderedIDs []int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for idx, id := range orderedIDs {
		if _, err := tx.ExecContext(ctx, `UPDATE account_monitor_questions SET sort_order = $2, updated_at = NOW() WHERE id = $1`, id, idx+1); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *accountMonitorRepository) ListPolicies(ctx context.Context) ([]service.AccountMonitorPolicy, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, model, reasoning_effort, timeout_seconds, schedule_enabled, interval_minutes, jitter_percent, question_ids, is_default, created_at, updated_at
		FROM account_monitor_policies
		ORDER BY is_default DESC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.AccountMonitorPolicy, 0)
	for rows.Next() {
		var p service.AccountMonitorPolicy
		var qBytes []byte
		if err := rows.Scan(&p.ID, &p.Name, &p.Model, &p.ReasoningEffort, &p.TimeoutSeconds, &p.ScheduleEnabled, &p.IntervalMinutes, &p.JitterPercent, &qBytes, &p.IsDefault, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		if len(qBytes) > 0 {
			_ = json.Unmarshal(qBytes, &p.QuestionIDs)
		}
		if p.QuestionIDs == nil {
			p.QuestionIDs = []int64{}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *accountMonitorRepository) CreatePolicy(ctx context.Context, p *service.AccountMonitorPolicy) (*service.AccountMonitorPolicy, error) {
	qJSON, _ := json.Marshal(p.QuestionIDs)
	if len(qJSON) == 0 || string(qJSON) == "null" {
		qJSON = []byte("[]")
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO account_monitor_policies (name, model, reasoning_effort, timeout_seconds, schedule_enabled, interval_minutes, jitter_percent, question_ids, is_default, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, NOW(), NOW())
		RETURNING id, created_at, updated_at
	`, p.Name, p.Model, p.ReasoningEffort, p.TimeoutSeconds, p.ScheduleEnabled, p.IntervalMinutes, p.JitterPercent, string(qJSON), p.IsDefault).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (r *accountMonitorRepository) UpdatePolicy(ctx context.Context, p *service.AccountMonitorPolicy) (*service.AccountMonitorPolicy, error) {
	qJSON, _ := json.Marshal(p.QuestionIDs)
	if len(qJSON) == 0 || string(qJSON) == "null" {
		qJSON = []byte("[]")
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE account_monitor_policies
		SET name = $2, model = $3, reasoning_effort = $4, timeout_seconds = $5, schedule_enabled = $6,
		    interval_minutes = $7, jitter_percent = $8, question_ids = $9::jsonb, is_default = $10, updated_at = NOW()
		WHERE id = $1
	`, p.ID, p.Name, p.Model, p.ReasoningEffort, p.TimeoutSeconds, p.ScheduleEnabled, p.IntervalMinutes, p.JitterPercent, string(qJSON), p.IsDefault)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	p.UpdatedAt = time.Now().UTC()
	return p, nil
}

func (r *accountMonitorRepository) DeletePolicy(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.ExecContext(ctx, `UPDATE account_monitor_account_state SET policy_id = NULL, updated_at = NOW() WHERE policy_id = $1`, id)
	_, _ = tx.ExecContext(ctx, `UPDATE account_monitor_config SET default_policy_id = NULL WHERE default_policy_id = $1`, id)
	_, _ = tx.ExecContext(ctx, `UPDATE account_monitor_config SET status_policy_normal_id = NULL WHERE status_policy_normal_id = $1`, id)
	_, _ = tx.ExecContext(ctx, `UPDATE account_monitor_config SET status_policy_mild_id = NULL WHERE status_policy_mild_id = $1`, id)
	_, _ = tx.ExecContext(ctx, `UPDATE account_monitor_config SET status_policy_degraded_id = NULL WHERE status_policy_degraded_id = $1`, id)
	if _, err := tx.ExecContext(ctx, `DELETE FROM account_monitor_policies WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *accountMonitorRepository) ListAccountStates(ctx context.Context) (map[int64]service.AccountMonitorAccountState, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			account_id, healthy_group_ids, policy_id, policy_disabled, auto_dispatch_enabled,
			monitor_status, consecutive_fail_rounds, consecutive_pass_rounds, consecutive_503_rounds,
			cooldown_until, next_check_at, last_checked_at, last_round_result, streak_since,
			region, renewal_off, stop_code, stop_reason, stopped_at, updated_at
		FROM account_monitor_account_state
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[int64]service.AccountMonitorAccountState)
	for rows.Next() {
		st, err := scanMonitorAccountState(rows)
		if err != nil {
			return nil, err
		}
		out[st.AccountID] = st
	}
	return out, rows.Err()
}

func (r *accountMonitorRepository) GetAccountState(ctx context.Context, accountID int64) (*service.AccountMonitorAccountState, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT
			account_id, healthy_group_ids, policy_id, policy_disabled, auto_dispatch_enabled,
			monitor_status, consecutive_fail_rounds, consecutive_pass_rounds, consecutive_503_rounds,
			cooldown_until, next_check_at, last_checked_at, last_round_result, streak_since,
			region, renewal_off, stop_code, stop_reason, stopped_at, updated_at
		FROM account_monitor_account_state
		WHERE account_id = $1
	`, accountID)
	st, err := scanMonitorAccountState(row)
	if errors.Is(err, sql.ErrNoRows) {
		return &service.AccountMonitorAccountState{
			AccountID:           accountID,
			HealthyGroupIDs:     []int64{},
			AutoDispatchEnabled: true,
			MonitorStatus:       service.AccountMonitorStatusUnknown,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

func (r *accountMonitorRepository) UpsertAccountState(ctx context.Context, st *service.AccountMonitorAccountState) error {
	if st == nil || st.AccountID <= 0 {
		return nil
	}
	healthyJSON, _ := json.Marshal(st.HealthyGroupIDs)
	if len(healthyJSON) == 0 || string(healthyJSON) == "null" {
		healthyJSON = []byte("[]")
	}
	if st.MonitorStatus == "" {
		st.MonitorStatus = service.AccountMonitorStatusUnknown
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO account_monitor_account_state (
			account_id, healthy_group_ids, policy_id, policy_disabled, auto_dispatch_enabled,
			monitor_status, consecutive_fail_rounds, consecutive_pass_rounds, consecutive_503_rounds,
			cooldown_until, next_check_at, last_checked_at, last_round_result, streak_since,
			region, renewal_off, stop_code, stop_reason, stopped_at, updated_at
		) VALUES (
			$1, $2::jsonb, $3, $4, $5,
			$6, $7, $8, $9,
			$10, $11, $12, $13, $14,
			$15, $16, $17, $18, $19, NOW()
		)
		ON CONFLICT (account_id) DO UPDATE SET
			healthy_group_ids = EXCLUDED.healthy_group_ids,
			policy_id = EXCLUDED.policy_id,
			policy_disabled = EXCLUDED.policy_disabled,
			auto_dispatch_enabled = EXCLUDED.auto_dispatch_enabled,
			monitor_status = EXCLUDED.monitor_status,
			consecutive_fail_rounds = EXCLUDED.consecutive_fail_rounds,
			consecutive_pass_rounds = EXCLUDED.consecutive_pass_rounds,
			consecutive_503_rounds = EXCLUDED.consecutive_503_rounds,
			cooldown_until = EXCLUDED.cooldown_until,
			next_check_at = EXCLUDED.next_check_at,
			last_checked_at = EXCLUDED.last_checked_at,
			last_round_result = EXCLUDED.last_round_result,
			streak_since = EXCLUDED.streak_since,
			region = EXCLUDED.region,
			renewal_off = EXCLUDED.renewal_off,
			stop_code = EXCLUDED.stop_code,
			stop_reason = EXCLUDED.stop_reason,
			stopped_at = EXCLUDED.stopped_at,
			updated_at = NOW()
	`,
		st.AccountID, string(healthyJSON), st.PolicyID, st.PolicyDisabled, st.AutoDispatchEnabled,
		st.MonitorStatus, st.ConsecutiveFailRounds, st.ConsecutivePassRounds, st.Consecutive503Rounds,
		st.CooldownUntil, st.NextCheckAt, st.LastCheckedAt, st.LastRoundResult, st.StreakSince,
		st.Region, st.RenewalOff, st.StopCode, st.StopReason, st.StoppedAt,
	)
	return err
}

func (r *accountMonitorRepository) InsertRun(ctx context.Context, run *service.AccountMonitorRun) error {
	if run == nil {
		return nil
	}
	qrJSON, _ := json.Marshal(run.QuestionResults)
	if len(qrJSON) == 0 || string(qrJSON) == "null" {
		qrJSON = []byte("[]")
	}
	createdAt := run.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	return r.db.QueryRowContext(ctx, `
		INSERT INTO account_monitor_runs (
			account_id, policy_id, trigger_source, model, round_result, duration_ms, http_status, error_message, question_results, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10)
		RETURNING id, created_at
	`, run.AccountID, run.PolicyID, run.TriggerSource, run.Model, run.RoundResult, run.DurationMs, run.HTTPStatus, run.ErrorMessage, string(qrJSON), createdAt).Scan(&run.ID, &run.CreatedAt)
}

func (r *accountMonitorRepository) ListRecentRunsByAccounts(ctx context.Context, accountIDs []int64, perAccountLimit int) (map[int64][]service.AccountMonitorRun, error) {
	out := make(map[int64][]service.AccountMonitorRun, len(accountIDs))
	if len(accountIDs) == 0 {
		return out, nil
	}
	if perAccountLimit <= 0 || perAccountLimit > 50 {
		perAccountLimit = 20
	}
	rows, err := r.db.QueryContext(ctx, `
		WITH ranked AS (
			SELECT
				id, account_id, policy_id, trigger_source, model, round_result, duration_ms, http_status, error_message, question_results, created_at,
				ROW_NUMBER() OVER (PARTITION BY account_id ORDER BY created_at DESC, id DESC) AS rn
			FROM account_monitor_runs
			WHERE account_id = ANY($1)
		)
		SELECT id, account_id, policy_id, trigger_source, model, round_result, duration_ms, http_status, error_message, question_results, created_at
		FROM ranked
		WHERE rn <= $2
		ORDER BY account_id ASC, created_at DESC, id DESC
	`, pq.Array(accountIDs), perAccountLimit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		run, err := scanMonitorRun(rows)
		if err != nil {
			return nil, err
		}
		out[run.AccountID] = append(out[run.AccountID], run)
	}
	return out, rows.Err()
}

func (r *accountMonitorRepository) ListRunsForAccount(ctx context.Context, accountID int64, limit int) ([]service.AccountMonitorRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, account_id, policy_id, trigger_source, model, round_result, duration_ms, http_status, error_message, question_results, created_at
		FROM account_monitor_runs
		WHERE account_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2
	`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.AccountMonitorRun, 0, limit)
	for rows.Next() {
		run, err := scanMonitorRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func (r *accountMonitorRepository) InsertDispatchLog(ctx context.Context, entry *service.AccountMonitorDispatchLog) error {
	if entry == nil {
		return nil
	}
	fromJSON, _ := json.Marshal(entry.FromGroupIDs)
	toJSON, _ := json.Marshal(entry.ToGroupIDs)
	if len(fromJSON) == 0 || string(fromJSON) == "null" {
		fromJSON = []byte("[]")
	}
	if len(toJSON) == 0 || string(toJSON) == "null" {
		toJSON = []byte("[]")
	}
	createdAt := entry.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	return r.db.QueryRowContext(ctx, `
		INSERT INTO account_monitor_dispatch_logs (
			account_id, action, dry_run, from_status, to_status, from_group_ids, to_group_ids, reason, created_at
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9)
		RETURNING id, created_at
	`, entry.AccountID, entry.Action, entry.DryRun, entry.FromStatus, entry.ToStatus, string(fromJSON), string(toJSON), entry.Reason, createdAt).Scan(&entry.ID, &entry.CreatedAt)
}

func (r *accountMonitorRepository) ListDispatchLogs(ctx context.Context, accountID int64, limit int) ([]service.AccountMonitorDispatchLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args := []any{}
	where := ""
	if accountID > 0 {
		args = append(args, accountID)
		where = "WHERE l.account_id = $1"
	}
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT l.id, l.account_id, COALESCE(a.name, ''), l.action, l.dry_run, l.from_status, l.to_status, l.from_group_ids, l.to_group_ids, l.reason, l.created_at
		FROM account_monitor_dispatch_logs l
		LEFT JOIN accounts a ON a.id = l.account_id
		%s
		ORDER BY l.created_at DESC, l.id DESC
		LIMIT $%d
	`, where, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.AccountMonitorDispatchLog, 0, limit)
	for rows.Next() {
		var item service.AccountMonitorDispatchLog
		var fromBytes, toBytes []byte
		if err := rows.Scan(&item.ID, &item.AccountID, &item.AccountName, &item.Action, &item.DryRun, &item.FromStatus, &item.ToStatus, &fromBytes, &toBytes, &item.Reason, &item.CreatedAt); err != nil {
			return nil, err
		}
		if len(fromBytes) > 0 {
			_ = json.Unmarshal(fromBytes, &item.FromGroupIDs)
		}
		if len(toBytes) > 0 {
			_ = json.Unmarshal(toBytes, &item.ToGroupIDs)
		}
		if item.FromGroupIDs == nil {
			item.FromGroupIDs = []int64{}
		}
		if item.ToGroupIDs == nil {
			item.ToGroupIDs = []int64{}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *accountMonitorRepository) ListMonitorableAccounts(ctx context.Context, platform string) ([]service.MonitorLiveAccount, error) {
	if strings.TrimSpace(platform) == "" {
		platform = service.MonitorPlatformOpenAI
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			a.id,
			COALESCE(a.name, ''),
			COALESCE(a.platform, ''),
			COALESCE(a.type, ''),
			COALESCE(a.status, ''),
			COALESCE(a.schedulable, FALSE),
			COALESCE(a.error_message, ''),
			a.extra,
			COALESCE(pr.name, ''),
			a.expires_at,
			a.last_used_at,
			COALESCE((
				SELECT jsonb_agg(jsonb_build_object('id', g.id, 'name', g.name) ORDER BY g.id)
				FROM account_groups ag
				JOIN groups g ON g.id = ag.group_id
				WHERE ag.account_id = a.id
			), '[]'::jsonb) AS groups_json
		FROM accounts a
		LEFT JOIN proxies pr ON pr.id = a.proxy_id
		WHERE a.deleted_at IS NULL
		  AND a.platform = $1
		  AND a.parent_account_id IS NULL
		  AND a.type IN ('oauth', 'setup-token', 'apikey')
		ORDER BY CASE WHEN a.type = 'apikey' THEN 1 ELSE 0 END ASC, a.id DESC
	`, platform)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.MonitorLiveAccount, 0)
	for rows.Next() {
		var (
			item       service.MonitorLiveAccount
			extraBytes []byte
			expiresAt  sql.NullTime
			lastUsedAt sql.NullTime
			groupsRaw  []byte
		)
		if err := rows.Scan(
			&item.ID, &item.Name, &item.Platform, &item.Type, &item.Status, &item.Schedulable,
			&item.ErrorMessage, &extraBytes, &item.ProxyName, &expiresAt, &lastUsedAt, &groupsRaw,
		); err != nil {
			return nil, err
		}
		if len(extraBytes) > 0 {
			var extra map[string]any
			if json.Unmarshal(extraBytes, &extra) == nil {
				item.PlanType = service.ExtractAccountLifecyclePlan(&service.Account{Type: item.Type, Extra: extra})
			}
		}
		if expiresAt.Valid {
			t := expiresAt.Time
			item.ExpiresAt = &t
		}
		if lastUsedAt.Valid {
			t := lastUsedAt.Time
			item.LastUsedAt = &t
		}
		if len(groupsRaw) > 0 {
			_ = json.Unmarshal(groupsRaw, &item.Groups)
		}
		if item.Groups == nil {
			item.Groups = []service.AccountLifecycleGroupSnapshot{}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *accountMonitorRepository) ListPlatformGroups(ctx context.Context, platform string) ([]service.AccountMonitorGroupOption, error) {
	if strings.TrimSpace(platform) == "" {
		platform = service.MonitorPlatformOpenAI
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, name, platform, status
		FROM groups
		WHERE deleted_at IS NULL AND platform = $1
		ORDER BY sort_order ASC, id ASC
	`, platform)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.AccountMonitorGroupOption, 0)
	for rows.Next() {
		var g service.AccountMonitorGroupOption
		if err := rows.Scan(&g.ID, &g.Name, &g.Platform, &g.Status); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *accountMonitorRepository) CountRecent503ByAccount(ctx context.Context, since time.Time) (map[int64]int64, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT account_id, COUNT(*)
		FROM ops_error_logs
		WHERE account_id IS NOT NULL
		  AND created_at >= $1
		  AND `+accountUpstreamErrorPredicate+`
		  AND COALESCE(NULLIF(upstream_status_code, 0), status_code) IN (503, 529)
		GROUP BY account_id
	`, since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[int64]int64)
	for rows.Next() {
		var id, cnt int64
		if err := rows.Scan(&id, &cnt); err != nil {
			return nil, err
		}
		out[id] = cnt
	}
	return out, rows.Err()
}

type monitorRowScanner interface {
	Scan(dest ...any) error
}

func scanMonitorAccountState(s monitorRowScanner) (service.AccountMonitorAccountState, error) {
	var (
		st           service.AccountMonitorAccountState
		healthyBytes []byte
		policyID     sql.NullInt64
		cooldownAt   sql.NullTime
		nextCheckAt  sql.NullTime
		lastCheckAt  sql.NullTime
		streakSince  sql.NullTime
		stoppedAt    sql.NullTime
	)
	err := s.Scan(
		&st.AccountID, &healthyBytes, &policyID, &st.PolicyDisabled, &st.AutoDispatchEnabled,
		&st.MonitorStatus, &st.ConsecutiveFailRounds, &st.ConsecutivePassRounds, &st.Consecutive503Rounds,
		&cooldownAt, &nextCheckAt, &lastCheckAt, &st.LastRoundResult, &streakSince,
		&st.Region, &st.RenewalOff, &st.StopCode, &st.StopReason, &stoppedAt, &st.UpdatedAt,
	)
	if err != nil {
		return st, err
	}
	if len(healthyBytes) > 0 {
		_ = json.Unmarshal(healthyBytes, &st.HealthyGroupIDs)
	}
	if st.HealthyGroupIDs == nil {
		st.HealthyGroupIDs = []int64{}
	}
	st.PolicyID = monitorNullInt64Ptr(policyID)
	st.CooldownUntil = monitorNullTimePtr(cooldownAt)
	st.NextCheckAt = monitorNullTimePtr(nextCheckAt)
	st.LastCheckedAt = monitorNullTimePtr(lastCheckAt)
	st.StreakSince = monitorNullTimePtr(streakSince)
	st.StoppedAt = monitorNullTimePtr(stoppedAt)
	return st, nil
}

func scanMonitorRun(s monitorRowScanner) (service.AccountMonitorRun, error) {
	var (
		run      service.AccountMonitorRun
		policyID sql.NullInt64
		qrBytes  []byte
	)
	err := s.Scan(
		&run.ID, &run.AccountID, &policyID, &run.TriggerSource, &run.Model,
		&run.RoundResult, &run.DurationMs, &run.HTTPStatus, &run.ErrorMessage, &qrBytes, &run.CreatedAt,
	)
	if err != nil {
		return run, err
	}
	run.PolicyID = monitorNullInt64Ptr(policyID)
	if len(qrBytes) > 0 {
		_ = json.Unmarshal(qrBytes, &run.QuestionResults)
	}
	if run.QuestionResults == nil {
		run.QuestionResults = []service.AccountMonitorQuestionResult{}
	}
	return run, nil
}

func monitorNullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	x := v.Int64
	return &x
}

func monitorNullTimePtr(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

func (r *accountMonitorRepository) LoadBuiltinConfigEncrypted(ctx context.Context, pluginKey string) (string, bool, error) {
	if r == nil || r.db == nil {
		return "", false, nil
	}
	var raw string
	err := r.db.QueryRowContext(ctx, `SELECT config_encrypted FROM account_monitor_builtin_config WHERE plugin_key = $1`, pluginKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return raw, true, nil
}

func (r *accountMonitorRepository) SaveBuiltinConfigEncrypted(ctx context.Context, pluginKey, ciphertext string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO account_monitor_builtin_config (plugin_key, config_encrypted, updated_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (plugin_key) DO UPDATE
		SET config_encrypted = EXCLUDED.config_encrypted,
		    updated_at = NOW()
	`, pluginKey, ciphertext)
	return err
}
