package builtinmonitor

import (
	"errors"
	"math"
	"regexp"
)

// QuotaStatsConfig drives the page header summary only: account counts and the
// 7-day quota of the normal channel. The plugin never acts on it.
type QuotaStatsConfig struct {
	CountBy string `json:"count_by"` // channel or verdict
	// PlanQuota: assumed 7-day maximum per plan tier in USD; missing = not set.
	PlanQuota map[string]float64 `json:"plan_quota,omitempty"`
	// Estimate: use 7-day account cost ÷ used share once more than 3 % is used.
	Estimate bool `json:"estimate"`
	// UseLimit: remaining quota stops at each account's 7-day auto-pause threshold.
	UseLimit bool `json:"use_limit"`
}

func (q *QuotaStatsConfig) validate() error {
	if q == nil {
		return nil
	}
	if q.CountBy != "channel" && q.CountBy != "verdict" {
		return errors.New("额度统计：账号划分方式无效")
	}
	known := map[string]bool{}
	for _, k := range namingTierKeys {
		known[k] = true
	}
	for plan, v := range q.PlanQuota {
		if !known[plan] || math.IsNaN(v) || v <= 0 || v > 1e6 {
			return errors.New("额度统计：套餐无效或 7 天额度不在 0–1000000 美元之间")
		}
	}
	return nil
}

var modelOrderKey = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,39}$`)

// validateModelOrder checks the per-model concurrency sort keywords.
func validateModelOrder(list []string) error {
	if len(list) > 30 {
		return errors.New("模型排序最多 30 个关键词")
	}
	seen := map[string]bool{}
	for _, k := range list {
		if !modelOrderKey.MatchString(k) || seen[k] {
			return errors.New("模型排序：关键词须为 1–40 个小写字母、数字或 . _ -，且不能重复")
		}
		seen[k] = true
	}
	return nil
}
