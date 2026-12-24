package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// sub2api-z: 成本与产出 PostgreSQL 仓储（独立台账表 + usage_logs/生命周期归档只读聚合）。

type costYieldRepository struct {
	db *sql.DB
}

// NewCostYieldRepository constructs a PostgreSQL-backed CostYieldRepository.
func NewCostYieldRepository(db *sql.DB) service.CostYieldRepository {
	return &costYieldRepository{db: db}
}

func (r *costYieldRepository) GetSettings(ctx context.Context) (*service.CostYieldSettings, error) {
	if r == nil || r.db == nil {
		return &service.CostYieldSettings{
			DefaultUSDToCNY:    service.DefaultUSDToCNYRate,
			DefaultDiscountZhe: service.DefaultDiscountZhe,
		}, nil
	}
	var rate, discount float64
	var updatedAt time.Time
	err := r.db.QueryRowContext(ctx, `
		SELECT default_usd_to_cny, default_discount_zhe, updated_at
		FROM cost_yield_settings
		WHERE id = 1
	`).Scan(&rate, &discount, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return &service.CostYieldSettings{
			DefaultUSDToCNY:    service.DefaultUSDToCNYRate,
			DefaultDiscountZhe: service.DefaultDiscountZhe,
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get cost yield settings: %w", err)
	}
	return &service.CostYieldSettings{
		DefaultUSDToCNY:    rate,
		DefaultDiscountZhe: discount,
		UpdatedAt:          &updatedAt,
	}, nil
}

func (r *costYieldRepository) UpsertSettings(ctx context.Context, defaultUSDToCNY, defaultDiscountZhe float64) (*service.CostYieldSettings, error) {
	if r == nil || r.db == nil {
		return &service.CostYieldSettings{
			DefaultUSDToCNY:    defaultUSDToCNY,
			DefaultDiscountZhe: defaultDiscountZhe,
		}, nil
	}
	var rate, discount float64
	var updatedAt time.Time
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO cost_yield_settings (id, default_usd_to_cny, default_discount_zhe, updated_at)
		VALUES (1, $1, $2, NOW())
		ON CONFLICT (id) DO UPDATE
		SET default_usd_to_cny = EXCLUDED.default_usd_to_cny,
		    default_discount_zhe = EXCLUDED.default_discount_zhe,
		    updated_at = NOW()
		RETURNING default_usd_to_cny, default_discount_zhe, updated_at
	`, defaultUSDToCNY, defaultDiscountZhe).Scan(&rate, &discount, &updatedAt)
	if err != nil {
		return nil, fmt.Errorf("upsert cost yield settings: %w", err)
	}
	return &service.CostYieldSettings{
		DefaultUSDToCNY:    rate,
		DefaultDiscountZhe: discount,
		UpdatedAt:          &updatedAt,
	}, nil
}

func (r *costYieldRepository) GetAllTimeLedgerTotals(ctx context.Context) (*service.CostYieldAllTimeLedgerTotals, error) {
	if r == nil || r.db == nil {
		return &service.CostYieldAllTimeLedgerTotals{}, nil
	}
	var out service.CostYieldAllTimeLedgerTotals
	err := r.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(amount_cny), 0), COALESCE(SUM(amount_usd), 0)
		FROM cost_ledger_entries
	`).Scan(&out.EntriesCount, &out.TotalCNY, &out.TotalUSD)
	if err != nil {
		return nil, fmt.Errorf("get all time cost ledger totals: %w", err)
	}
	return &out, nil
}

