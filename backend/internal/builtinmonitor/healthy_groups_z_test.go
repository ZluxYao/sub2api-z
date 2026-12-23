package builtinmonitor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

type probeRoundTripFunc func(*http.Request) (*http.Response, error)

func (f probeRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestBuiltinProbeUsesNativeAPIKeyTransportAndFallback(t *testing.T) {
	t.Run("native Responses API Key probe passes real prompt and reasoning", func(t *testing.T) {
		svc := New()
		called := false
		svc.builtinMode = true
		svc.builtinOpts.DoNativeAPIKeyProbe = func(ctx context.Context, accountID int64, model, reasoning, instructions, prompt string) (*http.Response, error) {
			called = true
			if accountID != 219 || model != "gpt-6.3-astra" || reasoning != "xhigh" || prompt != "tibo-probe-question" {
				t.Fatalf("unexpected probe args: id=%d model=%q reasoning=%q prompt=%q", accountID, model, reasoning, prompt)
			}
			if !strings.Contains(instructions, "Answer the user's test question") {
				t.Fatalf("expected probe instructions, got %q", instructions)
			}
			sse := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"EXPECTED_OK\"}\n\n" +
				"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"EXPECTED_OK\"}]}]}}\n\n"
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(sse)),
			}, nil
		}

		res := svc.probe(context.Background(), nil, Account{ID: 219, AccountType: "apikey", Name: "000 https://ztoken.app"}, Config{
			Model:          "gpt-6.3-astra",
			Reasoning:      "xhigh",
			TimeoutSeconds: 15,
		}, TestCase{
			ID:        "tibo",
			Name:      "tibo探针",
			Prompt:    "tibo-probe-question",
			Expected:  "EXPECTED_OK",
			MatchMode: "contains",
		})
		if !called {
			t.Fatalf("expected DoNativeAPIKeyProbe to be called")
		}
		if res.Status != "pass" || res.Answer != "EXPECTED_OK" {
			t.Fatalf("expected pass with EXPECTED_OK, got status=%q answer=%q detail=%q msg=%q", res.Status, res.Answer, res.Detail, res.Message)
		}
	})

	t.Run("fallback to admin account test for Chat Completions-only accounts", func(t *testing.T) {
		var captured struct {
			ModelID string `json:"model_id"`
			Prompt  string `json:"prompt"`
		}
		svc := New()
		svc.builtinMode = true
		svc.adminVerifyURL = "http://127.0.0.1:8080/api/v1/admin/plugins"
		svc.adminClient = &http.Client{
			Transport: probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/api/v1/admin/accounts/220/test" {
					return &http.Response{
						StatusCode: http.StatusNotFound,
						Body:       io.NopCloser(strings.NewReader("not found")),
					}, nil
				}
				_ = json.NewDecoder(r.Body).Decode(&captured)
				sse := "data: {\"type\":\"content\",\"text\":\"FALLBACK_OK\"}\n\n" +
					"data: {\"type\":\"test_complete\",\"success\":true}\n\n"
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(sse)),
				}, nil
			}),
		}
		svc.builtinOpts.ResolveAdminCredential = func(context.Context) string { return "admin-test-key" }
		svc.builtinOpts.DoNativeAPIKeyProbe = func(context.Context, int64, string, string, string, string) (*http.Response, error) {
			return nil, ErrFallbackAdminAccountTest
		}

		res := svc.probe(context.Background(), nil, Account{ID: 220, AccountType: "apikey", Name: "cc-only"}, Config{
			Model:          "gpt-5.4",
			Reasoning:      "high",
			TimeoutSeconds: 15,
		}, TestCase{
			ID:        "tibo",
			Name:      "tibo探针",
			Prompt:    "cc-probe-question",
			Expected:  "FALLBACK_OK",
			MatchMode: "contains",
		})
		if res.Status != "pass" || res.Answer != "FALLBACK_OK" {
			t.Fatalf("expected fallback pass, got status=%q answer=%q detail=%q msg=%q", res.Status, res.Answer, res.Detail, res.Message)
		}
		if captured.ModelID != "gpt-5.4" || !strings.Contains(captured.Prompt, "cc-probe-question") {
			t.Fatalf("unexpected fallback payload: %+v", captured)
		}
	})
}

