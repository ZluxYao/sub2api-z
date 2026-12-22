package builtinmonitor

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// Speed of a channel as local users see it: first token and output rate of
// the local account's requests, measured by the original gateway. Definitions
// follow the original ops dashboard: TTFT is the mean first_token_ms (streamed
// requests only record it); output TPS is output_tokens × 1000 ÷ duration_ms
// per request with output, averaged over requests.
type supplierSpeed struct {
	TTFT1h  *float64 `json:"ttft_1h,omitempty"`
	TTFT1hN int      `json:"ttft_1h_n"`
	TTFT1d  *float64 `json:"ttft_1d,omitempty"`
	TTFT1dN int      `json:"ttft_1d_n"`
	TPS1h   *float64 `json:"tps_1h,omitempty"`
	TPS1hN  int      `json:"tps_1h_n"`
	TPS1d   *float64 `json:"tps_1d,omitempty"`
	TPS1dN  int      `json:"tps_1d_n"`
	// Partial: a read in the last day hit the page limit, some requests are missing.
	Partial bool      `json:"partial,omitempty"`
	At      time.Time `json:"at"`
}

// Five-minute slots kept for a day; stored apart from the report so the page
// only receives the summary.
type supplierSpeedSlot struct {
	At   int64   `json:"t"`
	N    int     `json:"n"`
	Sum  int64   `json:"s"`
	TN   int     `json:"tn"`
	TSum float64 `json:"ts"`
}

type supplierSpeedLog struct {
	Account int64               `json:"account"`
	LastID  int64               `json:"last_id"`
	Partial time.Time           `json:"partial"` // latest read that hit the page limit
	Slots   []supplierSpeedSlot `json:"slots"`
}

const (
	supplierSpeedSlot5m  = int64(300)
	supplierSpeedPage    = 200
	supplierSpeedMaxPage = 10
)

func speedKey(p SupplierConfig, ch SupplierChannel) string {
	return fmt.Sprintf("speed.%s.%d", p.ID, ch.KeyID)
}

func (l *supplierSpeedLog) add(at time.Time, first, duration *int, output int) {
	t := at.Unix() / supplierSpeedSlot5m * supplierSpeedSlot5m
	i := len(l.Slots) - 1
	for i >= 0 && l.Slots[i].At > t {
		i--
	}
	if i < 0 || l.Slots[i].At != t {
		l.Slots = append(l.Slots, supplierSpeedSlot{})
		copy(l.Slots[i+2:], l.Slots[i+1:])
		l.Slots[i+1] = supplierSpeedSlot{At: t}
		i++
	}
	s := &l.Slots[i]
	if first != nil && *first > 0 {
		s.N++
		s.Sum += int64(*first)
	}
	if duration != nil && *duration > 0 && output > 0 {
		s.TN++
		s.TSum += float64(output) * 1000 / float64(*duration)
	}
}

func (l *supplierSpeedLog) summary(now time.Time) *supplierSpeed {
	out := &supplierSpeed{At: now, Partial: !l.Partial.IsZero() && now.Sub(l.Partial) < 24*time.Hour}
	hour := now.Add(-time.Hour).Unix()
	var sum1h, sum1d int64
	var tps1h, tps1d float64
	for _, s := range l.Slots {
		sum1d += s.Sum
		out.TTFT1dN += s.N
		tps1d += s.TSum
		out.TPS1dN += s.TN
		if s.At+supplierSpeedSlot5m > hour {
			sum1h += s.Sum
			out.TTFT1hN += s.N
			tps1h += s.TSum
			out.TPS1hN += s.TN
		}
	}
	avg := func(sum float64, n int) *float64 {
		if n == 0 {
			return nil
		}
		return supplierNum(sum / float64(n))
	}
	out.TTFT1h, out.TTFT1d = avg(float64(sum1h), out.TTFT1hN), avg(float64(sum1d), out.TTFT1dN)
	out.TPS1h, out.TPS1d = avg(tps1h, out.TPS1hN), avg(tps1d, out.TPS1dN)
	return out
}

// supplierSpeedSync reads the local account's requests that are new since the
// last sync (newest first, at most 2 000 per sync) and returns the summary.
func (s *Service) supplierSpeedSync(ctx context.Context, h pluginv1.HostServiceClient, admin string, p SupplierConfig, ch SupplierChannel, now time.Time) (*supplierSpeed, error) {
	if admin == "" || ch.Account == 0 {
		return nil, nil
	}
	var l supplierSpeedLog
	if err := readSupplierKV(ctx, h, speedKey(p, ch), &l); err != nil {
		return nil, err
	}
	if l.Account != ch.Account {
		l = supplierSpeedLog{Account: ch.Account}
	}
	cutoff := now.Add(-24 * time.Hour)
	type item struct {
		ID       int64     `json:"id"`
		Account  int64     `json:"account_id"`
		Output   int       `json:"output_tokens"`
		Duration *int      `json:"duration_ms"`
		First    *int      `json:"first_token_ms"`
		Created  time.Time `json:"created_at"`
	}
	latest := l.LastID
	done := false
	for page := 1; page <= supplierSpeedMaxPage && !done; page++ {
		q := url.Values{
			"account_id": {strconv.FormatInt(ch.Account, 10)}, "page": {strconv.Itoa(page)}, "page_size": {strconv.Itoa(supplierSpeedPage)},
			"sort_by": {"created_at"}, "sort_order": {"desc"}, "exact_total": {"false"},
			"timezone": {"Asia/Shanghai"}, "start_date": {supplierDay(cutoff)},
		}
		var data struct {
			Items []item `json:"items"`
		}
		if err := s.adminCall(ctx, admin, http.MethodGet, "/admin/usage?"+q.Encode(), nil, &data); err != nil {
			return nil, err
		}
		for _, v := range data.Items {
			if v.Account != ch.Account {
				return nil, fmt.Errorf("本地用量未按账号 #%d 返回", ch.Account)
			}
			// Rows come newest first; a page reaching known or expired rows is the last.
			if v.ID <= l.LastID || v.Created.Before(cutoff) {
				done = true
				continue
			}
			latest = max(latest, v.ID)
			l.add(v.Created, v.First, v.Duration, v.Output)
		}
		if len(data.Items) < supplierSpeedPage {
			done = true
		}
		if !done && page == supplierSpeedMaxPage {
			l.Partial = now
		}
	}
	l.LastID = latest
	keep := cutoff.Unix() / supplierSpeedSlot5m * supplierSpeedSlot5m
	for len(l.Slots) > 0 && l.Slots[0].At < keep {
		l.Slots = l.Slots[1:]
	}
	if err := writeSupplierKV(ctx, h, speedKey(p, ch), l); err != nil {
		return nil, err
	}
	return l.summary(now), nil
}