func (r *costYieldRepository) ListAllEntries(ctx context.Context) ([]service.CostLedgerEntry, error) {
	if r == nil || r.db == nil {
		return []service.CostLedgerEntry{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			id, billing_month, TO_CHAR(entry_date, 'YYYY-MM-DD'),
			title, default_category, input_currency,
			amount_cny, amount_usd, exchange_rate,
			scope_type, scope_id, scope_name, note,
			created_at, updated_at
		FROM cost_ledger_entries
		ORDER BY entry_date DESC, id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list all cost ledger entries: %w", err)
	}
	defer func() { _ = rows.Close() }()

	entries := make([]service.CostLedgerEntry, 0, 32)
	entryIDs := make([]int64, 0, 32)
	for rows.Next() {
		var e service.CostLedgerEntry
		var scopeID sql.NullInt64
		if scanErr := rows.Scan(
			&e.ID, &e.BillingMonth, &e.EntryDate,
			&e.Title, &e.DefaultCategory, &e.InputCurrency,
			&e.AmountCNY, &e.AmountUSD, &e.ExchangeRate,
			&e.ScopeType, &scopeID, &e.ScopeName, &e.Note,
			&e.CreatedAt, &e.UpdatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan cost ledger entry: %w", scanErr)
		}
		if scopeID.Valid {
			v := scopeID.Int64
			e.ScopeID = &v
		}
		e.Items = []service.CostLedgerItem{}
		entries = append(entries, e)
		entryIDs = append(entryIDs, e.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate all cost ledger entries: %w", err)
	}
	if len(entries) == 0 {
		return entries, nil
	}
	itemsByEntry, err := r.listItemsByEntryIDs(ctx, entryIDs)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if items, ok := itemsByEntry[entries[i].ID]; ok {
			entries[i].Items = items
		}
	}
	return entries, nil
}

func (r *costYieldRepository) ListEntriesByMonth(ctx context.Context, billingMonth string) ([]service.CostLedgerEntry, error) {
	if r == nil || r.db == nil {
		return []service.CostLedgerEntry{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			id, billing_month, TO_CHAR(entry_date, 'YYYY-MM-DD'),
			title, default_category, input_currency,
			amount_cny, amount_usd, exchange_rate,
			scope_type, scope_id, scope_name, note,
			created_at, updated_at
		FROM cost_ledger_entries
		WHERE billing_month = $1
		ORDER BY entry_date DESC, id DESC
	`, billingMonth)
	if err != nil {
		return nil, fmt.Errorf("list cost ledger entries: %w", err)
	}
	defer func() { _ = rows.Close() }()

	entries := make([]service.CostLedgerEntry, 0, 16)
	entryIDs := make([]int64, 0, 16)
	for rows.Next() {
		var e service.CostLedgerEntry
		var scopeID sql.NullInt64
		if scanErr := rows.Scan(
			&e.ID, &e.BillingMonth, &e.EntryDate,
			&e.Title, &e.DefaultCategory, &e.InputCurrency,
			&e.AmountCNY, &e.AmountUSD, &e.ExchangeRate,
			&e.ScopeType, &scopeID, &e.ScopeName, &e.Note,
			&e.CreatedAt, &e.UpdatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan cost ledger entry: %w", scanErr)
		}
		if scopeID.Valid {
			v := scopeID.Int64
			e.ScopeID = &v
		}
		e.Items = []service.CostLedgerItem{}
		entries = append(entries, e)
		entryIDs = append(entryIDs, e.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cost ledger entries: %w", err)
	}
	if len(entries) == 0 {
		return entries, nil
	}

	itemsByEntry, err := r.listItemsByEntryIDs(ctx, entryIDs)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if items, ok := itemsByEntry[entries[i].ID]; ok {
			entries[i].Items = items
		}
	}
	return entries, nil
}

func (r *costYieldRepository) ListEntriesByDateRange(ctx context.Context, startDate, endDate string) ([]service.CostLedgerEntry, error) {
	if r == nil || r.db == nil {
		return []service.CostLedgerEntry{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT
			id, billing_month, TO_CHAR(entry_date, 'YYYY-MM-DD'),
			title, default_category, input_currency,
			amount_cny, amount_usd, exchange_rate,
			scope_type, scope_id, scope_name, note,
			created_at, updated_at
		FROM cost_ledger_entries
		WHERE entry_date >= $1::date AND entry_date <= $2::date
		ORDER BY entry_date DESC, id DESC
	`, startDate, endDate)
	if err != nil {
		return nil, fmt.Errorf("list cost ledger entries by date range: %w", err)
	}
	defer func() { _ = rows.Close() }()

	entries := make([]service.CostLedgerEntry, 0, 16)
	entryIDs := make([]int64, 0, 16)
	for rows.Next() {
		var e service.CostLedgerEntry
		var scopeID sql.NullInt64
		if scanErr := rows.Scan(
			&e.ID, &e.BillingMonth, &e.EntryDate,
			&e.Title, &e.DefaultCategory, &e.InputCurrency,
			&e.AmountCNY, &e.AmountUSD, &e.ExchangeRate,
			&e.ScopeType, &scopeID, &e.ScopeName, &e.Note,
			&e.CreatedAt, &e.UpdatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan cost ledger entry: %w", scanErr)
		}
		if scopeID.Valid {
			v := scopeID.Int64
			e.ScopeID = &v
		}
		e.Items = []service.CostLedgerItem{}
		entries = append(entries, e)
		entryIDs = append(entryIDs, e.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cost ledger entries by date range: %w", err)
	}
	if len(entries) == 0 {
		return entries, nil
	}
	itemsByEntry, err := r.listItemsByEntryIDs(ctx, entryIDs)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if items, ok := itemsByEntry[entries[i].ID]; ok {
			entries[i].Items = items
		}
	}
	return entries, nil
}

func (r *costYieldRepository) GetEntryByID(ctx context.Context, id int64) (*service.CostLedgerEntry, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var e service.CostLedgerEntry
	var scopeID sql.NullInt64
	err := r.db.QueryRowContext(ctx, `
		SELECT
			id, billing_month, TO_CHAR(entry_date, 'YYYY-MM-DD'),
			title, default_category, input_currency,
			amount_cny, amount_usd, exchange_rate,
			scope_type, scope_id, scope_name, note,
			created_at, updated_at
		FROM cost_ledger_entries
		WHERE id = $1
	`, id).Scan(
		&e.ID, &e.BillingMonth, &e.EntryDate,
		&e.Title, &e.DefaultCategory, &e.InputCurrency,
		&e.AmountCNY, &e.AmountUSD, &e.ExchangeRate,
		&e.ScopeType, &scopeID, &e.ScopeName, &e.Note,
		&e.CreatedAt, &e.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get cost ledger entry: %w", err)
	}
	if scopeID.Valid {
		v := scopeID.Int64
		e.ScopeID = &v
	}
	itemsByEntry, err := r.listItemsByEntryIDs(ctx, []int64{e.ID})
	if err != nil {
		return nil, err
	}
	if items, ok := itemsByEntry[e.ID]; ok {
		e.Items = items
	} else {
		e.Items = []service.CostLedgerItem{}
	}
	return &e, nil
}

func (r *costYieldRepository) CreateEntry(ctx context.Context, entry *service.CostLedgerEntry) (*service.CostLedgerEntry, error) {
	if r == nil || r.db == nil {
		return entry, nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin create cost entry tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var scopeID any
	if entry.ScopeID != nil {
		scopeID = *entry.ScopeID
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO cost_ledger_entries (
			billing_month, entry_date, title, default_category,
			input_currency, amount_cny, amount_usd, exchange_rate,
			scope_type, scope_id, scope_name, note
		)
		VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		RETURNING id, created_at, updated_at
	`,
		entry.BillingMonth, entry.EntryDate, entry.Title, entry.DefaultCategory,
		entry.InputCurrency, entry.AmountCNY, entry.AmountUSD, entry.ExchangeRate,
		entry.ScopeType, scopeID, entry.ScopeName, entry.Note,
	).Scan(&entry.ID, &entry.CreatedAt, &entry.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("insert cost ledger entry: %w", err)
	}

	if err := insertLedgerItemsTx(ctx, tx, entry.ID, entry.Items); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit create cost entry tx: %w", err)
	}
	return r.GetEntryByID(ctx, entry.ID)
}

func (r *costYieldRepository) UpdateEntry(ctx context.Context, entry *service.CostLedgerEntry) (*service.CostLedgerEntry, error) {
	if r == nil || r.db == nil {
		return entry, nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin update cost entry tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var scopeID any
	if entry.ScopeID != nil {
		scopeID = *entry.ScopeID
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE cost_ledger_entries
		SET billing_month = $2,
		    entry_date = $3::date,
		    title = $4,
		    default_category = $5,
		    input_currency = $6,
		    amount_cny = $7,
		    amount_usd = $8,
		    exchange_rate = $9,
		    scope_type = $10,
		    scope_id = $11,
		    scope_name = $12,
		    note = $13,
		    updated_at = NOW()
		WHERE id = $1
	`,
		entry.ID, entry.BillingMonth, entry.EntryDate, entry.Title, entry.DefaultCategory,
		entry.InputCurrency, entry.AmountCNY, entry.AmountUSD, entry.ExchangeRate,
		entry.ScopeType, scopeID, entry.ScopeName, entry.Note,
	)
	if err != nil {
		return nil, fmt.Errorf("update cost ledger entry: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return nil, service.ErrCostEntryNotFound
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM cost_ledger_items WHERE entry_id = $1`, entry.ID); err != nil {
		return nil, fmt.Errorf("clear cost ledger items: %w", err)
	}
	if err := insertLedgerItemsTx(ctx, tx, entry.ID, entry.Items); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit update cost entry tx: %w", err)
	}
	return r.GetEntryByID(ctx, entry.ID)
}

func (r *costYieldRepository) DeleteEntry(ctx context.Context, id int64) error {
	if r == nil || r.db == nil {
		return nil
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM cost_ledger_entries WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete cost ledger entry: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return service.ErrCostEntryNotFound
	}
	return nil
}

func (r *costYieldRepository) QueryDailyUsage(
	ctx context.Context,
	startTime, endTime time.Time,
	tzName, scope string,
	targetID int64,
) ([]service.CostYieldDailyUsage, error) {
	if r == nil || r.db == nil {
		return []service.CostYieldDailyUsage{}, nil
	}

	args := []any{tzName, startTime, endTime}
	filterClause := ""
	switch scope {
	case service.CostYieldScopeUser:
		filterClause = " AND user_id = $4"
		args = append(args, targetID)
	case service.CostYieldScopeAccount:
		filterClause = " AND account_id = $4"
		args = append(args, targetID)
	case service.CostYieldScopeAPIKey:
		filterClause = " AND api_key_id = $4"
		args = append(args, targetID)
	}

	query := fmt.Sprintf(`
		SELECT
			TO_CHAR(created_at AT TIME ZONE $1, 'YYYY-MM-DD') AS stat_date,
			COUNT(*) AS requests,
			COALESCE(SUM(input_tokens), 0) AS input_tokens,
			COALESCE(SUM(output_tokens), 0) AS output_tokens,
			COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation_tokens,
			COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens,
			COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0) AS total_tokens,
			COALESCE(SUM(total_cost), 0) AS standard_cost,
			COALESCE(SUM(actual_cost), 0) AS actual_cost,
			COALESCE(SUM(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1)), 0) AS account_cost
		FROM usage_logs
		WHERE created_at >= $2 AND created_at < $3%s
		GROUP BY stat_date
		ORDER BY stat_date ASC
	`, filterClause)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query cost yield daily usage: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byDate := make(map[string]service.CostYieldDailyUsage, 31)
	for rows.Next() {
		var row service.CostYieldDailyUsage
		if scanErr := rows.Scan(
			&row.Date,
			&row.Requests,
			&row.InputTokens,
			&row.OutputTokens,
			&row.CacheCreationTokens,
			&row.CacheReadTokens,
			&row.TotalTokens,
			&row.StandardCostUSD,
			&row.ActualCostUSD,
			&row.AccountCostUSD,
		); scanErr != nil {
			return nil, fmt.Errorf("scan cost yield daily usage: %w", scanErr)
		}
		byDate[row.Date] = row
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cost yield daily usage: %w", err)
	}

	// For account scope (and all-pool historical months whose usage_logs were purged),
	// merge higher archived values from account_lifecycle_daily_stats when available.
	if scope == service.CostYieldScopeAccount || scope == service.CostYieldScopeAll {
		startDateStr := startTime.Format("2006-01-02")
		endDateStr := endTime.AddDate(0, 0, -1).Format("2006-01-02")
		if scope == service.CostYieldScopeAccount {
			r.mergeLifecycleArchiveDaily(ctx, byDate, startDateStr, endDateStr, &targetID)
		} else {
			r.mergeLifecycleArchiveDaily(ctx, byDate, startDateStr, endDateStr, nil)
		}
	}

	result := make([]service.CostYieldDailyUsage, 0, len(byDate))
	for _, row := range byDate {
		result = append(result, row)
	}
	return result, nil
}

func (r *costYieldRepository) QueryAllTimeDailyUsage(
	ctx context.Context,
	tzName, scope string,
	targetID int64,
) ([]service.CostYieldDailyUsage, error) {
	if r == nil || r.db == nil {
		return []service.CostYieldDailyUsage{}, nil
	}
	args := []any{tzName}
	whereClause := ""
	switch scope {
	case service.CostYieldScopeUser:
		whereClause = "WHERE user_id = $2"
		args = append(args, targetID)
	case service.CostYieldScopeAccount:
		whereClause = "WHERE account_id = $2"
		args = append(args, targetID)
	case service.CostYieldScopeAPIKey:
		whereClause = "WHERE api_key_id = $2"
		args = append(args, targetID)
	}

	query := fmt.Sprintf(`
		SELECT
			TO_CHAR(created_at AT TIME ZONE $1, 'YYYY-MM-DD') AS stat_date,
			COUNT(*) AS requests,
			COALESCE(SUM(input_tokens), 0) AS input_tokens,
			COALESCE(SUM(output_tokens), 0) AS output_tokens,
			COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation_tokens,
			COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens,
			COALESCE(SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens), 0) AS total_tokens,
			COALESCE(SUM(total_cost), 0) AS standard_cost,
			COALESCE(SUM(actual_cost), 0) AS actual_cost,
			COALESCE(SUM(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1)), 0) AS account_cost
		FROM usage_logs
		%s
		GROUP BY stat_date
		ORDER BY stat_date ASC
	`, whereClause)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query all-time daily usage: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byDate := make(map[string]service.CostYieldDailyUsage, 90)
	for rows.Next() {
		var row service.CostYieldDailyUsage
		if scanErr := rows.Scan(
			&row.Date,
			&row.Requests,
			&row.InputTokens,
			&row.OutputTokens,
			&row.CacheCreationTokens,
			&row.CacheReadTokens,
			&row.TotalTokens,
			&row.StandardCostUSD,
			&row.ActualCostUSD,
			&row.AccountCostUSD,
		); scanErr != nil {
			return nil, fmt.Errorf("scan all-time daily usage: %w", scanErr)
		}
		byDate[row.Date] = row
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate all-time daily usage: %w", err)
	}

	if scope == service.CostYieldScopeAccount || scope == service.CostYieldScopeAll {
		if scope == service.CostYieldScopeAccount {
			r.mergeLifecycleArchiveDaily(ctx, byDate, "1970-01-01", "2100-01-01", &targetID)
		} else {
			r.mergeLifecycleArchiveDaily(ctx, byDate, "1970-01-01", "2100-01-01", nil)
		}
	}

	result := make([]service.CostYieldDailyUsage, 0, len(byDate))
	for _, row := range byDate {
		result = append(result, row)
	}
	return result, nil
}

func (r *costYieldRepository) mergeLifecycleArchiveDaily(
	ctx context.Context,
	byDate map[string]service.CostYieldDailyUsage,
	startDateStr, endDateStr string,
	accountID *int64,
) {
	var (
		rows *sql.Rows
		err  error
	)
	if accountID != nil {
		rows, err = r.db.QueryContext(ctx, `
			SELECT
				TO_CHAR(stat_date, 'YYYY-MM-DD') AS stat_date,
				success_requests,
				input_tokens,
				output_tokens,
				cache_creation_tokens,
				cache_read_tokens,
				total_tokens,
				standard_cost,
				user_cost,
				account_cost
			FROM account_lifecycle_daily_stats
			WHERE account_id = $1 AND stat_date >= $2::date AND stat_date <= $3::date
		`, *accountID, startDateStr, endDateStr)
	} else {
		rows, err = r.db.QueryContext(ctx, `
			SELECT
				TO_CHAR(stat_date, 'YYYY-MM-DD') AS stat_date,
				COALESCE(SUM(success_requests), 0),
				COALESCE(SUM(input_tokens), 0),
				COALESCE(SUM(output_tokens), 0),
				COALESCE(SUM(cache_creation_tokens), 0),
				COALESCE(SUM(cache_read_tokens), 0),
				COALESCE(SUM(total_tokens), 0),
				COALESCE(SUM(standard_cost), 0),
				COALESCE(SUM(user_cost), 0),
				COALESCE(SUM(account_cost), 0)
			FROM account_lifecycle_daily_stats
			WHERE stat_date >= $1::date AND stat_date <= $2::date
			GROUP BY stat_date
		`, startDateStr, endDateStr)
	}
	if err != nil {
		// Gracefully ignore if archival table is absent or unreadable.
		return
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var arch service.CostYieldDailyUsage
		if scanErr := rows.Scan(
			&arch.Date,
			&arch.Requests,
			&arch.InputTokens,
			&arch.OutputTokens,
			&arch.CacheCreationTokens,
			&arch.CacheReadTokens,
			&arch.TotalTokens,
			&arch.StandardCostUSD,
			&arch.ActualCostUSD,
			&arch.AccountCostUSD,
		); scanErr != nil {
			return
		}
		existing, ok := byDate[arch.Date]
		if !ok || arch.TotalTokens > existing.TotalTokens || arch.StandardCostUSD > existing.StandardCostUSD {
			byDate[arch.Date] = arch
		}
	}
}

func (r *costYieldRepository) SearchTargets(ctx context.Context, targetType, query string, limit int) ([]service.CostYieldTarget, error) {
	if r == nil || r.db == nil {
		return []service.CostYieldTarget{}, nil
	}
	switch targetType {
	case service.CostYieldScopeUser:
		return r.searchUserTargets(ctx, query, limit)
	case service.CostYieldScopeAPIKey:
		return r.searchAPIKeyTargets(ctx, query, limit)
	default:
		return r.searchAccountTargets(ctx, query, limit)
	}
}

func (r *costYieldRepository) searchUserTargets(ctx context.Context, query string, limit int) ([]service.CostYieldTarget, error) {
	like := "%" + query + "%"
	idVal, idErr := strconv.ParseInt(query, 10, 64)
	hasID := idErr == nil && idVal > 0

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			u.id,
			COALESCE(NULLIF(u.username, ''), NULLIF(u.email, ''), 'User #' || u.id::text) AS name,
			COALESCE(u.email, '') AS email,
			COALESCE(u.role, '') AS role,
			COALESCE(u.status, '') AS status,
			(u.deleted_at IS NOT NULL) AS archived
		FROM users u
		WHERE ($1 = '' OR u.username ILIKE $2 OR u.email ILIKE $2 OR u.notes ILIKE $2 OR ($3 AND u.id = $4))
		ORDER BY archived ASC, u.id DESC
		LIMIT $5
	`, query, like, hasID, idVal, limit)
	if err != nil {
		return nil, fmt.Errorf("search cost yield user targets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.CostYieldTarget, 0, limit)
	for rows.Next() {
		var (
			t     service.CostYieldTarget
			email string
			role  string
		)
		t.Type = service.CostYieldScopeUser
		if scanErr := rows.Scan(&t.ID, &t.Name, &email, &role, &t.Status, &t.Archived); scanErr != nil {
			return nil, fmt.Errorf("scan user target: %w", scanErr)
		}
		if email != "" && email != t.Name {
			t.Subtitle = email
		}
		if role == "admin" {
			t.PlanType = "Admin"
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *costYieldRepository) searchAccountTargets(ctx context.Context, query string, limit int) ([]service.CostYieldTarget, error) {
	like := "%" + query + "%"
	idVal, idErr := strconv.ParseInt(query, 10, 64)
	hasID := idErr == nil && idVal > 0

	rows, err := r.db.QueryContext(ctx, `
		WITH merged AS (
			SELECT
				a.id,
				COALESCE(NULLIF(a.name, ''), '#' || a.id::text) AS name,
				COALESCE(a.platform, '') AS platform,
				COALESCE(a.type, '') AS account_type,
				COALESCE(p.plan_type, '') AS plan_type,
				COALESCE(a.status, '') AS status,
				COALESCE(p.account_email, '') AS subtitle,
				(a.deleted_at IS NOT NULL) AS archived
			FROM accounts a
			LEFT JOIN account_lifecycle_profiles p ON p.account_id = a.id
			UNION ALL
			SELECT
				p.account_id AS id,
				COALESCE(NULLIF(p.account_name, ''), '#' || p.account_id::text) AS name,
				COALESCE(p.platform, '') AS platform,
				COALESCE(p.account_type, '') AS account_type,
				COALESCE(p.plan_type, '') AS plan_type,
				COALESCE(p.lifecycle_stage, 'archived') AS status,
				COALESCE(p.account_email, '') AS subtitle,
				TRUE AS archived
			FROM account_lifecycle_profiles p
			WHERE NOT EXISTS (SELECT 1 FROM accounts a WHERE a.id = p.account_id)
		)
		SELECT id, name, subtitle, platform, account_type, plan_type, status, archived
		FROM merged
		WHERE ($1 = '' OR name ILIKE $2 OR subtitle ILIKE $2 OR plan_type ILIKE $2 OR ($3 AND id = $4))
		ORDER BY archived ASC, name ASC, id DESC
		LIMIT $5
	`, query, like, hasID, idVal, limit)
	if err != nil {
		return nil, fmt.Errorf("search cost yield account targets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.CostYieldTarget, 0, limit)
	for rows.Next() {
		var t service.CostYieldTarget
		t.Type = service.CostYieldScopeAccount
		if scanErr := rows.Scan(&t.ID, &t.Name, &t.Subtitle, &t.Platform, &t.AccountType, &t.PlanType, &t.Status, &t.Archived); scanErr != nil {
			return nil, fmt.Errorf("scan account target: %w", scanErr)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *costYieldRepository) searchAPIKeyTargets(ctx context.Context, query string, limit int) ([]service.CostYieldTarget, error) {
	like := "%" + query + "%"
	idVal, idErr := strconv.ParseInt(query, 10, 64)
	hasID := idErr == nil && idVal > 0

	rows, err := r.db.QueryContext(ctx, `
		SELECT
			k.id,
			COALESCE(NULLIF(k.name, ''), 'Key #' || k.id::text) AS name,
			COALESCE(u.email, '') AS user_email,
			COALESCE(g.name, '') AS group_name,
			COALESCE(k.key, '') AS raw_key,
			COALESCE(k.status, '') AS status,
			(k.deleted_at IS NOT NULL) AS archived
		FROM api_keys k
		LEFT JOIN users u ON u.id = k.user_id
		LEFT JOIN groups g ON g.id = k.group_id
		WHERE ($1 = '' OR k.name ILIKE $2 OR u.email ILIKE $2 OR g.name ILIKE $2 OR k.key ILIKE $2 OR ($3 AND k.id = $4))
		ORDER BY archived ASC, k.last_used_at DESC NULLS LAST, k.id DESC
		LIMIT $5
	`, query, like, hasID, idVal, limit)
	if err != nil {
		return nil, fmt.Errorf("search cost yield api key targets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.CostYieldTarget, 0, limit)
	for rows.Next() {
		var (
			t         service.CostYieldTarget
			userEmail string
			groupName string
			rawKey    string
		)
		t.Type = service.CostYieldScopeAPIKey
		if scanErr := rows.Scan(&t.ID, &t.Name, &userEmail, &groupName, &rawKey, &t.Status, &t.Archived); scanErr != nil {
			return nil, fmt.Errorf("scan api key target: %w", scanErr)
		}
		t.Subtitle = formatAPIKeySubtitle(userEmail, groupName, rawKey)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *costYieldRepository) ResolveTarget(ctx context.Context, targetType string, targetID int64) (*service.CostYieldTarget, error) {
	if r == nil || r.db == nil || targetID <= 0 {
		return nil, nil
	}
	if targetType == service.CostYieldScopeUser {
		var (
			t     service.CostYieldTarget
			email string
			role  string
		)
		t.Type = service.CostYieldScopeUser
		err := r.db.QueryRowContext(ctx, `
			SELECT
				u.id,
				COALESCE(NULLIF(u.username, ''), NULLIF(u.email, ''), 'User #' || u.id::text),
				COALESCE(u.email, ''),
				COALESCE(u.role, ''),
				COALESCE(u.status, ''),
				(u.deleted_at IS NOT NULL)
			FROM users u
			WHERE u.id = $1
		`, targetID).Scan(&t.ID, &t.Name, &email, &role, &t.Status, &t.Archived)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("resolve user target: %w", err)
		}
		if email != "" && email != t.Name {
			t.Subtitle = email
		}
		if role == "admin" {
			t.PlanType = "Admin"
		}
		return &t, nil
	}
	if targetType == service.CostYieldScopeAPIKey {
		var (
			t         service.CostYieldTarget
			userEmail string
			groupName string
			rawKey    string
		)
		t.Type = service.CostYieldScopeAPIKey
		err := r.db.QueryRowContext(ctx, `
			SELECT
				k.id,
				COALESCE(NULLIF(k.name, ''), 'Key #' || k.id::text),
				COALESCE(u.email, ''),
				COALESCE(g.name, ''),
				COALESCE(k.key, ''),
				COALESCE(k.status, ''),
				(k.deleted_at IS NOT NULL)
			FROM api_keys k
			LEFT JOIN users u ON u.id = k.user_id
			LEFT JOIN groups g ON g.id = k.group_id
			WHERE k.id = $1
		`, targetID).Scan(&t.ID, &t.Name, &userEmail, &groupName, &rawKey, &t.Status, &t.Archived)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("resolve api key target: %w", err)
		}
		t.Subtitle = formatAPIKeySubtitle(userEmail, groupName, rawKey)
		return &t, nil
	}

	var t service.CostYieldTarget
	t.Type = service.CostYieldScopeAccount
	err := r.db.QueryRowContext(ctx, `
		SELECT
			a.id,
			COALESCE(NULLIF(a.name, ''), '#' || a.id::text),
			COALESCE(p.account_email, ''),
			COALESCE(a.platform, ''),
			COALESCE(a.type, ''),
			COALESCE(p.plan_type, ''),
			COALESCE(a.status, ''),
			(a.deleted_at IS NOT NULL)
		FROM accounts a
		LEFT JOIN account_lifecycle_profiles p ON p.account_id = a.id
		WHERE a.id = $1
	`, targetID).Scan(&t.ID, &t.Name, &t.Subtitle, &t.Platform, &t.AccountType, &t.PlanType, &t.Status, &t.Archived)
	if err == nil {
		return &t, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("resolve account target: %w", err)
	}

	// Fallback to archived lifecycle profile if account was hard-deleted.
	err = r.db.QueryRowContext(ctx, `
		SELECT
			account_id,
			COALESCE(NULLIF(account_name, ''), '#' || account_id::text),
			COALESCE(account_email, ''),
			COALESCE(platform, ''),
			COALESCE(account_type, ''),
			COALESCE(plan_type, ''),
			COALESCE(lifecycle_stage, 'archived')
		FROM account_lifecycle_profiles
		WHERE account_id = $1
	`, targetID).Scan(&t.ID, &t.Name, &t.Subtitle, &t.Platform, &t.AccountType, &t.PlanType, &t.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve archived account target: %w", err)
	}
	t.Archived = true
	return &t, nil
}

func (r *costYieldRepository) listItemsByEntryIDs(ctx context.Context, entryIDs []int64) (map[int64][]service.CostLedgerItem, error) {
	out := make(map[int64][]service.CostLedgerItem, len(entryIDs))
	if len(entryIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(entryIDs))
	args := make([]any, len(entryIDs))
	for i, id := range entryIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf(`
		SELECT
			id, entry_id, category, label, input_currency,
			amount_cny, amount_usd, exchange_rate,
			scope_type, scope_id, scope_name, note, sort_order,
			created_at, updated_at
		FROM cost_ledger_items
		WHERE entry_id IN (%s)
		ORDER BY entry_id ASC, sort_order ASC, id ASC
	`, strings.Join(placeholders, ","))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list cost ledger items: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var item service.CostLedgerItem
		var scopeID sql.NullInt64
		if scanErr := rows.Scan(
			&item.ID, &item.EntryID, &item.Category, &item.Label, &item.InputCurrency,
			&item.AmountCNY, &item.AmountUSD, &item.ExchangeRate,
			&item.ScopeType, &scopeID, &item.ScopeName, &item.Note, &item.SortOrder,
			&item.CreatedAt, &item.UpdatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan cost ledger item: %w", scanErr)
		}
		if scopeID.Valid {
			v := scopeID.Int64
			item.ScopeID = &v
		}
		out[item.EntryID] = append(out[item.EntryID], item)
	}
	return out, rows.Err()
}

func insertLedgerItemsTx(ctx context.Context, tx *sql.Tx, entryID int64, items []service.CostLedgerItem) error {
	for i, item := range items {
		var scopeID any
		if item.ScopeID != nil {
			scopeID = *item.ScopeID
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO cost_ledger_items (
				entry_id, category, label, input_currency,
				amount_cny, amount_usd, exchange_rate,
				scope_type, scope_id, scope_name, note, sort_order
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		`,
			entryID, item.Category, item.Label, item.InputCurrency,
			item.AmountCNY, item.AmountUSD, item.ExchangeRate,
			item.ScopeType, scopeID, item.ScopeName, item.Note, i,
		)
		if err != nil {
			return fmt.Errorf("insert cost ledger item %d: %w", i, err)
		}
	}
	return nil
}

func formatAPIKeySubtitle(userEmail, groupName, rawKey string) string {
	parts := make([]string, 0, 3)
	if masked := maskAPIKeyPreview(rawKey); masked != "" {
		parts = append(parts, masked)
	}
	if strings.TrimSpace(groupName) != "" {
		parts = append(parts, strings.TrimSpace(groupName))
	}
	if strings.TrimSpace(userEmail) != "" {
		parts = append(parts, strings.TrimSpace(userEmail))
	}
	return strings.Join(parts, " · ")
}

func maskAPIKeyPreview(raw string) string {
	k := strings.TrimSpace(raw)
	if len(k) <= 10 {
		return k
	}
	return k[:6] + "..." + k[len(k)-4:]
}