func TestBuiltinProbeUsesNativeOAuthTransport(t *testing.T) {
	svc := New()
	called := false
	svc.builtinMode = true
	svc.builtinOpts.DoNativeOAuthProbe = func(ctx context.Context, accountID int64, model, reasoning, instructions, prompt string) (*http.Response, error) {
		called = true
		if accountID != 42 || model != "gpt-5.4" || reasoning != "medium" || prompt != "ciallo" {
			t.Fatalf("unexpected probe args: id=%d model=%q reasoning=%q prompt=%q", accountID, model, reasoning, prompt)
		}
		sse := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Ciallo～(∠・ω< )⌒\"}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"Ciallo～(∠・ω< )⌒\"}]}]}}\n\n"
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(sse)),
		}, nil
	}
	cfg := DefaultConfig()
	cfg.Model = "gpt-5.4"
	cfg.Reasoning = "medium"
	test := TestCase{
		ID:        "ciallo",
		Name:      "Ciallo 暗号",
		Enabled:   true,
		Prompt:    "ciallo",
		Expected:  "(∠・ω< )",
		MatchMode: "contains",
	}
	res := svc.probe(context.Background(), nil, Account{ID: 42, Name: "test-oauth"}, cfg, test)
	if !called {
		t.Fatalf("expected DoNativeOAuthProbe to be invoked in built-in mode")
	}
	if res.Status != "pass" {
		t.Fatalf("probe status = %q (msg=%q detail=%q), want pass", res.Status, res.Message, res.Detail)
	}
}

func TestAccountHealthyGroupsDispatchAndFallback(t *testing.T) {
	rule := &NamingRule{
		Channels: map[string]int64{
			channelNormal: 10,
			channelReview: 20,
			channelDown:   30,
		},
		Carry: map[string][]int64{
			channelNormal: {11, 12},
			channelReview: {21},
			channelDown:   {31},
		},
		Format: "{通道码}{档位码} {套餐} {邮箱}",
		Tiers: map[string]NamingTier{
			"pro500": {Code: "1", Label: "pro500"},
			"pro200": {Code: "2", Label: "pro200"},
			"pro100": {Code: "3", Label: "pro100"},
			"plus":   {Code: "4", Label: "plus"},
			"team":   {Code: "0", Label: "team"},
			"go":     {Code: "5", Label: "go"},
			"free":   {Code: "6", Label: "free"},
		},
	}

	// 1. Default fallback (no custom healthy groups): normal -> review -> down -> normal.
	got := rule.channelGroupsForAccount([]int64{10, 11, 12, 99}, channelReview, nil)
	if !reflect.DeepEqual(got, []int64{20, 21, 99}) {
		t.Fatalf("default normal->review = %v, want [20 21 99]", got)
	}
	got = rule.channelGroupsForAccount(got, channelDown, nil)
	if !reflect.DeepEqual(got, []int64{30, 31, 99}) {
		t.Fatalf("default review->down = %v, want [30 31 99]", got)
	}
	got = rule.channelGroupsForAccount(got, channelNormal, nil)
	if !reflect.DeepEqual(got, []int64{10, 11, 12, 99}) {
		t.Fatalf("default down->normal = %v, want [10 11 12 99]", got)
	}

	// 2. Per-account custom healthy groups [50, 51] + unrelated group 99:
	//    normal -> review -> down -> normal restores [50, 51, 99] without pulling in default [10, 11, 12].
	custom := []int64{50, 51}
	code, ok := rule.channelCodeForAccount([]int64{50, 51, 99}, custom)
	if !ok || code != channelNormal {
		t.Fatalf("channelCodeForAccount(custom normal) = (%q, %v), want (%q, true)", code, ok, channelNormal)
	}
	got = rule.channelGroupsForAccount([]int64{50, 51, 99}, channelReview, custom)
	if !reflect.DeepEqual(got, []int64{20, 21, 99}) {
		t.Fatalf("custom normal->review = %v, want [20 21 99]", got)
	}
	if code, ok := rule.channelCodeForAccount(got, custom); !ok || code != channelReview {
		t.Fatalf("channelCodeForAccount(review) = (%q, %v), want (%q, true)", code, ok, channelReview)
	}
	got = rule.channelGroupsForAccount(got, channelDown, custom)
	if !reflect.DeepEqual(got, []int64{30, 31, 99}) {
		t.Fatalf("custom review->down = %v, want [30 31 99]", got)
	}
	if code, ok := rule.channelCodeForAccount(got, custom); !ok || code != channelDown {
		t.Fatalf("channelCodeForAccount(down) = (%q, %v), want (%q, true)", code, ok, channelDown)
	}
	got = rule.channelGroupsForAccount(got, channelNormal, custom)
	if !reflect.DeepEqual(got, []int64{50, 51, 99}) {
		t.Fatalf("custom down->normal = %v, want [50 51 99]", got)
	}
}

