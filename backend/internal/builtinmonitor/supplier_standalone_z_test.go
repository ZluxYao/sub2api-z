package builtinmonitor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	"google.golang.org/grpc"
)

type memHostKV struct {
	pluginv1.HostServiceClient
	mu   sync.Mutex
	data map[string][]byte
}

func newMemHostKV() *memHostKV {
	return &memHostKV{data: map[string][]byte{}}
}

func (m *memHostKV) KVGet(_ context.Context, in *pluginv1.KVGetRequest, _ ...grpc.CallOption) (*pluginv1.KVGetResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[in.Namespace+"/"+in.Key]
	if !ok {
		return &pluginv1.KVGetResponse{Found: false}, nil
	}
	return &pluginv1.KVGetResponse{Found: true, Value: append([]byte(nil), v...)}, nil
}

func (m *memHostKV) KVSet(_ context.Context, in *pluginv1.KVSetRequest, _ ...grpc.CallOption) (*pluginv1.KVSetResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[in.Namespace+"/"+in.Key] = append([]byte(nil), in.Value...)
	return &pluginv1.KVSetResponse{}, nil
}

func TestStandaloneSupplierValidationAndMigration(t *testing.T) {
	ownPool := SupplierConfig{
		ID:         "0123456789abcdef0123456789abcdef",
		Kind:       supplierKindStandalone,
		OwnPool:    true,
		Origin:     "http://127.0.0.1:8317",
		Name:       "CPR 自有号池",
		Interval:   10,
		ErrorLimit: 20,
		Recover:    3,
		Channels: []SupplierChannel{
			{KeyID: 101, Account: 101, Name: "CPR Pro 池"},
		},
	}
	list := []SupplierConfig{ownPool}
	migrateSuppliers(list)
	if list[0].Channels[0].Legacy {
		t.Fatalf("standalone channel with limit=0 must not be marked legacy")
	}
	if err := validateSuppliers(list); err != nil {
		t.Fatalf("expected valid standalone own-pool supplier, got %v", err)
	}
	if list[0].Channels[0].effectiveMixMode(list[0]) != supplierMixOwn {
		t.Fatalf("expected own_pool default mix mode to be %q", supplierMixOwn)
	}

	extStandalone := SupplierConfig{
		ID:         "fedcba9876543210fedcba9876543210",
		Kind:       supplierKindStandalone,
		OwnPool:    false,
		Origin:     "https://relay.example.com/v1",
		Name:       "外部纯 Key 渠道",
		Interval:   10,
		CostRate:   0.35,
		ErrorLimit: 20,
		Recover:    3,
		Channels: []SupplierChannel{
			{KeyID: 102, Account: 102, Name: "主通道", MixMode: supplierMixAuto, CostRate: 0.30},
		},
	}
	if err := validateSuppliers([]SupplierConfig{ownPool, extStandalone}); err != nil {
		t.Fatalf("expected valid combined standalone suppliers, got %v", err)
	}
	if cr := extStandalone.Channels[0].standaloneCostRate(extStandalone); cr == nil || *cr != 0.30 {
		t.Fatalf("expected per-channel cost rate 0.30, got %v", cr)
	}
	if cr := ownPool.Channels[0].standaloneCostRate(ownPool); cr != nil {
		t.Fatalf("expected nil cost rate for own_pool, got %v", *cr)
	}

	// Duplicate local account across suppliers must fail.
	dup := extStandalone
	dup.Channels = []SupplierChannel{{KeyID: 101, Account: 101, Name: "冲突"}}
	if err := validateSuppliers([]SupplierConfig{ownPool, dup}); err == nil {
		t.Fatalf("expected error for duplicate local account binding")
	}

	// Invalid mix_mode must fail.
	badMode := ownPool
	badMode.Channels = []SupplierChannel{{KeyID: 101, Account: 101, Name: "坏档位", MixMode: "turbo"}}
	if err := validateSuppliers([]SupplierConfig{badMode}); err == nil {
		t.Fatalf("expected error for invalid mix_mode")
	}
}

