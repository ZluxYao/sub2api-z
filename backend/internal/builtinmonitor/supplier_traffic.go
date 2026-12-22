package builtinmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// The original usage summary accepts calendar dates, not rolling hours.
// Read its dated log locally, exposing only counters to the supplier page.
// One batch is deliberately shorter than the standalone HTTP write deadline.
type trafficQuery struct {
	Start  int64          `json:"start"`
	End    int64          `json:"end"`
	Errors bool           `json:"errors"`
	Cursor *trafficCursor `json:"cursor,omitempty"`
}
type trafficCursor struct {
	Page   int       `json:"page"`
	Before time.Time `json:"before"`
	ID     int64     `json:"id,string"`
}
type trafficRecord struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"created_at"`
	Account  int64     `json:"account_id"`
	Group    int64     `json:"group_id"`
	Input    *int64    `json:"input_tokens"`
	Output   *int64    `json:"output_tokens"`
	Created  *int64    `json:"cache_creation_tokens"`
	Read     *int64    `json:"cache_read_tokens"`
	Cost     *float64  `json:"actual_cost"`
	First    int64     `json:"first_token_ms"`
	Duration int64     `json:"duration_ms"`
	Status   int       `json:"status_code"`
	Upstream int       `json:"upstream_status_code"`
}
type trafficBucket struct {
	Minute        int64   `json:"minute"`
	Account       int64   `json:"id"`
	Group         int64   `json:"group"`
	Count         int     `json:"n,omitempty"`
	Input         int64   `json:"input,omitempty"`
	Output        int64   `json:"output,omitempty"`
	Created       int64   `json:"created,omitempty"`
	Read          int64   `json:"read,omitempty"`
	MissingTokens bool    `json:"missingTokens,omitempty"`
	Cost          float64 `json:"actual,omitempty"`
	MissingCost   bool    `json:"missingCost,omitempty"`
	First         int64   `json:"first,omitempty"`
	FirstN        int     `json:"firstN,omitempty"`
	TPS           float64 `json:"tps,omitempty"`
	TPSN          int     `json:"tpsN,omitempty"`
	Errors        int     `json:"errors,omitempty"`
	E503          int     `json:"e503,omitempty"`
}
type trafficBatch struct {
	Buckets  []trafficBucket `json:"buckets"`
	Next     *trafficCursor  `json:"next,omitempty"`
	Disabled bool            `json:"disabled,omitempty"`
}

func (b *trafficBucket) add(row trafficRecord, failure bool) {
	if failure {
		b.Errors++
		if row.Upstream == 503 || row.Upstream < 400 && row.Status == 503 {
			b.E503++
		}
		return
	}
	b.Count++
	if row.Input == nil || row.Output == nil || row.Created == nil || row.Read == nil {
		b.MissingTokens = true
	} else {
		b.Input += *row.Input
		b.Output += *row.Output
		b.Created += *row.Created
		b.Read += *row.Read
	}
	if row.Cost != nil {
		b.Cost += *row.Cost
	} else {
		b.MissingCost = true
	}
	if row.First > 0 {
		b.First += row.First
		b.FirstN++
	}
	if row.Output != nil && *row.Output > 0 && row.Duration > 0 {
		b.TPS += float64(*row.Output) * 1000 / float64(row.Duration)
		b.TPSN++
	}
}

type trafficResponse struct {
	Code   int    `json:"code"`
	Reason string `json:"reason"`
	Data   struct {
		Items []trafficRecord `json:"items"`
		Page  int             `json:"page"`
		Pages int             `json:"pages"`
	} `json:"data"`
}

var errTrafficRead = errors.New("统计读取不完整，请刷新重试")

func (s *Service) trafficPage(ctx context.Context, authorization, path string) (*trafficResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.adminBase()+path, nil)
	if err != nil {
		return nil, errTrafficRead
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("X-Admin-UI-Request", "1")
	req.Header.Set("Accept", "application/json")
	resp, err := siteHTTP.Do(req)
	if err != nil {
		return nil, errTrafficRead
	}
	defer resp.Body.Close()
	var out trafficResponse
	if json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&out) != nil {
		return nil, errTrafficRead
	}
	if out.Reason == "OPS_DISABLED" {
		return &out, nil
	}
	if resp.StatusCode != 200 || out.Code != 0 || out.Data.Pages < 1 || out.Data.Items == nil {
		return nil, errTrafficRead
	}
	return &out, nil
}

func (s *Service) traffic(ctx context.Context, authorization string, q trafficQuery) (trafficBatch, error) {
	start, end := time.UnixMilli(q.Start), time.UnixMilli(q.End)
	result := trafficBatch{Buckets: []trafficBucket{}}
	if q.Start <= 0 || q.End <= q.Start || end.Sub(start) > 7*24*time.Hour || q.Start%60000 != 0 || q.End%60000 != 0 {
		return result, errors.New("统计时间范围无效")
	}
	cursor := trafficCursor{Page: 1, Before: end}
	if q.Cursor != nil {
		cursor = *q.Cursor
		if cursor.Page < 2 || cursor.Page > 10000 || cursor.Before.After(end) || cursor.Before.Before(start) || cursor.ID < 0 {
			return result, errTrafficRead
		}
	}
	query := url.Values{"sort_by": {"created_at"}, "sort_order": {"desc"}}
	path := "/admin/usage?"
	if q.Errors {
		path = "/admin/ops/upstream-errors?"
		query.Set("page_size", "500")
		query.Set("view", "all")
		query.Set("start_time", start.UTC().Format(time.RFC3339))
		query.Set("end_time", end.UTC().Format(time.RFC3339))
	} else {
		zone := time.FixedZone("Asia/Shanghai", 8*3600)
		query.Set("timezone", "Asia/Shanghai")
		query.Set("page_size", "1000")
		query.Set("start_date", start.In(zone).Format(time.DateOnly))
		query.Set("end_date", end.Add(-time.Millisecond).In(zone).Format(time.DateOnly))
	}
	indexes := map[[3]int64]int{}
	began := time.Now()
	for batch := 0; batch < 5 && time.Since(began) < 5*time.Second; batch++ {
		query.Set("page", strconv.Itoa(cursor.Page))
		reply, err := s.trafficPage(ctx, authorization, path+query.Encode())
		if err != nil {
			return trafficBatch{}, err
		}
		if reply.Reason == "OPS_DISABLED" && q.Errors {
			return trafficBatch{Disabled: true}, nil
		}
		data := reply.Data
		if data.Page != cursor.Page || len(data.Items) == 0 && data.Page < data.Pages {
			return trafficBatch{}, errTrafficRead
		}
		for _, r := range data.Items {
			if r.ID <= 0 || r.At.IsZero() {
				return trafficBatch{}, errTrafficRead
			}
			if r.At.Before(start) {
				return result, nil
			}
			// Both official feeds sort by (created_at DESC, id DESC). Inserts at
			// the head can shift an already counted record onto the next page.
			if r.At.After(cursor.Before) || r.At.Equal(cursor.Before) && r.ID >= cursor.ID {
				continue
			}
			cursor.Before, cursor.ID = r.At, r.ID
			minute := r.At.Truncate(time.Minute).UnixMilli()
			key := [3]int64{minute, r.Account, r.Group}
			i, ok := indexes[key]
			if !ok {
				i = len(result.Buckets)
				indexes[key] = i
				result.Buckets = append(result.Buckets, trafficBucket{Minute: minute, Account: r.Account, Group: r.Group})
			}
			result.Buckets[i].add(r, q.Errors)
		}
		if data.Page >= data.Pages {
			return result, nil
		}
		cursor.Page++
	}
	result.Next = &cursor
	return result, nil
}