func TestParseConfigValidatesAccountHealthyGroups(t *testing.T) {
	base := DefaultConfig()
	base.Naming = &NamingRule{
		Channels: map[string]int64{"0": 10, "1": 20, "2": 30},
		Format:   "{通道码}{档位码} {套餐} {邮箱}",
		Tiers: map[string]NamingTier{
			"pro500": {Code: "1", Label: "pro500"},
			"pro200": {Code: "2", Label: "pro200"},
			"pro100": {Code: "3", Label: "pro100"},
			"plus":   {Code: "4", Label: "plus"},
			"team":   {Code: "0", Label: "team"},
			"go":     {Code: "5", Label: "go"},
			"free":   {Code: "6", Label: "free"},
		},
	}

	// Valid config normalizes and sorts IDs, drops empty slices.
	base.AccountHealthyGroups = map[string][]int64{
		"101": {52, 50, 52},
		"102": {},
	}
	raw, _ := json.Marshal(base)
	cfg, err := parseConfig(raw)
	if err != nil {
		t.Fatalf("valid AccountHealthyGroups rejected: %v", err)
	}
	if !reflect.DeepEqual(cfg.healthyGroupsFor(101), []int64{50, 52}) {
		t.Fatalf("normalized healthyGroupsFor(101) = %v, want [50 52]", cfg.healthyGroupsFor(101))
	}
	if cfg.healthyGroupsFor(102) != nil {
		t.Fatalf("empty healthyGroupsFor(102) = %v, want nil", cfg.healthyGroupsFor(102))
	}

	// Reject binding degraded channel "2" as healthy group.
	base.AccountHealthyGroups = map[string][]int64{
		"101": {50, 30},
	}
	raw, _ = json.Marshal(base)
	if _, err := parseConfig(raw); err == nil {
		t.Fatalf("expected error when binding degraded channel group 30 as healthy group")
	}

	// Reject binding mild channel "1" as healthy group.
	base.AccountHealthyGroups = map[string][]int64{
		"101": {20},
	}
	raw, _ = json.Marshal(base)
	if _, err := parseConfig(raw); err == nil {
		t.Fatalf("expected error when binding mild channel group 20 as healthy group")
	}
}

func TestQuotaExhaustedSkipsProbeAt99Percent(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	// 5h = 100% with future reset -> skip probe & disallow dispatch probe
	meta100, _ := json.Marshal(map[string]any{
		"Extra": map[string]any{
			"codex_5h_used_percent":  100.0,
			"codex_5h_reset_at":      now.Add(3 * time.Hour).Format(time.RFC3339),
			"codex_7d_used_percent":  88.0,
			"codex_usage_updated_at": now.Add(-5 * time.Minute).Format(time.RFC3339),
		},
	})
	if ok, msg := quotaExhaustedForProbe(meta100, now); !ok || msg == "" {
		t.Fatalf("expected 5h=100%% future reset to be exhausted, got (%v, %q)", ok, msg)
	}
	if dispatchProbeAllowed(meta100, now) {
		t.Fatalf("expected dispatchProbeAllowed=false when 5h=100%%")
	}

	// 5h = 99.5% with reset_after_seconds in future -> skip probe
	meta99, _ := json.Marshal(map[string]any{
		"Extra": map[string]any{
			"codex_5h_used_percent":        99.5,
			"codex_5h_reset_after_seconds": 7200,
			"codex_usage_updated_at":       now.Add(-10 * time.Minute).Format(time.RFC3339),
		},
	})
	if ok, _ := quotaExhaustedForProbe(meta99, now); !ok {
		t.Fatalf("expected 5h=99.5%% with future reset_after_seconds to be exhausted")
	}

	// 5h = 100% but reset_at already in the past -> resume probing!
	metaExpiredWindow, _ := json.Marshal(map[string]any{
		"Extra": map[string]any{
			"codex_5h_used_percent":  100.0,
			"codex_5h_reset_at":      now.Add(-5 * time.Minute).Format(time.RFC3339),
			"codex_usage_updated_at": now.Add(-4 * time.Hour).Format(time.RFC3339),
		},
	})
	if ok, _ := quotaExhaustedForProbe(metaExpiredWindow, now); ok {
		t.Fatalf("expected elapsed 5h reset window to resume probing")
	}
	if !dispatchProbeAllowed(metaExpiredWindow, now) {
		t.Fatalf("expected dispatchProbeAllowed=true after 5h window reset")
	}

	// 5h = 50%, 7d = 88% -> normal probing allowed
	metaNormal, _ := json.Marshal(map[string]any{
		"Extra": map[string]any{
			"codex_5h_used_percent":  50.0,
			"codex_7d_used_percent":  88.0,
			"codex_usage_updated_at": now.Add(-5 * time.Minute).Format(time.RFC3339),
		},
	})
	if ok, _ := quotaExhaustedForProbe(metaNormal, now); ok {
		t.Fatalf("expected 5h=50%%/7d=88%% to allow probing")
	}
	if !dispatchProbeAllowed(metaNormal, now) {
		t.Fatalf("expected dispatchProbeAllowed=true for 5h=50%%/7d=88%%")
	}
}
