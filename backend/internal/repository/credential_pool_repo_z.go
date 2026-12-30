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
)

// sub2api-z: 凭据管理与候补号池 PostgreSQL 仓储。

type credentialPoolRepository struct {
	db *sql.DB
}

func NewCredentialPoolRepository(db *sql.DB) service.CredentialPoolRepository {
	return &credentialPoolRepository{db: db}
}

func (r *credentialPoolRepository) GetSettings(ctx context.Context) (*service.CredentialPoolSettings, error) {
	def := service.DefaultCredentialPoolSettings()
	if r == nil || r.db == nil {
		return def, nil
	}
	var targetRaw []byte
	var updatedAt time.Time
	s := &service.CredentialPoolSettings{}
	err := r.db.QueryRowContext(ctx, `
		SELECT
			enabled, target_group_ids, min_online_count,
			kick_on_dead, kick_on_degraded, kick_on_quota_exhausted,
			kick_action, kick_target_group_id, verify_before_online,
			login_engine, session_studio_url, session_studio_headers_enc,
			proxy_mode, fixed_proxy_id, require_proxy,
			max_replenish_per_hour, max_consecutive_failures,
			default_concurrency, default_priority, check_interval_seconds,
			worker_concurrency, consecutive_failures, auto_paused_reason, updated_at
		FROM credential_pool_settings
		WHERE id = 1
	`).Scan(
		&s.Enabled, &targetRaw, &s.MinOnlineCount,
		&s.KickOnDead, &s.KickOnDegraded, &s.KickOnQuotaExhausted,
		&s.KickAction, &s.KickTargetGroupID, &s.VerifyBeforeOnline,
		&s.LoginEngine, &s.SessionStudioURL, &s.SessionStudioHeadersEnc,
		&s.ProxyMode, &s.FixedProxyID, &s.RequireProxy,
		&s.MaxReplenishPerHour, &s.MaxConsecutiveFailures,
		&s.DefaultConcurrency, &s.DefaultPriority, &s.CheckIntervalSeconds,
		&s.WorkerConcurrency, &s.ConsecutiveFailures, &s.AutoPausedReason, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get credential pool settings: %w", err)
	}
	_ = json.Unmarshal(targetRaw, &s.TargetGroupIDs)
	if s.TargetGroupIDs == nil {
		s.TargetGroupIDs = []int64{}
	}
	s.HasSessionStudioHeaders = s.SessionStudioHeadersEnc != ""
	s.UpdatedAt = &updatedAt
	return s, nil
}

