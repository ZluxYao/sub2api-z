package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// sub2api-z: 账号生命周期脱敏迁移导出 PostgreSQL 查询（仅读取非凭据字段）。

func (r *accountLifecycleRepository) ExportMigrationAccounts(
	ctx context.Context,
	filter service.LifecycleMigrationExportFilter,
) ([]service.LifecycleMigratedAccount, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("db not initialized")
	}

	const paidActiveCond = `(p.lifecycle_stage = 'active' AND p.account_type <> 'apikey' AND p.plan_type IN ('go','plus','team','pro100','pro200','pro500','enterprise','edu') AND COALESCE(a.status, p.snapshot_status) <> 'disabled' AND (a.expires_at IS NULL OR a.expires_at > NOW()))`

	args := make([]any, 0, 2)
	whereConds := []string{"1=1"}
	switch filter.Scope {
	case service.LifecycleStageActive:
		whereConds = append(whereConds, "p.lifecycle_stage = 'active'")
	case service.LifecycleStagePaidActive:
		whereConds = append(whereConds, paidActiveCond)
	case service.LifecycleStageExpiredFree:
		whereConds = append(whereConds, "(p.lifecycle_stage = 'active' AND p.account_type <> 'apikey' AND NOT "+paidActiveCond+")")
	case service.LifecycleStageArchived:
		whereConds = append(whereConds, "p.lifecycle_stage = 'archived'")
	}
	if filter.Platform != "" && filter.Platform != "all" {
		args = append(args, filter.Platform)
		whereConds = append(whereConds, fmt.Sprintf("(p.platform = $%d OR (p.platform = '' AND COALESCE(a.platform, '') = $%d))", len(args), len(args)))
	}

	// Strictly select non-secret fields only: NEVER read access_token, refresh_token, id_token, or api_key.
	query := fmt.Sprintf(`
		WITH stats AS (
			SELECT
				account_id,
				COALESCE(SUM(CASE WHEN account_cost > 0 THEN account_cost ELSE standard_cost END), 0)::float8 AS total_usd,
				COALESCE(SUM(total_tokens), 0)::bigint AS total_tokens,
				COALESCE(SUM(success_requests), 0)::bigint AS total_requests
			FROM account_lifecycle_daily_stats
			GROUP BY account_id
		)
		SELECT
			p.account_id,
			COALESCE(NULLIF(a.name, ''), p.account_name, ''),
			COALESCE(NULLIF(p.platform, ''), COALESCE(a.platform, '')),
			COALESCE(NULLIF(p.account_email, ''), COALESCE(a.credentials->>'email', '')),
			COALESCE(a.credentials->>'chatgpt_account_id', ''),
			COALESCE(NULLIF(p.plan_type, ''), COALESCE(a.credentials->>'plan_type', '')),
			COALESCE(p.lifecycle_stage, CASE WHEN a.deleted_at IS NOT NULL THEN 'archived' ELSE 'active' END),
			COALESCE(p.archive_reason, ''),
			COALESCE(p.source_batch, ''),
			COALESCE(p.review_notes, ''),
			p.monthly_cost,
			COALESCE(NULLIF(p.monthly_cost_currency, ''), 'CNY'),
			COALESCE(a.credentials->>'subscription_expires_at', ''),
			p.created_at,
			a.created_at,
			p.archived_at,
			a.deleted_at,
			COALESCE(p.external_meta, '{}'::jsonb),
			COALESCE(ms.region, ''),
			COALESCE(s.total_usd, 0)::float8,
			COALESCE(s.total_tokens, 0)::bigint,
			COALESCE(s.total_requests, 0)::bigint
		FROM account_lifecycle_profiles p
		LEFT JOIN accounts a ON a.id = p.account_id
		LEFT JOIN stats s ON s.account_id = p.account_id
		LEFT JOIN account_monitor_account_state ms ON ms.account_id = p.account_id
		WHERE %s
		ORDER BY CASE WHEN p.lifecycle_stage = 'active' THEN 0 ELSE 1 END ASC, p.account_id ASC
	`, strings.Join(whereConds, " AND "))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("export lifecycle migration accounts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.LifecycleMigratedAccount, 0, 128)
	for rows.Next() {
		var (
			accountID       int64
			accountName     string
			platform        string
			email           string
			upstreamAcctID  string
			planType        string
			stage           string
			archiveReason   string
			sourceBatch     string
			reviewNotes     string
			monthlyCost     sql.NullFloat64
			monthlyCurrency string
			subExpiresRaw   string
			profileCreated  time.Time
			acctCreated     sql.NullTime
			profileArchived sql.NullTime
			acctDeleted     sql.NullTime
			extMetaRaw      []byte
			monitorRegion   string
			totalUSD        float64
			totalTokens     int64
			totalRequests   int64
		)
		if scanErr := rows.Scan(
			&accountID,
			&accountName,
			&platform,
			&email,
			&upstreamAcctID,
			&planType,
			&stage,
			&archiveReason,
			&sourceBatch,
			&reviewNotes,
			&monthlyCost,
			&monthlyCurrency,
			&subExpiresRaw,
			&profileCreated,
			&acctCreated,
			&profileArchived,
			&acctDeleted,
			&extMetaRaw,
			&monitorRegion,
			&totalUSD,
			&totalTokens,
			&totalRequests,
		); scanErr != nil {
			return nil, fmt.Errorf("scan lifecycle migration account: %w", scanErr)
		}

		meta := map[string]any{}
		if len(extMetaRaw) > 0 {
			_ = json.Unmarshal(extMetaRaw, &meta)
		}

		isArchived := stage == service.LifecycleStageArchived || acctDeleted.Valid
		normStage := service.LifecycleStageActive
		if isArchived {
			normStage = service.LifecycleStageArchived
		}
		if isArchived && strings.TrimSpace(archiveReason) == "" {
			archiveReason = "原系统已删除"
		}

		var firstSeenAt *int64
		if acctCreated.Valid && !acctCreated.Time.IsZero() {
			ms := acctCreated.Time.UTC().UnixMilli()
			firstSeenAt = &ms
		} else if !profileCreated.IsZero() {
			ms := profileCreated.UTC().UnixMilli()
			firstSeenAt = &ms
		}

		var archivedAt *int64
		if profileArchived.Valid && !profileArchived.Time.IsZero() {
			ms := profileArchived.Time.UTC().UnixMilli()
			archivedAt = &ms
		} else if acctDeleted.Valid && !acctDeleted.Time.IsZero() {
			ms := acctDeleted.Time.UTC().UnixMilli()
			archivedAt = &ms
		}

		planHistory := parseMigrationPlanHistory(meta, firstSeenAt)
		segments := parseMigrationSegments(meta)

		var upstreamPtr *string
		if v := strings.TrimSpace(upstreamAcctID); v != "" {
			upstreamPtr = &v
		}
		var emailPtr *string
		if v := strings.TrimSpace(email); v != "" {
			emailPtr = &v
		}
		var planPtr *string
		if v := strings.ToLower(strings.TrimSpace(planType)); v != "" {
			planPtr = &v
		}
		var subExpPtr *string
		if v := strings.TrimSpace(subExpiresRaw); v != "" {
			subExpPtr = &v
		} else if rawExp, ok := meta["subscription_expires_at"].(string); ok && strings.TrimSpace(rawExp) != "" {
			v := strings.TrimSpace(rawExp)
			subExpPtr = &v
		}

		var regionPtr *string
		if rawReg, ok := meta["billing_region"].(string); ok && strings.TrimSpace(rawReg) != "" {
			v := strings.TrimSpace(rawReg)
			regionPtr = &v
		} else if v := strings.TrimSpace(monitorRegion); v != "" {
			regionPtr = &v
		}

		var monthlyCostPtr *float64
		if monthlyCost.Valid {
			v := monthlyCost.Float64
			monthlyCostPtr = &v
		}
		if strings.TrimSpace(accountName) == "" {
			accountName = fmt.Sprintf("account-%d", accountID)
		}
		if totalTokens < 0 {
			totalTokens = 0
		}
		if totalRequests < 0 {
			totalRequests = 0
		}

		out = append(out, service.LifecycleMigratedAccount{
			LegacyID:              strconv.FormatInt(accountID, 10),
			UpstreamAccountID:     upstreamPtr,
			Email:                 emailPtr,
			AccountName:           accountName,
			Platform:              platform,
			CurrentPlan:           planPtr,
			Stage:                 normStage,
			ArchiveReason:         archiveReason,
			SourceBatch:           sourceBatch,
			Notes:                 reviewNotes,
			BillingRegion:         regionPtr,
			MonthlyCost:           monthlyCostPtr,
			MonthlyCostCurrency:   monthlyCurrency,
			SubscriptionExpiresAt: subExpPtr,
			FirstSeenAt:           firstSeenAt,
			ArchivedAt:            archivedAt,
			PlanHistory:           planHistory,
			Segments:              segments,
			MigratedUSD:           math.Round(totalUSD*10000) / 10000,
			MigratedTokens:        uint64(totalTokens),
			MigratedRequests:      uint64(totalRequests),
			TimelineRuns:          []any{},
			Bars:                  map[string][]any{},
			BarNames:              map[string]string{},
			Events:                []service.LifecycleMigrationEvent{},
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func parseMigrationPlanHistory(meta map[string]any, fallbackMs *int64) []service.LifecycleMigrationPlanStep {
	raw, ok := meta["plan_history"].([]any)
	if !ok || len(raw) == 0 {
		return []service.LifecycleMigrationPlanStep{}
	}
	steps := make([]service.LifecycleMigrationPlanStep, 0, len(raw))
	for _, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		plan := strings.ToLower(strings.TrimSpace(asString(m["plan"])))
		if plan == "" {
			continue
		}
		atMs := parseAnyTimestampMs(m["at"])
		if atMs == 0 {
			atMs = parseAnyTimestampMs(m["occurred_at"])
		}
		if atMs == 0 && fallbackMs != nil {
			atMs = *fallbackMs
		}
		source := strings.TrimSpace(asString(m["source"]))
		if source == "" {
			source = "migrated"
		}
		steps = append(steps, service.LifecycleMigrationPlanStep{
			Plan:   plan,
			At:     atMs,
			Source: source,
			Note:   strings.TrimSpace(asString(m["note"])),
		})
	}
	return steps
}

func parseMigrationSegments(meta map[string]any) []service.LifecycleMigrationSegment {
	raw, ok := meta["degradation_timeline"].([]any)
	if !ok || len(raw) == 0 {
		return []service.LifecycleMigrationSegment{}
	}
	segs := make([]service.LifecycleMigrationSegment, 0, len(raw))
	for _, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		state := strings.ToLower(strings.TrimSpace(asString(m["state"])))
		if state != "normal" && state != "degraded" {
			continue
		}
		startMs := parseAnyTimestampMs(m["start"])
		if startMs <= 0 {
			continue
		}
		lastMs := parseAnyTimestampMs(m["last"])
		if lastMs <= 0 {
			lastMs = startMs
		}
		var endPtr *int64
		if endMs := parseAnyTimestampMs(m["end"]); endMs > 0 {
			endPtr = &endMs
		}
		rounds := uint32(asInt64(m["rounds"]))
		if rounds == 0 {
			rounds = 1
		}
		blips := uint32(asInt64(m["blips"]))
		if blips == 0 {
			blips = uint32(asInt64(m["wobble"]))
		}
		segs = append(segs, service.LifecycleMigrationSegment{
			State:  state,
			Start:  startMs,
			End:    endPtr,
			Last:   lastMs,
			Rounds: rounds,
			Blips:  blips,
		})
	}
	return segs
}

func parseAnyTimestampMs(v any) int64 {
	switch val := v.(type) {
	case float64:
		if val <= 0 {
			return 0
		}
		if val < 1e12 {
			return int64(val * 1000)
		}
		return int64(val)
	case int64:
		if val <= 0 {
			return 0
		}
		if val < 1e12 {
			return val * 1000
		}
		return val
	case string:
		s := strings.TrimSpace(val)
		if s == "" {
			return 0
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UTC().UnixMilli()
		}
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UTC().UnixMilli()
		}
		if t, err := time.Parse("2006-01-02", s); err == nil {
			return t.UTC().UnixMilli()
		}
	}
	return 0
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asInt64(v any) int64 {
	switch val := v.(type) {
	case float64:
		if val > 0 {
			return int64(val)
		}
	case int64:
		if val > 0 {
			return val
		}
	case int:
		if val > 0 {
			return int64(val)
		}
	}
	return 0
}
