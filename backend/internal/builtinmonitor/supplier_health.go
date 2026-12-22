package builtinmonitor

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Error-rate evidence needs enough failures from more than one end user, so a
// single caller sending broken requests cannot stop a channel.
const (
	supplierErrorWindow = time.Hour
	supplierMinErrors   = 5
	supplierMinUsers    = 2
	supplierMinCache    = 20
	supplierStrikes     = 3
)

type supplierErrors struct {
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	Total   int64     `json:"total"`
	Errors  int       `json:"errors"`
	Users   int       `json:"users"`
	Server  int       `json:"server"`
	Limited int       `json:"limited"`
	Timeout int       `json:"timeout"`
	Other   int       `json:"other"`
	// Out-of-funds answers: counted apart and never part of the error rate.
	Funds int      `json:"funds,omitempty"`
	Rate  *float64 `json:"rate"`
}

func (e *supplierErrors) add(status int, msg string) {
	e.Errors++
	switch {
	case status == 429:
		e.Limited++
	case status == 408 || status == 504 || strings.Contains(strings.ToLower(msg), "timeout") || strings.Contains(strings.ToLower(msg), "deadline exceeded") || strings.Contains(msg, "超时"):
		e.Timeout++
	case status >= 500 && status <= 599:
		e.Server++
	default:
		e.Other++
	}
}
func (e *supplierErrors) finish(success int64) {
	e.Total = success + int64(e.Errors)
	if e.Total > 0 {
		e.Rate = supplierNum(100 * float64(e.Errors) / float64(e.Total))
	}
}

// One cumulative local request count per sync. Differences give a rolling
// window, since the official usage summary only accepts whole days.
type supplierUsageMark struct {
	At       time.Time `json:"at"`
	Day      string    `json:"day"`
	Requests int64     `json:"requests"`
}

// windowStart picks the base mark for about the last hour. It never reaches
// before midnight or the latest breaker change. ok is false until a usable
// base exists.
func windowStart(marks []supplierUsageMark, now, changed time.Time) (time.Time, int64, bool) {
	day := supplierDay(now)
	midnight, _ := time.ParseInLocation(time.DateOnly, day, supplierZone)
	start := now.Add(-supplierErrorWindow)
	if !changed.After(midnight) && !midnight.Before(start) {
		return midnight, 0, true
	}
	var best *supplierUsageMark
	for i := range marks {
		m := &marks[i]
		if m.Day != day || m.At.After(now) || m.At.Before(changed) {
			continue
		}
		if !m.At.After(start) {
			if best == nil || best.At.After(start) || m.At.After(best.At) {
				best = m
			}
		} else if best == nil || best.At.After(start) && m.At.Before(best.At) {
			best = m
		}
	}
	if best == nil {
		return time.Time{}, 0, false
	}
	return best.At, best.Requests, true
}

// The local account's usage includes wallet and subscription requests. Plugin
// tests go straight to the supplier, so they only appear on the upstream bill.
type supplierCache struct {
	Account  int64    `json:"account_id"`
	Day      string   `json:"day"`
	Requests int64    `json:"requests"`
	Rate     *float64 `json:"rate,omitempty"`
}

