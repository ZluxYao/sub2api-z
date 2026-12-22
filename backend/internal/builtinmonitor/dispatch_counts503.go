package builtinmonitor

import (
	"fmt"
	"strings"
	"time"
)

type hit503 struct {
	At   time.Time
	Kind string
}
type count503 struct{ Other, Overloaded int }

func (c *DispatchConfig) counts503(kind string) bool {
	if kind == "overloaded" {
		return c.CountOverloaded503
	}
	return c.CountOther503
}

// Display totals survive successful retests. One bucket per second bounds memory
// independently of traffic volume; no new persistent state or KV keys are needed.
func (d *dispatcher) record503(id int64, at time.Time, kind string, cfg *DispatchConfig) {
	now := time.Now()
	d.recentCounts(id, now, cfg.WindowSeconds)
	if !at.After(now.Add(-time.Duration(cfg.WindowSeconds) * time.Second)) {
		return
	}
	if d.counts503[id] == nil {
		d.counts503[id] = map[int64]*count503{}
	}
	bucket := d.counts503[id][at.Unix()]
	if bucket == nil {
		bucket = &count503{}
		d.counts503[id][at.Unix()] = bucket
	}
	if kind == "overloaded" {
		bucket.Overloaded++
	} else {
		bucket.Other++
	}
	if cfg.counts503(kind) {
		d.addHit(id, at, kind)
	}
}

func (d *dispatcher) recentCounts(id int64, now time.Time, window int) (other, overloaded int) {
	for second, bucket := range d.counts503[id] {
		if second < now.Unix()-int64(window) {
			delete(d.counts503[id], second)
			continue
		}
		other += bucket.Other
		overloaded += bucket.Overloaded
	}
	if len(d.counts503[id]) == 0 {
		delete(d.counts503, id)
	}
	return
}

func hit503Summary(hits []hit503) string {
	other, overloaded := 0, 0
	for _, hit := range hits {
		if hit.Kind == "overloaded" {
			overloaded++
		} else {
			other++
		}
	}
	parts := []string{}
	if other > 0 {
		parts = append(parts, fmt.Sprintf("其他 503 %d 次", other))
	}
	if overloaded > 0 {
		parts = append(parts, fmt.Sprintf("过载 503 %d 次", overloaded))
	}
	return strings.Join(parts, "、")
}
