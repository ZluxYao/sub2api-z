package builtinmonitor

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// Per-run test outcomes exported to the account manager. One check run that
// includes verdict questions is one round: any verdict question wrong makes it
// degraded; all verdict questions correct makes it normal, or wobble when an
// observe-only question was answered wrong. Runs without a decisive answer
// (timeouts, errors, skipped) are not rounds. The manager decides how many
// rounds change its status; the plugin only reports them.
const (
	roundsNamespace = "rounds"
	roundsKeep      = 20
	roundsExport    = 10
)

type SyncRound struct {
	At     time.Time `json:"at"`
	Result string    `json:"result"` // normal, wobble or degraded
	Source string    `json:"source,omitempty"`
	// Legacy rounds are rebuilt from per-question history recorded before
	// v0.5.25: each verdict answer counts as one round and wobble is unknown.
	Legacy bool `json:"legacy,omitempty"`
}

func roundResult(tests []TestCase, results []Result, wobble bool) string {
	if len(tests) == 0 {
		return ""
	}
	passed := 0
	for _, r := range results {
		switch r.Status {
		case "wrong":
			return "degraded"
		case "pass":
			passed++
		}
	}
	if passed != len(tests) {
		return ""
	}
	if wobble {
		return "wobble"
	}
	return "normal"
}

// recordRound stores one run outcome whether or not automatic dispatch is on.
func (s *Service) recordRound(id int64, source string, tests []TestCase, results []Result, wobble bool) {
	result := roundResult(tests, results, wobble)
	if result == "" || source == "connection" {
		return
	}
	s.roundsMu.Lock()
	defer s.roundsMu.Unlock()
	s.mu.Lock()
	round := SyncRound{At: time.Now().UTC(), Result: result, Source: source}
	rounds := append(append([]SyncRound{}, s.rounds[id]...), round)
	if len(rounds) > roundsKeep {
		rounds = rounds[len(rounds)-roundsKeep:]
	}
	s.rounds[id] = rounds
	timeline := s.appendTimelineLocked(id, round.At, round.Result)
	host := s.host
	onRound := s.builtinOpts.OnRoundRecorded
	s.mu.Unlock()
	if onRound != nil {
		model := ""
		for _, r := range results {
			if r.Model != "" {
				model = r.Model
				break
			}
		}
		go onRound(id, round, append([]Result(nil), results...), model)
	}
	if host == nil {
		return
	}
	s.persistTimeline(host, id, timeline)
	data, _ := json.Marshal(rounds)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := host.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: roundsNamespace, Key: strconv.FormatInt(id, 10), Value: data}); err != nil {
		s.logDiag("warn", "rounds", "保存账号 #"+strconv.FormatInt(id, 10)+" 的检测轮次失败（内存中仍保留）", err.Error())
	}
}

// loadRounds reads stored rounds once per account; refresh calls it with the history.
func (s *Service) loadRounds(ctx context.Context, host pluginv1.HostServiceClient, id int64) {
	s.mu.Lock()
	_, loaded := s.rounds[id]
	s.mu.Unlock()
	if loaded {
		return
	}
	v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: roundsNamespace, Key: strconv.FormatInt(id, 10)})
	if err != nil {
		return // retried on the next refresh
	}
	rounds := []SyncRound{}
	if v.GetFound() && json.Unmarshal(v.Value, &rounds) != nil {
		rounds = []SyncRound{}
	}
	if len(rounds) > roundsKeep {
		rounds = rounds[len(rounds)-roundsKeep:]
	}
	s.mu.Lock()
	if _, exists := s.rounds[id]; !exists {
		s.rounds[id] = rounds
	}
	s.mu.Unlock()
}

// syncRoundsLocked returns up to roundsExport rounds, newest first.
func (s *Service) syncRoundsLocked(a Account) []SyncRound {
	rounds := s.rounds[a.ID]
	if len(rounds) == 0 {
		rounds = s.legacyRoundsLocked(a)
	}
	out := []SyncRound{}
	for i := len(rounds) - 1; i >= 0 && len(out) < roundsExport; i-- {
		out = append(out, rounds[i])
	}
	return out
}

func (s *Service) legacyRoundsLocked(a Account) []SyncRound {
	ac := s.config.accountConfig(a.ID, a.owners()...)
	suites := map[string]bool{}
	for _, t := range s.config.QuestionBank {
		if t.Judge == judgeVerdict {
			suites[ac.suiteID(t)] = true
			suites[s.config.suiteID(t)] = true
		}
	}
	out := []SyncRound{}
	for _, r := range s.histories[a.ID] {
		if !suites[r.Suite] || (r.Status != "pass" && r.Status != "wrong") {
			continue
		}
		result := "normal"
		if r.Status == "wrong" {
			result = "degraded"
		}
		out = append(out, SyncRound{At: r.At.UTC(), Result: result, Legacy: true})
	}
	return out
}