// Upstream errors of the local account in the rolling window. The official
// list already keeps only provider-side failures, including retried attempts.
func (s *Service) supplierErrorWindow(ctx context.Context, key string, id int64, row *supplierChannelReport, changed, now time.Time) *supplierErrors {
	if key == "" || id <= 0 {
		return nil
	}
	day := supplierDay(now)
	var stats supplierStats
	if s.adminCall(ctx, key, "GET", fmt.Sprintf("/admin/usage/stats?account_id=%d&timezone=Asia%%2FShanghai&start_date=%s&end_date=%s", id, day, day), nil, &stats) != nil || stats.Requests == nil || *stats.Requests < 0 {
		return nil
	}
	// Today's cache rate is usable even before the first error window exists.
	row.LocalCache = &supplierCache{Account: id, Day: day, Requests: *stats.Requests, Rate: stats.cacheRate()}
	since, base, ok := windowStart(row.Usage, now, changed)
	marks := []supplierUsageMark{{At: now, Day: day, Requests: *stats.Requests}}
	for _, m := range row.Usage {
		if m.Day == day && now.Sub(m.At) <= 3*supplierErrorWindow && len(marks) < 40 {
			marks = append(marks, m)
		}
	}
	row.Usage = marks
	if !ok || *stats.Requests < base {
		return nil
	}
	q := url.Values{"start_time": {since.UTC().Format(time.RFC3339Nano)}, "end_time": {now.UTC().Format(time.RFC3339Nano)}, "view": {"all"}, "account_id": {strconv.FormatInt(id, 10)}, "page_size": {"100"}, "platform": {"openai"}}
	e := &supplierErrors{Since: since, Until: now}
	users := map[int64]bool{}
	for page := 1; page <= 20; page++ {
		q.Set("page", strconv.Itoa(page))
		var data struct {
			Items []struct {
				upstreamRow
				UserID         *int64 `json:"user_id"`
				UpstreamStatus int    `json:"upstream_status_code"`
			} `json:"items"`
			Pages int `json:"pages"`
			Total int `json:"total"`
		}
		if s.adminCall(ctx, key, "GET", "/admin/ops/upstream-errors?"+q.Encode(), nil, &data) != nil || data.Items == nil {
			return nil
		}
		for _, v := range data.Items {
			if v.AccountID == nil || *v.AccountID != id {
				return nil
			}
			if v.UpstreamStatus >= 400 {
				v.StatusCode = v.UpstreamStatus
			}
			text := v.Message + " " + v.Code + " " + v.ErrorCode
			if supplierOutOfFunds(v.StatusCode, text) {
				e.Funds++
				continue
			}
			if v.UserID != nil && *v.UserID > 0 {
				users[*v.UserID] = true
			}
			e.add(v.StatusCode, text)
		}
		if page >= data.Pages {
			if data.Total > 0 && e.Errors+e.Funds != data.Total {
				return nil
			}
			e.Users = len(users)
			e.finish(*stats.Requests - base)
			return e
		}
	}
	return nil
}

type supplierEvent struct {
	At      time.Time `json:"at"`
	Channel string    `json:"channel"`
	Action  string    `json:"action"`
	Reason  string    `json:"reason"`
}

// Breaker state of one channel. Since is set only while the plugin itself
// keeps the local account stopped; manual stops are never reopened.
type supplierBreaker struct {
	Since     time.Time         `json:"since"`
	Changed   time.Time         `json:"changed"`
	Reason    string            `json:"reason"`
	LastProbe time.Time         `json:"last_probe"`
	Strikes   int               `json:"strikes"`
	Normal    int               `json:"normal"`
	Samples   map[string]string `json:"samples"`
	Bad       map[string]int    `json:"bad"`
	Events    []supplierEvent   `json:"events"`
	Settings  string            `json:"settings"`
	// Kind of an open stop: "funds" waits for a top-up, empty is quality.
	Kind  string   `json:"kind,omitempty"`
	Funds *float64 `json:"funds,omitempty"` // supplier balance when stopped for funds
}

func holdKey(p SupplierConfig, ch SupplierChannel) string {
	return fmt.Sprintf("hold.%s.%d.%d", p.ID, ch.KeyID, ch.Account)
}
func (b *supplierBreaker) log(now time.Time, ch SupplierChannel, what, why string) {
	b.Events = append([]supplierEvent{{now, ch.Name, what, why}}, b.Events...)
	if len(b.Events) > 60 {
		b.Events = b.Events[:60]
	}
}
func (b *supplierBreaker) open() bool { return !b.Since.IsZero() }