func TestStandaloneSupplierCollectRouteMixAndProfit(t *testing.T) {
	var mu sync.Mutex
	priorities := map[int64]int{101: 50, 102: 10}
	schedulable := map[int64]bool{101: true, 102: true}

	svc := New()
	svc.builtinMode = true
	svc.adminVerifyURL = "http://127.0.0.1:8080/api/v1/admin/plugins"
	svc.adminClient = &http.Client{
		Transport: probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			jsonResp := func(v any) *http.Response {
				b, _ := json.Marshal(map[string]any{"code": 0, "data": v})
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(string(b))),
				}
			}
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/settings":
				return jsonResp(map[string]any{"payment_balance_recharge_multiplier": 1.0}), nil
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/payment/plans":
				return jsonResp([]any{}), nil
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/dashboard/groups":
				return jsonResp(map[string]any{"groups": []any{}}), nil
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/ops/upstream-errors":
				return jsonResp(map[string]any{"items": []any{}, "pages": 1, "total": 0}), nil
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/usage":
				return jsonResp(map[string]any{"items": []any{}}), nil
			case r.Method == http.MethodGet && r.URL.Path == "/api/v1/admin/usage/stats":
				return jsonResp(map[string]any{
					"total_requests":              int64(40),
					"total_input_tokens":          int64(1000),
					"total_cache_creation_tokens": int64(0),
					"total_cache_read_tokens":     int64(9000),
					"total_cost":                  10.0,
					"total_actual_cost":           10.0,
					"total_account_cost":          10.0,
					"average_duration_ms":         1200.0,
				}), nil
			case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/admin/accounts/"):
				var id int64
				if strings.HasSuffix(r.URL.Path, "/101") {
					id = 101
				} else {
					id = 102
				}
				mu.Lock()
				pr, sc := priorities[id], schedulable[id]
				mu.Unlock()
				return jsonResp(map[string]any{
					"id":          id,
					"name":        "CPR Pool",
					"platform":    "openai",
					"type":        "apikey",
					"status":      "active",
					"group_ids":   []int64{1, 2},
					"schedulable": sc,
					"concurrency": 20,
					"priority":    pr,
					"credentials": map[string]any{"base_url": "http://127.0.0.1:8317/v1"},
				}), nil
			case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/admin/accounts/"):
				var id int64
				if strings.HasSuffix(r.URL.Path, "/101") {
					id = 101
				} else {
					id = 102
				}
				var body struct {
					Priority int `json:"priority"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				mu.Lock()
				priorities[id] = body.Priority
				sc := schedulable[id]
				mu.Unlock()
				return jsonResp(map[string]any{
					"id":          id,
					"platform":    "openai",
					"type":        "apikey",
					"status":      "active",
					"schedulable": sc,
					"priority":    body.Priority,
					"credentials": map[string]any{"base_url": "http://127.0.0.1:8317/v1"},
				}), nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			}
		}),
	}
	var savedRaw []byte
	svc.builtinOpts.SaveConfig = func(_ context.Context, raw []byte) error {
		savedRaw = append([]byte(nil), raw...)
		return nil
	}
	kv := newMemHostKV()
	svc.host = kv

	ownSup := SupplierConfig{
		ID:         "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Kind:       supplierKindStandalone,
		OwnPool:    true,
		Origin:     "http://127.0.0.1:8317",
		Name:       "CPR 自有号池",
		Interval:   10,
		ErrorLimit: 20,
		Recover:    3,
		Channels:   []SupplierChannel{{KeyID: 101, Account: 101, Name: "CPR Pro"}},
	}
	extSup := SupplierConfig{
		ID:         "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		Kind:       supplierKindStandalone,
		OwnPool:    false,
		Origin:     "https://relay.example.com",
		Name:       "外部纯 Key",
		Interval:   10,
		CostRate:   0.4,
		ErrorLimit: 20,
		Recover:    3,
		Channels:   []SupplierChannel{{KeyID: 102, Account: 102, Name: "外部通道"}},
	}
	mixCfg := defaultSupplierMix()
	mixCfg.Enabled = true
	if svc.config.Dispatch == nil {
		d := defaultDispatch()
		svc.config.Dispatch = &d
	}
	svc.config.Dispatch.AdminKey = "test-admin"
	svc.config.Suppliers = []SupplierConfig{ownSup, extSup}
	svc.config.SupplierMix = &mixCfg

	// 1. Collect reports without any external sub2api login.
	ownReport, err := svc.collectSupplier(context.Background(), kv, ownSup, "test-admin", "refresh")
	if err != nil {
		t.Fatalf("collect own standalone supplier failed: %v", err)
	}
	ownRow := ownReport.Channels[101]
	if ownRow == nil || ownRow.LocalCache == nil || ownRow.LocalCache.Rate == nil || *ownRow.LocalCache.Rate != 90 {
		t.Fatalf("expected 90%% local cache rate, got %+v", ownRow)
	}
	if ownRow.CostRate != nil {
		t.Fatalf("own_pool must not have external CostRate, got %v", *ownRow.CostRate)
	}
	if len(ownRow.Bills) != 1 || ownRow.Bills[0].Cost != nil || ownRow.Bills[0].Income == nil || *ownRow.Bills[0].Income != 10 {
		t.Fatalf("unexpected own_pool bill: %+v", ownRow.Bills)
	}

	extReport, err := svc.collectSupplier(context.Background(), kv, extSup, "test-admin", "refresh")
	if err != nil {
		t.Fatalf("collect external standalone supplier failed: %v", err)
	}
	extRow := extReport.Channels[102]
	if extRow == nil || extRow.CostRate == nil || *extRow.CostRate != 0.4 {
		t.Fatalf("expected external fixed CostRate 0.4, got %+v", extRow)
	}
	if len(extRow.Bills) != 1 || extRow.Bills[0].Cost == nil || *extRow.Bills[0].Cost != 4.0 || extRow.Bills[0].Profit == nil || *extRow.Bills[0].Profit != 6.0 {
		t.Fatalf("expected cost=4.0 profit=6.0, got %+v", extRow.Bills)
	}

	// 2. Route channel: own_pool matches localhost URL, ignores group mismatch, skips out-of-funds trip.
	on := true
	now := time.Now()
	svc.suppliers.funds = map[int64]supplierFundsMark{101: {At: now.Add(time.Second), Reason: "insufficient_quota"}}
	pool := map[int64]supplyAccount{
		101: {ID: 101, Platform: "openai", Type: "apikey", Status: "active", Groups: []int64{99}, Schedulable: &on, Concurrency: 20, Priority: 50, Credentials: struct {
			URL    string         `json:"base_url"`
			Plan   string         `json:"plan_type"`
			Models map[string]any `json:"model_mapping"`
			Pool   bool           `json:"pool_mode"`
		}{URL: "http://127.0.0.1:8317/v1"}},
		102: {ID: 102, Platform: "openai", Type: "apikey", Status: "active", Groups: []int64{1}, Schedulable: &on, Concurrency: 10, Priority: 10, Credentials: struct {
			URL    string         `json:"base_url"`
			Plan   string         `json:"plan_type"`
			Models map[string]any `json:"model_mapping"`
			Pool   bool           `json:"pool_mode"`
		}{URL: "https://relay.example.com/v1"}},
	}
	route101 := svc.routeChannel(context.Background(), kv, "test-admin", ownSup, ownSup.Channels[0], pool, ownRow, nil, now)
	if route101.Warning != "" || route101.Open || route101.State != "调度中" {
		t.Fatalf("expected own_pool channel to be active without funds trip, got %+v", route101)
	}
	route102 := svc.routeChannel(context.Background(), kv, "test-admin", extSup, extSup.Channels[0], pool, extRow, nil, now)

	// 3. Mix channels: own_pool defaults to "own" -> writes priority 10 immediately when mix is enabled.
	out := map[int64]supplierRoute{101: route101, 102: route102}
	rows := map[int64]*supplierChannelReport{101: ownRow, 102: extRow}
	stamps := map[string]time.Time{ownSup.ID: now, extSup.ID: now}
	sum := svc.mixChannels(context.Background(), kv, "test-admin", mixCfg, svc.config.Suppliers, pool, rows, stamps, out, now)
	if priorities[101] != mixCfg.Own {
		t.Fatalf("expected own_pool default tier to write priority %d, got %d", mixCfg.Own, priorities[101])
	}
	if sum.OwnPoolTotal != 1 || sum.OwnPoolAtOwn != 1 {
		t.Fatalf("expected OwnPoolTotal=1 OwnPoolAtOwn=1, got %+v", sum)
	}

	// 4. Switch own_pool to "ahead" tier -> immediately updates priority to mix.Ahead (5) and persists mix_mode.
	res, err := svc.setChannelMixMode(context.Background(), kv, ownSup.ID, 101, supplierMixAhead)
	if err != nil {
		t.Fatalf("setChannelMixMode ahead failed: %v", err)
	}
	if res.Mode != supplierMixAhead || res.Priority != mixCfg.Ahead || priorities[101] != mixCfg.Ahead {
		t.Fatalf("expected ahead priority %d, got res=%+v stored=%d", mixCfg.Ahead, res, priorities[101])
	}
	if len(savedRaw) == 0 || !strings.Contains(string(savedRaw), `"mix_mode":"ahead"`) {
		t.Fatalf("expected mix_mode to be persisted in config, got %s", string(savedRaw))
	}

	// 5. Real profit excludes own_pool from external supplier cost and includes external standalone cost.
	svc.suppliers.jobs = map[string]*supplierJob{
		ownSup.ID: {report: ownReport},
		extSup.ID: {report: extReport},
	}
	today := time.Date(now.In(supplierZone).Year(), now.In(supplierZone).Month(), now.In(supplierZone).Day(), 0, 0, 0, 0, supplierZone)
	pr := profitReport{}
	daily := map[string]*profitDay{supplierDay(today): {Day: supplierDay(today)}}
	extIDs := svc.profitSupplier([]time.Time{today}, &pr, daily)
	if len(extIDs) != 1 || extIDs[0] != 102 {
		t.Fatalf("expected only external standalone account 102 in external profit IDs, got %v", extIDs)
	}
	if pr.Supplier.Channels != 1 || pr.Supplier.Missing != 0 || pr.Supplier.Cost == nil || *pr.Supplier.Cost != 4.0 {
		t.Fatalf("unexpected profit supplier summary: %+v", pr.Supplier)
	}
}

func TestStandaloneSupplierProbeRoutesToNativeAPIKeyProbe(t *testing.T) {
	svc := New()
	svc.builtinMode = true
	called := false
	svc.builtinOpts.DoNativeAPIKeyProbe = func(_ context.Context, accountID int64, model, reasoning, _, prompt string) (*http.Response, error) {
		called = true
		if accountID != 301 || model != "gpt-5.4" || prompt != "standalone-probe" {
			t.Fatalf("unexpected args: id=%d model=%q prompt=%q", accountID, model, prompt)
		}
		sse := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"OK_CPR\"}\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"OK_CPR\"}]}]}}\n\n"
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(sse)),
		}, nil
	}
	svc.config.Suppliers = []SupplierConfig{{
		ID:       "cccccccccccccccccccccccccccccccc",
		Kind:     supplierKindStandalone,
		OwnPool:  true,
		Name:     "CPR",
		Interval: 10,
		Channels: []SupplierChannel{{KeyID: 301, Account: 301, Name: "CPR Main"}},
	}}
	accs := svc.supplierAccountsLocked()
	if len(accs) != 1 || !accs[0].isAPIKey() || accs[0].Supplier == nil || !accs[0].Supplier.Standalone || !accs[0].Supplier.OwnPool {
		t.Fatalf("expected standalone apikey supplier account, got %+v", accs)
	}
	res := svc.probe(context.Background(), nil, accs[0], Config{Model: "gpt-5.4", Reasoning: "high", TimeoutSeconds: 10}, TestCase{
		ID: "q1", Name: "探针", Prompt: "standalone-probe", Expected: "OK_CPR", MatchMode: "contains",
	})
	if !called || res.Status != "pass" || res.Answer != "OK_CPR" {
		t.Fatalf("expected native API Key probe to pass for standalone supplier, called=%v res=%+v", called, res)
	}
}

func TestSub2APISupplierAllowsLocalGroupChangesWithoutWarning(t *testing.T) {
	svc := New()
	kv := newMemHostKV()
	svc.host = kv
	on := true
	now := time.Now()
	p := SupplierConfig{
		ID:         "dddddddddddddddddddddddddddddddd",
		Origin:     "https://upstream.example.com",
		Session:    "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		Name:       "上游站点",
		Interval:   10,
		ErrorLimit: 20,
		Recover:    3,
		Channels: []SupplierChannel{
			{KeyID: 16419, GroupID: 235, Account: 501, Name: "gpt", Groups: []int64{1, 2}, Limit: 25},
		},
	}
	pool := map[int64]supplyAccount{
		501: {
			ID: 501, Platform: "openai", Type: "apikey", Status: "active",
			Groups: []int64{1, 2, 10, 11, 12}, Schedulable: &on, Concurrency: 25, Priority: 5,
			Credentials: struct {
				URL    string         `json:"base_url"`
				Plan   string         `json:"plan_type"`
				Models map[string]any `json:"model_mapping"`
				Pool   bool           `json:"pool_mode"`
			}{URL: "https://upstream.example.com"},
		},
	}
	route := svc.routeChannel(context.Background(), kv, "admin-key", p, p.Channels[0], pool, nil, nil, now)
	if route.Warning != "" || route.State != "调度中" {
		t.Fatalf("expected sub2api supplier to tolerate group changes without warning, got %+v", route)
	}

	// Changing base_url must still trigger warning.
	accChanged := pool[501]
	accChanged.Credentials.URL = "https://other.example.com"
	pool[501] = accChanged
	warnRoute := svc.routeChannel(context.Background(), kv, "admin-key", p, p.Channels[0], pool, nil, nil, now)
	if warnRoute.Warning == "" {
		t.Fatalf("expected base_url mismatch to still trigger warning, got %+v", warnRoute)
	}
}

func TestValidateSupplierGroupsReportsExactReasonsAndArchivedConfig(t *testing.T) {
	svc := New()
	svc.builtinMode = true
	svc.adminVerifyURL = "http://127.0.0.1:8080/api/v1/admin/plugins"
	svc.adminClient = &http.Client{
		Transport: probeRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.URL.Path != "/api/v1/admin/groups/all" {
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
			}
			b, _ := json.Marshal(map[string]any{
				"code": 0,
				"data": []map[string]any{
					{"id": 1, "name": "体验版 纯Pro", "platform": "openai", "status": "active", "require_oauth_only": false},
					{"id": 2, "name": "停用旧组", "platform": "openai", "status": "inactive", "require_oauth_only": false},
					{"id": 3, "name": "纯OAuth专享", "platform": "openai", "status": "active", "require_oauth_only": true},
					{"id": 4, "name": "Claude专用", "platform": "anthropic", "status": "active", "require_oauth_only": false},
				},
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(string(b))),
			}, nil
		}),
	}

	if err := svc.validateSupplierGroups(context.Background(), "admin-key", []int64{1}); err != nil {
		t.Fatalf("expected valid active openai non-oauth group to pass, got %v", err)
	}
	err := svc.validateSupplierGroups(context.Background(), "admin-key", []int64{1, 2, 3, 4, 56})
	if err == nil {
		t.Fatalf("expected invalid groups to return detailed error")
	}
	for _, want := range []string{"「停用旧组」（已停用）", "「纯OAuth专享」（仅限 OAuth，不允许 API Key）", "「Claude专用」（非 OpenAI 分组）", "已删除分组 #56"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("expected error %q to contain %q", err.Error(), want)
		}
	}

	// Archived flag round-trip & validation on both sub2api and standalone suppliers.
	archivedSub := SupplierConfig{
		ID:         "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
		Origin:     "https://upstream.example.com",
		Session:    "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		Name:       "备用供应商",
		Interval:   10,
		Paused:     true,
		Archived:   true,
		ErrorLimit: 20,
		Recover:    3,
		Channels:   []SupplierChannel{{KeyID: 1, GroupID: 2, Account: 901, Name: "gpt", Groups: []int64{1}, Limit: 5}},
	}
	archivedSolo := SupplierConfig{
		ID:         "ffffffffffffffffffffffffffffffff",
		Kind:       supplierKindStandalone,
		OwnPool:    false,
		Name:       "备用纯Key",
		Interval:   10,
		Archived:   true,
		ErrorLimit: 20,
		Recover:    3,
		Channels:   []SupplierChannel{{KeyID: 902, Account: 902, Name: "key"}},
	}
	if err := validateSuppliers([]SupplierConfig{archivedSub, archivedSolo}); err != nil {
		t.Fatalf("expected archived suppliers to pass validation, got %v", err)
	}
	raw, err := json.Marshal(archivedSub)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var decoded SupplierConfig
	if err := json.Unmarshal(raw, &decoded); err != nil || !decoded.Archived {
		t.Fatalf("expected archived=true to survive JSON round-trip, err=%v decoded=%+v", err, decoded)
	}
}
