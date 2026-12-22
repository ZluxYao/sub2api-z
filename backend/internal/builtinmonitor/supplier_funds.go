package builtinmonitor

import (
	"fmt"
	"strings"
	"time"
)

// An upstream that has run out of money answers every request with an error
// (sub2api: 403 INSUFFICIENT_BALANCE). That is not a quality signal: the
// channel stops until it is topped up, and these errors stay out of the
// error rate so they cannot keep a topped-up channel stopped or behind.
var supplierFundsMarks = []string{
	"insufficient_balance", "insufficient balance", "insufficient account balance",
	"insufficient_quota", "quota_exhausted", "quota exhausted", "spend_limit_exceeded",
	"subscription_expired", "subscription has expired",
	"daily_limit_exceeded", "weekly_limit_exceeded", "monthly_limit_exceeded",
	"余额不足", "额度已用完", "额度不足", "订阅已过期",
}

func supplierOutOfFunds(status int, text string) bool {
	if status != 0 && (status < 400 || status >= 500) {
		return false
	}
	text = strings.ToLower(text)
	for _, m := range supplierFundsMarks {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

// A check of a channel account that hit an out-of-funds answer.
type supplierFundsMark struct {
	At     time.Time
	Reason string
}

// supplierFundsSeen records an out-of-funds answer from a check of a channel
// account; the next routing pass (about 15 s) stops the channel.
func (s *Service) supplierFundsSeen(id int64, r Result) {
	if r.HTTPStatus < 400 || !supplierOutOfFunds(r.HTTPStatus, r.Detail+" "+r.Message+" "+r.ResponsePreview) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.suppliers.accounts {
		if a.ID == id && a.Supplier != nil {
			if s.suppliers.funds == nil {
				s.suppliers.funds = map[int64]supplierFundsMark{}
			}
			s.suppliers.funds[id] = supplierFundsMark{At: time.Now(), Reason: clip(fmt.Sprintf("检测返回 HTTP %d · %s", r.HTTPStatus, r.Detail), 200)}
			return
		}
	}
}

func (s *Service) supplierFundsState(id int64, supplier string) (mark supplierFundsMark, balance *float64, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mark = s.suppliers.funds[id]
	if j := s.suppliers.jobs[supplier]; j != nil && j.report != nil {
		balance, at = j.report.Balance, j.report.At
	} else if r := s.suppliers.last[supplier]; r != nil {
		balance, at = r.Balance, r.At
	}
	return
}

// fundsVerdict decides the out-of-funds stop of one channel. trip is the
// reason to stop; back is the reason a stopped channel may run again: the
// supplier balance went up after the stop, or a check passed after it.
func (b *supplierBreaker) fundsVerdict(mark supplierFundsMark, errs *supplierErrors, balance *float64, balanceAt time.Time, rounds []SyncRound) (trip, back string) {
	if b.open() {
		if b.Kind != supplierKindFunds {
			return "", ""
		}
		if balance != nil && b.Funds != nil && balanceAt.After(b.Since) && *balance > *b.Funds+0.005 {
			return "", fmt.Sprintf("上游余额从 $%.2f 增至 $%.2f", *b.Funds, *balance)
		}
		for _, t := range rounds {
			if t.At.After(b.Since) && (t.Result == "normal" || t.Result == "wobble") {
				return "", "停调后检测通过"
			}
		}
		return "", ""
	}
	switch {
	case mark.At.After(b.Changed):
		return "上游余额不足 · " + mark.Reason, ""
	case errs != nil && errs.Funds >= supplierFundsErrors:
		return fmt.Sprintf("上游余额不足 · 近 %d 分钟用户请求中 %d 次返回余额或额度不足", max(1, int(errs.Until.Sub(errs.Since).Minutes())), errs.Funds), ""
	}
	return "", ""
}

const (
	supplierKindFunds = "funds"
	// Upstream log entries needed; one failed check is enough on its own.
	supplierFundsErrors = 2
)