// observe consumes fresh evidence and returns the reason to trip, or ok=true
// when an open breaker has seen enough consecutive normal rounds. Rounds are
// the account detection rounds of the channel's local account, oldest first.
func (b *supplierBreaker) observe(p SupplierConfig, ch SupplierChannel, rounds []SyncRound, row *supplierChannelReport, now time.Time) (trip string, ok bool) {
	sig := fmt.Sprint(p.ErrorLimit, p.CacheFloor, p.Recover, ch.Policy, ch.Models, ch.Mapping)
	if ch.BaseURL != "" {
		sig += "|" + supplierResponsesURL(ch.BaseURL)
	}
	if b.Settings != sig || b.Bad == nil || b.Samples == nil {
		b.Bad = map[string]int{}
		b.Samples = map[string]string{}
		if b.Settings != sig {
			b.Strikes, b.Normal = 0, 0
		}
		b.Settings = sig
	}
	for _, t := range rounds {
		if !t.At.After(b.LastProbe) {
			continue
		}
		b.LastProbe = t.At
		switch t.Result {
		case "degraded":
			b.Strikes++
			b.Normal = 0
		case "normal", "wobble":
			// Like account dispatch: verdict questions decide; a wrong
			// observe-only answer is a wobble, still a normal round.
			b.Strikes = 0
			if b.open() {
				b.Normal++
			}
		}
	}
	if b.Strikes >= supplierStrikes {
		trip = fmt.Sprintf("连续 %d 轮降智（含复测）", b.Strikes)
	}
	if row == nil {
		row = &supplierChannelReport{}
	}
	if e := row.Errors; e != nil && e.Rate != nil {
		stamp := e.Since.UTC().Format(time.RFC3339) + "/" + strconv.FormatInt(e.Total, 10) + "/" + strconv.Itoa(e.Errors)
		if b.Samples["errors"] != stamp {
			b.Samples["errors"] = stamp
			if *e.Rate >= p.ErrorLimit && e.Errors >= supplierMinErrors && e.Users >= supplierMinUsers {
				b.Bad["errors"]++
			} else {
				b.Bad["errors"] = 0
			}
		}
		if b.Bad["errors"] >= 2 && trip == "" {
			trip = fmt.Sprintf("近 1 小时上游报错率 %.1f%%（%d 次 · %d 个用户），连续 2 次同步超过 %g%%", *e.Rate, e.Errors, e.Users, p.ErrorLimit)
		}
	}
	cache := row.LocalCache
	if p.CacheFloor > 0 && cache != nil && cache.Day == supplierDay(now) && cache.Account == ch.Account && cache.Requests >= supplierMinCache && cache.Rate != nil {
		// Never carry over an upstream-bill strike or a previous day's sample.
		prefix := "local/" + cache.Day + "/"
		if !strings.HasPrefix(b.Samples["cache"], prefix) {
			b.Bad["cache"] = 0
		}
		stamp := prefix + strconv.FormatInt(cache.Requests, 10)
		if b.Samples["cache"] != stamp {
			b.Samples["cache"] = stamp
			if *cache.Rate < p.CacheFloor {
				b.Bad["cache"]++
			} else {
				b.Bad["cache"] = 0
			}
		}
		if b.Bad["cache"] >= 2 && trip == "" {
			trip = fmt.Sprintf("今日本地缓存命中率 %.1f%%（%d 次请求），连续 2 次采样低于 %g%%", *cache.Rate, cache.Requests, p.CacheFloor)
		}
	} else {
		delete(b.Bad, "cache")
	}
	if b.open() {
		return "", b.Normal >= p.Recover
	}
	return trip, false
}

// reset clears the evidence after a state change. Stale samples from before
// the change must not trip the breaker again.
func (b *supplierBreaker) reset(now time.Time) {
	b.Changed = now
	b.Strikes = 0
	b.Normal = 0
	b.Bad = map[string]int{}
}