func (r *credentialPoolRepository) SaveSettings(ctx context.Context, s *service.CredentialPoolSettings) (*service.CredentialPoolSettings, error) {
	if r == nil || r.db == nil {
		return s, nil
	}
	targetJSON, _ := json.Marshal(s.TargetGroupIDs)
	if len(targetJSON) == 0 || string(targetJSON) == "null" {
		targetJSON = []byte("[]")
	}
	var updatedAt time.Time
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO credential_pool_settings (
			id, enabled, target_group_ids, min_online_count,
			kick_on_dead, kick_on_degraded, kick_on_quota_exhausted,
			kick_action, kick_target_group_id, verify_before_online,
			login_engine, session_studio_url, session_studio_headers_enc,
			proxy_mode, fixed_proxy_id, require_proxy,
			max_replenish_per_hour, max_consecutive_failures,
			default_concurrency, default_priority, check_interval_seconds,
			worker_concurrency, consecutive_failures, auto_paused_reason, updated_at
		) VALUES (
			1, $1, $2::jsonb, $3,
			$4, $5, $6,
			$7, $8, $9,
			$10, $11, $12,
			$13, $14, $15,
			$16, $17,
			$18, $19, $20,
			$21, $22, $23, NOW()
		)
		ON CONFLICT (id) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			target_group_ids = EXCLUDED.target_group_ids,
			min_online_count = EXCLUDED.min_online_count,
			kick_on_dead = EXCLUDED.kick_on_dead,
			kick_on_degraded = EXCLUDED.kick_on_degraded,
			kick_on_quota_exhausted = EXCLUDED.kick_on_quota_exhausted,
			kick_action = EXCLUDED.kick_action,
			kick_target_group_id = EXCLUDED.kick_target_group_id,
			verify_before_online = EXCLUDED.verify_before_online,
			login_engine = EXCLUDED.login_engine,
			session_studio_url = EXCLUDED.session_studio_url,
			session_studio_headers_enc = EXCLUDED.session_studio_headers_enc,
			proxy_mode = EXCLUDED.proxy_mode,
			fixed_proxy_id = EXCLUDED.fixed_proxy_id,
			require_proxy = EXCLUDED.require_proxy,
			max_replenish_per_hour = EXCLUDED.max_replenish_per_hour,
			max_consecutive_failures = EXCLUDED.max_consecutive_failures,
			default_concurrency = EXCLUDED.default_concurrency,
			default_priority = EXCLUDED.default_priority,
			check_interval_seconds = EXCLUDED.check_interval_seconds,
			worker_concurrency = EXCLUDED.worker_concurrency,
			consecutive_failures = EXCLUDED.consecutive_failures,
			auto_paused_reason = EXCLUDED.auto_paused_reason,
			updated_at = NOW()
		RETURNING updated_at
	`,
		s.Enabled, string(targetJSON), s.MinOnlineCount,
		s.KickOnDead, s.KickOnDegraded, s.KickOnQuotaExhausted,
		s.KickAction, s.KickTargetGroupID, s.VerifyBeforeOnline,
		s.LoginEngine, s.SessionStudioURL, s.SessionStudioHeadersEnc,
		s.ProxyMode, s.FixedProxyID, s.RequireProxy,
		s.MaxReplenishPerHour, s.MaxConsecutiveFailures,
		s.DefaultConcurrency, s.DefaultPriority, s.CheckIntervalSeconds,
		s.WorkerConcurrency, s.ConsecutiveFailures, s.AutoPausedReason,
	).Scan(&updatedAt)
	if err != nil {
		return nil, fmt.Errorf("save credential pool settings: %w", err)
	}
	s.UpdatedAt = &updatedAt
	s.HasSessionStudioHeaders = s.SessionStudioHeadersEnc != ""
	return s, nil
}

func (r *credentialPoolRepository) UpdateRuntimeGuardState(ctx context.Context, consecutiveFailures int, autoPausedReason string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE credential_pool_settings
		SET consecutive_failures = $1, auto_paused_reason = $2, updated_at = NOW()
		WHERE id = 1
	`, consecutiveFailures, autoPausedReason)
	return err
}

func scanCredentialItem(scanner interface{ Scan(dest ...any) error }) (service.CredentialPoolItem, error) {
	var it service.CredentialPoolItem
	var promotedAt, kickedAt sql.NullTime
	err := scanner.Scan(
		&it.ID, &it.Email, &it.Label, &it.PlanHint, &it.SourceKind,
		&it.PasswordEnc, &it.TOTPSecretEnc, &it.BoundAccountID, &it.ProxyID,
		&it.Status, &it.SortOrder, &it.FailCount, &it.LastError, &it.KickedReason,
		&promotedAt, &kickedAt, &it.CreatedAt, &it.UpdatedAt,
	)
	if err != nil {
		return it, err
	}
	it.HasPassword = it.PasswordEnc != ""
	it.HasTOTP = it.TOTPSecretEnc != ""
	if promotedAt.Valid {
		t := promotedAt.Time
		it.PromotedAt = &t
	}
	if kickedAt.Valid {
		t := kickedAt.Time
		it.KickedAt = &t
	}
	return it, nil
}

const credentialItemColumns = `
	id, email, label, plan_hint, source_kind,
	password_enc, totp_secret_enc, bound_account_id, proxy_id,
	status, sort_order, fail_count, last_error, kicked_reason,
	promoted_at, kicked_at, created_at, updated_at
`

func (r *credentialPoolRepository) ListItems(ctx context.Context, status, search string, limit int) ([]service.CredentialPoolItem, error) {
	if r == nil || r.db == nil {
		return []service.CredentialPoolItem{}, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	conds := []string{"1=1"}
	args := []any{}
	idx := 1
	if st := strings.TrimSpace(status); st != "" && st != "all" {
		conds = append(conds, fmt.Sprintf("status = $%d", idx))
		args = append(args, st)
		idx++
	}
	if q := strings.TrimSpace(search); q != "" {
		conds = append(conds, fmt.Sprintf("(LOWER(email) LIKE $%d OR LOWER(label) LIKE $%d OR CAST(bound_account_id AS TEXT) = $%d)", idx, idx, idx+1))
		args = append(args, "%"+strings.ToLower(q)+"%", q)
		idx += 2
	}
	args = append(args, limit)
	query := fmt.Sprintf(`
		SELECT %s FROM credential_pool_items
		WHERE %s
		ORDER BY
			CASE status
				WHEN 'logging_in' THEN 1
				WHEN 'verifying' THEN 2
				WHEN 'candidate' THEN 3
				WHEN 'active' THEN 4
				WHEN 'failed' THEN 5
				WHEN 'kicked' THEN 6
				ELSE 7
			END,
			sort_order ASC, id ASC
		LIMIT $%d
	`, credentialItemColumns, strings.Join(conds, " AND "), idx)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list credential pool items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.CredentialPoolItem, 0, 32)
	for rows.Next() {
		it, err := scanCredentialItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (r *credentialPoolRepository) GetItemByID(ctx context.Context, id int64) (*service.CredentialPoolItem, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	row := r.db.QueryRowContext(ctx, "SELECT "+credentialItemColumns+" FROM credential_pool_items WHERE id = $1", id)
	it, err := scanCredentialItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

func (r *credentialPoolRepository) GetItemByEmail(ctx context.Context, email string) (*service.CredentialPoolItem, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	row := r.db.QueryRowContext(ctx, "SELECT "+credentialItemColumns+" FROM credential_pool_items WHERE LOWER(email) = LOWER($1) ORDER BY id DESC LIMIT 1", strings.TrimSpace(email))
	it, err := scanCredentialItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

func (r *credentialPoolRepository) GetItemByBoundAccountID(ctx context.Context, accountID int64) (*service.CredentialPoolItem, error) {
	if r == nil || r.db == nil || accountID <= 0 {
		return nil, nil
	}
	row := r.db.QueryRowContext(ctx, "SELECT "+credentialItemColumns+" FROM credential_pool_items WHERE bound_account_id = $1 ORDER BY id DESC LIMIT 1", accountID)
	it, err := scanCredentialItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &it, nil
}

func (r *credentialPoolRepository) CreateItem(ctx context.Context, item *service.CredentialPoolItem) (*service.CredentialPoolItem, error) {
	if r == nil || r.db == nil {
		return item, nil
	}
	row := r.db.QueryRowContext(ctx, `
		INSERT INTO credential_pool_items (
			email, label, plan_hint, source_kind,
			password_enc, totp_secret_enc, bound_account_id, proxy_id,
			status, sort_order, fail_count, last_error, kicked_reason,
			promoted_at, kicked_at
		) VALUES (
			$1, $2, $3, $4,
			$5, $6, $7, $8,
			$9, $10, $11, $12, $13,
			$14, $15
		)
		RETURNING `+credentialItemColumns,
		item.Email, item.Label, item.PlanHint, item.SourceKind,
		item.PasswordEnc, item.TOTPSecretEnc, item.BoundAccountID, item.ProxyID,
		item.Status, item.SortOrder, item.FailCount, item.LastError, item.KickedReason,
		item.PromotedAt, item.KickedAt,
	)
	created, err := scanCredentialItem(row)
	if err != nil {
		return nil, fmt.Errorf("create credential pool item: %w", err)
	}
	return &created, nil
}

func (r *credentialPoolRepository) UpdateItem(ctx context.Context, item *service.CredentialPoolItem) (*service.CredentialPoolItem, error) {
	if r == nil || r.db == nil {
		return item, nil
	}
	row := r.db.QueryRowContext(ctx, `
		UPDATE credential_pool_items SET
			email = $2,
			label = $3,
			plan_hint = $4,
			source_kind = $5,
			password_enc = $6,
			totp_secret_enc = $7,
			bound_account_id = $8,
			proxy_id = $9,
			status = $10,
			sort_order = $11,
			fail_count = $12,
			last_error = $13,
			kicked_reason = $14,
			promoted_at = $15,
			kicked_at = $16,
			updated_at = NOW()
		WHERE id = $1
		RETURNING `+credentialItemColumns,
		item.ID, item.Email, item.Label, item.PlanHint, item.SourceKind,
		item.PasswordEnc, item.TOTPSecretEnc, item.BoundAccountID, item.ProxyID,
		item.Status, item.SortOrder, item.FailCount, item.LastError, item.KickedReason,
		item.PromotedAt, item.KickedAt,
	)
	updated, err := scanCredentialItem(row)
	if err != nil {
		return nil, fmt.Errorf("update credential pool item: %w", err)
	}
	return &updated, nil
}

func (r *credentialPoolRepository) DeleteItem(ctx context.Context, id int64) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM credential_pool_items WHERE id = $1`, id)
	return err
}

func (r *credentialPoolRepository) NextCandidates(ctx context.Context, limit int) ([]service.CredentialPoolItem, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 1
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT `+credentialItemColumns+`
		FROM credential_pool_items
		WHERE status = 'candidate'
		ORDER BY sort_order ASC, id ASC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []service.CredentialPoolItem
	for rows.Next() {
		it, err := scanCredentialItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (r *credentialPoolRepository) CreateJob(ctx context.Context, job *service.CredentialPoolJob) (*service.CredentialPoolJob, error) {
	if r == nil || r.db == nil {
		return job, nil
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO credential_pool_jobs (item_id, trigger_type, engine, status, stage, worker_id, proxy_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at, updated_at
	`, job.ItemID, job.TriggerType, job.Engine, job.Status, job.Stage, job.WorkerID, job.ProxyID).
		Scan(&job.ID, &job.CreatedAt, &job.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("create credential pool job: %w", err)
	}
	return job, nil
}

func (r *credentialPoolRepository) GetJobByID(ctx context.Context, id int64) (*service.CredentialPoolJob, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var j service.CredentialPoolJob
	var startedAt, finishedAt sql.NullTime
	err := r.db.QueryRowContext(ctx, `
		SELECT j.id, j.item_id, COALESCE(i.email, ''), j.trigger_type, j.engine, j.status, j.stage,
		       j.worker_id, j.proxy_id, j.error_code, j.error_message,
		       j.created_at, j.started_at, j.finished_at, j.updated_at
		FROM credential_pool_jobs j
		LEFT JOIN credential_pool_items i ON i.id = j.item_id
		WHERE j.id = $1
	`, id).Scan(
		&j.ID, &j.ItemID, &j.ItemEmail, &j.TriggerType, &j.Engine, &j.Status, &j.Stage,
		&j.WorkerID, &j.ProxyID, &j.ErrorCode, &j.ErrorMessage,
		&j.CreatedAt, &startedAt, &finishedAt, &j.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if startedAt.Valid {
		t := startedAt.Time
		j.StartedAt = &t
	}
	if finishedAt.Valid {
		t := finishedAt.Time
		j.FinishedAt = &t
	}
	return &j, nil
}

func (r *credentialPoolRepository) ListJobs(ctx context.Context, limit int) ([]service.CredentialPoolJob, error) {
	if r == nil || r.db == nil {
		return []service.CredentialPoolJob{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT j.id, j.item_id, COALESCE(i.email, ''), j.trigger_type, j.engine, j.status, j.stage,
		       j.worker_id, j.proxy_id, j.error_code, j.error_message,
		       j.created_at, j.started_at, j.finished_at, j.updated_at
		FROM credential_pool_jobs j
		LEFT JOIN credential_pool_items i ON i.id = j.item_id
		ORDER BY j.id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.CredentialPoolJob, 0, 16)
	for rows.Next() {
		var j service.CredentialPoolJob
		var startedAt, finishedAt sql.NullTime
		if err := rows.Scan(
			&j.ID, &j.ItemID, &j.ItemEmail, &j.TriggerType, &j.Engine, &j.Status, &j.Stage,
			&j.WorkerID, &j.ProxyID, &j.ErrorCode, &j.ErrorMessage,
			&j.CreatedAt, &startedAt, &finishedAt, &j.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if startedAt.Valid {
			t := startedAt.Time
			j.StartedAt = &t
		}
		if finishedAt.Valid {
			t := finishedAt.Time
			j.FinishedAt = &t
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (r *credentialPoolRepository) ClaimNextQueuedJob(ctx context.Context, workerID string) (*service.CredentialPoolJob, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var j service.CredentialPoolJob
	var startedAt sql.NullTime
	err := r.db.QueryRowContext(ctx, `
		UPDATE credential_pool_jobs
		SET status = 'running', stage = 'starting', worker_id = $1, started_at = NOW(), updated_at = NOW()
		WHERE id = (
			SELECT id FROM credential_pool_jobs
			WHERE status = 'queued' AND engine = 'local_worker'
			ORDER BY created_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		RETURNING id, item_id, trigger_type, engine, status, stage, worker_id, proxy_id, created_at, started_at, updated_at
	`, workerID).Scan(
		&j.ID, &j.ItemID, &j.TriggerType, &j.Engine, &j.Status, &j.Stage,
		&j.WorkerID, &j.ProxyID, &j.CreatedAt, &startedAt, &j.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if startedAt.Valid {
		t := startedAt.Time
		j.StartedAt = &t
	}
	return &j, nil
}

func (r *credentialPoolRepository) UpdateJobStage(ctx context.Context, jobID int64, stage string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE credential_pool_jobs SET stage = $2, updated_at = NOW()
		WHERE id = $1 AND status = 'running'
	`, jobID, stage)
	return err
}

func (r *credentialPoolRepository) FinishJob(ctx context.Context, jobID int64, status, stage, errCode, errMsg string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE credential_pool_jobs
		SET status = $2, stage = $3, error_code = $4, error_message = $5, finished_at = NOW(), updated_at = NOW()
		WHERE id = $1
	`, jobID, status, stage, errCode, errMsg)
	return err
}

func (r *credentialPoolRepository) HasActiveJobForItem(ctx context.Context, itemID int64) (bool, error) {
	if r == nil || r.db == nil {
		return false, nil
	}
	var exists bool
	err := r.db.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM credential_pool_jobs
			WHERE item_id = $1 AND status IN ('queued', 'running')
		)
	`, itemID).Scan(&exists)
	return exists, err
}

func (r *credentialPoolRepository) FailStaleRunningJobs(ctx context.Context, olderThan time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE credential_pool_jobs
		SET status = 'failed', stage = 'failed', error_code = 'worker_timeout',
		    error_message = '登录任务超时未回报', finished_at = NOW(), updated_at = NOW()
		WHERE status = 'running' AND updated_at < $1
	`, olderThan)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (r *credentialPoolRepository) AppendEvent(ctx context.Context, ev *service.CredentialPoolEvent) error {
	if r == nil || r.db == nil || ev == nil {
		return nil
	}
	detailBytes, _ := json.Marshal(ev.Detail)
	if len(detailBytes) == 0 || string(detailBytes) == "null" {
		detailBytes = []byte("{}")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO credential_pool_events (event_type, item_id, account_id, summary, detail)
		VALUES ($1, $2, $3, $4, $5::jsonb)
	`, ev.EventType, ev.ItemID, ev.AccountID, ev.Summary, string(detailBytes))
	return err
}

func (r *credentialPoolRepository) ListEvents(ctx context.Context, limit int) ([]service.CredentialPoolEvent, error) {
	if r == nil || r.db == nil {
		return []service.CredentialPoolEvent{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, event_type, item_id, account_id, summary, detail, created_at
		FROM credential_pool_events
		ORDER BY id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]service.CredentialPoolEvent, 0, 32)
	for rows.Next() {
		var ev service.CredentialPoolEvent
		var raw []byte
		if err := rows.Scan(&ev.ID, &ev.EventType, &ev.ItemID, &ev.AccountID, &ev.Summary, &raw, &ev.CreatedAt); err != nil {
			return nil, err
		}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &ev.Detail)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (r *credentialPoolRepository) CountEventsSince(ctx context.Context, eventType string, since time.Time) (int, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	var count int
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM credential_pool_events
		WHERE event_type = $1 AND created_at >= $2
	`, eventType, since).Scan(&count)
	return count, err
}

func (r *credentialPoolRepository) GetMonitorStatuses(ctx context.Context, accountIDs []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if r == nil || r.db == nil || len(accountIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(accountIDs))
	args := make([]any, len(accountIDs))
	for i, id := range accountIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	rows, err := r.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT account_id, monitor_status
		FROM account_monitor_account_state
		WHERE account_id IN (%s)
	`, strings.Join(placeholders, ",")), args...)
	if err != nil {
		// Gracefully return empty map if monitor state table has no rows yet.
		return out, nil
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var st string
		if rows.Scan(&id, &st) == nil {
			out[id] = st
		}
	}
	return out, nil
}
