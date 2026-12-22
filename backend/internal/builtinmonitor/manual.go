package builtinmonitor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type ManualRequest struct {
	ID         string   `json:"request_id"`
	AccountID  int64    `json:"account_id"`
	Mode       string   `json:"mode"`
	Model      string   `json:"model,omitempty"`
	Prompt     string   `json:"prompt,omitempty"`
	ProfileIDs []string `json:"profile_ids,omitempty"`
}
type ManualResult struct {
	Mode   string `json:"mode"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Result Result `json:"result"`
}
type ManualJob struct {
	ID                string         `json:"id"`
	AccountID         int64          `json:"account_id"`
	Mode              string         `json:"mode"`
	Status            string         `json:"status"`
	Total             int            `json:"total"`
	Completed         int            `json:"completed"`
	Results           []ManualResult `json:"results"`
	Error             string         `json:"error,omitempty"`
	StartedAt         time.Time      `json:"started_at"`
	FinishedAt        time.Time      `json:"finished_at,omitempty"`
	QueuePosition     int            `json:"queue_position"`
	WaitingForAccount bool           `json:"waiting_for_account,omitempty"`
	Added             int            `json:"added"`
	batches           []manualBatch
	cancel            context.CancelFunc
}

// Validate the existing administrator session against a fixed local host URL.
// Never accept a host, verification URL or OAuth credential from the browser.
func (s *Service) verifyAdmin(r *http.Request) int {
	token := r.Header.Get("X-Account-Monitor-Authorization")
	if !strings.HasPrefix(token, "Bearer ") || len(token) < 8 || len(token) > 16384 {
		return 401
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host != r.Host || (u.Scheme != "https" && u.Scheme != "http") {
			return 403
		}
	}
	endpoint := s.adminVerifyURL
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8080/api/v1/admin/plugins"
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		return 503
	}
	req.Header.Set("Authorization", token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Admin-UI-Request", "1")
	client := s.adminClient
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect refused") }}
	}
	response, err := client.Do(req)
	if err != nil {
		return 503
	}
	defer response.Body.Close()
	if response.StatusCode == 401 || response.StatusCode == 403 {
		return response.StatusCode
	}
	if response.StatusCode != 200 {
		return 503
	}
	var envelope struct {
		Code int `json:"code"`
		Data []struct {
			Key string `json:"plugin_key"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1024*1024)).Decode(&envelope) != nil || envelope.Code != 0 {
		return 503
	}
	if s.builtinMode {
		return 0
	}
	for _, plugin := range envelope.Data {
		if plugin.Key == ID {
			return 0
		}
	}
	return 403
}

func (s *Service) webHandler() http.Handler {
	static := WebHandler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, WebPath+"api/") {
			static.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fail := func(code int, message string) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
		}
		if r.Method != "GET" && r.Method != "POST" && !(s.builtinMode && r.Method == "PUT") {
			fail(405, "不支持的请求方法")
			return
		}
		// The documented OpenResty block proxies `$uri`, which drops the query
		// string. The page repeats its query parameters in this header so range
		// filters (503 统计, 日志) still arrive; a real query string wins.
		if raw := r.Header.Get("X-Account-Monitor-Query"); raw != "" && r.URL.RawQuery == "" {
			if _, err := url.ParseQuery(raw); err != nil || len(raw) > 1024 {
				fail(400, "请求参数无效")
				return
			}
			r.URL.RawQuery = raw
		}
		if path := strings.TrimPrefix(r.URL.Path, WebPath+"api/"); strings.HasPrefix(path, "sync/") {
			s.serveSync(w, r, path, fail)
			return
		} else if strings.HasPrefix(path, "fp-capture/") {
			s.serveFingerprintCaptureProbe(w, r, path, fail)
			return
		}
		if code := s.verifyAdmin(r); code != 0 {
			message := "需要原版管理员登录"
			if code == 503 {
				message = "无法向本机 8080 的原版后台验证管理员会话，请检查后台服务"
			}
			fail(code, message)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, WebPath+"api/")
		if s.serveBuiltinAPI(w, r, path, fail) {
			return
		}
		if path == "suppliers" || strings.HasPrefix(path, "suppliers/") {
			s.serveSuppliers(w, r, path, fail)
			return
		}
		if path == "runs" && r.Method == "POST" {
			var request ManualRequest
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
				fail(400, "测试参数无效")
				return
			}
			job, err := s.startManualFreshWithAuth(r.Context(), request, r.Header.Get("X-Account-Monitor-Authorization"))
			if err != nil {
				fail(409, err.Error())
				return
			}
			_ = json.NewEncoder(w).Encode(job)
			return
		}
		parts := strings.Split(path, "/")
		if path == "diagnostics" && r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(s.diagnostics())
			return
		}
		if len(parts) == 2 && parts[0] == "timeline" && r.Method == "GET" {
			id, err := strconv.ParseInt(parts[1], 10, 64)
			if err != nil || id == 0 {
				fail(400, "账号 ID 无效")
				return
			}
			view, ok := s.fullTimeline(id)
			if !ok {
				fail(404, "账号不在当前目录中")
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"timeline": view})
			return
		}
		if path == "context503" || strings.HasPrefix(path, "context503/") {
			s.serveContext503(w, r, path, fail)
			return
		}
		if path == "fingerprint" || strings.HasPrefix(path, "fingerprint/") {
			s.serveFingerprint(w, r, path, fail)
			return
		}
		if strings.HasPrefix(path, "oauth/") {
			if s.builtinMode {
				// sub2api-z: 内置模式禁用旧插件独立 OAuth 入口，避免走异构指纹与主网关分裂
				fail(http.StatusGone, "内置模式请使用主站原生 OpenAI OAuth 授权入口")
				return
			}
			s.serveOAuth(w, r, path, fail)
			return
		}
		if path == "who503" && r.Method == "GET" {
			q := r.URL.Query()
			view, err := s.who503Query(r.Context(), q.Get("from"), q.Get("to"))
			if err != nil {
				code := 503
				if err == errInvalidRange {
					code = 400
				}
				fail(code, err.Error())
				return
			}
			_ = json.NewEncoder(w).Encode(view)
			return
		}
		if path == "dispatch/events" && r.Method == "GET" {
			accountID, _ := strconv.ParseInt(r.URL.Query().Get("account_id"), 10, 64)
			_ = json.NewEncoder(w).Encode(map[string]any{"events": s.dispatchEvents(accountID, 300)})
			return
		}
		if len(parts) == 2 && parts[0] == "dispatch" && r.Method == "POST" {
			id, err := strconv.ParseInt(parts[1], 10, 64)
			// Either the handling mode (auto / manual) or, in status mode, the status.
			var body struct {
				Mode   string `json:"mode"`
				Status string `json:"status"`
			}
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
			decoder.DisallowUnknownFields()
			if err != nil || id <= 0 || decoder.Decode(&body) != nil || (body.Mode == "") == (body.Status == "") {
				fail(400, "调度参数无效")
				return
			}
			// The account may just have been moved in the account dialog.
			if !s.refresh(r.Context()) {
				fail(503, "无法读取最新账号目录，请稍后重试")
				return
			}
			// The administrator already used the host switch. Only confirm the fresh directory.
			if body.Mode == "confirm" {
				if s.isStopped(id) {
					fail(409, "原版调度开关尚未同步")
					return
				}
				s.saveStops()
				_ = json.NewEncoder(w).Encode(map[string]bool{"confirmed": true})
				return
			}
			if body.Status != "" {
				change, err := s.setDispatchStatus(id, body.Status)
				if err != nil {
					fail(409, err.Error())
					return
				}
				_ = json.NewEncoder(w).Encode(change)
				return
			}
			view, err := s.setDispatchMode(id, body.Mode)
			if err != nil {
				fail(409, err.Error())
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"dispatch": view})
			return
		}
		if (len(parts) == 2 || len(parts) == 3) && parts[0] == "logs" && r.Method == "GET" {
			s.serveRunLog(w, r, parts, fail)
			return
		}
		if len(parts) == 3 && parts[0] == "history" && r.Method == "GET" {
			accountID, err := strconv.ParseInt(parts[1], 10, 64)
			if err != nil || accountID == 0 || len(parts[2]) != 16 {
				fail(400, "历史记录参数无效")
				return
			}
			s.mu.Lock()
			var results []Result
			for _, account := range s.monitoredLocked() {
				if account.ID != accountID {
					continue
				}
				for _, result := range s.histories[accountID] {
					if result.historyGroup() == parts[2] || result.Suite == parts[2] {
						results = append(results, result)
					}
				}
				break
			}
			s.mu.Unlock()
			if len(results) == 0 {
				fail(404, "没有这道题的历史记录")
				return
			}
			_ = json.NewEncoder(w).Encode(results)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if path == "runs/cancel-all" && r.Method == "POST" {
			for _, job := range s.manualJobs {
				s.cancelManualLocked(job)
			}
			s.pumpManualLocked()
			_ = json.NewEncoder(w).Encode(map[string]bool{"cancelled": true})
			return
		}
		if len(parts) == 3 && parts[0] == "runs" && parts[1] == "account" && r.Method == "GET" {
			id, err := strconv.ParseInt(parts[2], 10, 64)
			if err != nil || id == 0 {
				fail(400, "账号 ID 无效")
				return
			}
			if id < 0 {
				if _, ok := s.config.siteChannel(id); !ok {
					fail(404, "本站检测通道已移除")
					return
				}
			}
			if job := s.manualJobs[id]; job != nil {
				_ = json.NewEncoder(w).Encode(s.manualViewLocked(job))
			} else {
				_ = json.NewEncoder(w).Encode(ManualJob{AccountID: id, Status: "idle", Results: []ManualResult{}})
			}
			return
		}
		if len(parts) < 2 || parts[0] != "runs" {
			fail(404, "接口不存在")
			return
		}
		submission, ok := s.manualRequests[parts[1]]
		if !ok {
			fail(404, "本次测试记录已失效，请重新发起")
			return
		}
		job := submission.job
		if len(parts) == 3 && parts[2] == "cancel" && r.Method == "POST" {
			// Cancel the account's latest task, including all appended questions.
			if current := s.manualJobs[job.AccountID]; current != nil {
				job = current
			}
			s.cancelManualLocked(job)
			s.pumpManualLocked()
			_ = json.NewEncoder(w).Encode(s.manualViewLocked(job))
			return
		}
		if len(parts) == 2 && r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(s.manualViewLocked(job))
			return
		}
		fail(404, "接口不存在")
	})
}

// Account edits use the official API, so refresh membership before validating
// newly selected questions. Existing requests retain their idempotent response.
func (s *Service) startManualFresh(ctx context.Context, request ManualRequest) (*ManualJob, error) {
	return s.startManualFreshWithAuth(ctx, request, "")
}

func (s *Service) startManualFreshWithAuth(ctx context.Context, request ManualRequest, adminBearer string) (*ManualJob, error) {
	s.mu.Lock()
	_, known := s.manualRequests[request.ID]
	refresh := s.host != nil && !known
	s.mu.Unlock()
	if refresh && !s.refresh(ctx) {
		return nil, errors.New("无法读取最新账号目录，请稍后重试")
	}
	if !known && request.AccountID > 0 && adminBearer != "" {
		s.mu.Lock()
		_, exists := s.currentAccountLocked(request.AccountID)
		supplierIDs := map[int64]bool{}
		for _, a := range s.supplierAccountsLocked() {
			supplierIDs[a.ID] = true
		}
		host := s.host
		s.mu.Unlock()
		if !exists && !supplierIDs[request.AccountID] {
			if apiAcc, ok := s.adminLookupAPIKeyAccount(ctx, adminBearer, request.AccountID, supplierIDs); ok {
				if host != nil {
					_ = s.loadAccountData(ctx, host, apiAcc.ID, apiAcc.GroupIDs)
				}
				s.mu.Lock()
				if s.manualAPIKeys == nil {
					s.manualAPIKeys = map[int64]Account{}
				}
				s.manualAPIKeys[apiAcc.ID] = apiAcc
				if !slices.ContainsFunc(s.accounts, func(a Account) bool { return a.ID == apiAcc.ID }) {
					s.accounts = append(s.accounts, apiAcc)
					sort.Slice(s.accounts, func(i, j int) bool { return s.accounts[i].ID < s.accounts[j].ID })
				}
				s.mu.Unlock()
			}
		}
	}
	if ctx.Err() != nil {
		return nil, errors.New("测试请求已取消")
	}
	return s.startManualWithAuth(request, adminBearer)
}

func (s *Service) startManual(request ManualRequest) (*ManualJob, error) {
	return s.startManualWithAuth(request, "")
}

func (s *Service) startManualWithAuth(request ManualRequest, adminBearer string) (*ManualJob, error) {
	if request.AccountID == 0 || !regexp.MustCompile(`^[a-zA-Z0-9_-]{16,80}$`).MatchString(request.ID) {
		return nil, errors.New("测试请求或账号 ID 无效")
	}
	if request.Mode != "connection" && request.Mode != "intelligence" {
		return nil, errors.New("测试类型无效")
	}
	if len(request.Model) > 128 || len(request.Prompt) > 16384 || len(request.ProfileIDs) > 8 {
		return nil, errors.New("测试参数过长")
	}
	raw, _ := json.Marshal(request)
	digest := sha256.Sum256(raw)
	fingerprint := hex.EncodeToString(digest[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if previous, ok := s.manualRequests[request.ID]; ok {
		if previous.fingerprint != fingerprint {
			return nil, errors.New("请求 ID 已被其他参数使用")
		}
		return s.manualViewLocked(previous.job), nil
	}
	if s.host == nil {
		return nil, errors.New("插件尚未连接账号目录")
	}
	account, ok := s.currentAccountLocked(request.AccountID)
	if !ok {
		return nil, errors.New("账号不在插件可见目录中，请刷新目录后重试")
	}
	c := s.config.accountConfig(account.ID, account.owners()...)
	tests := []TestCase{}
	if request.Mode == "connection" {
		model := strings.TrimSpace(request.Model)
		if model == "" {
			model = c.Model
		}
		if model == "" {
			return nil, errors.New("请填写模型，或先设置全局模型")
		}
		prompt := strings.TrimSpace(request.Prompt)
		if prompt == "" {
			return nil, errors.New("请输入连接测试提示词")
		}
		tests = append(tests, TestCase{ID: "connection", Name: "连接测试", Enabled: true, Model: model, Prompt: prompt, MatchMode: "connection"})
	} else {
		selected := map[string]bool{}
		for _, id := range request.ProfileIDs {
			selected[id] = true
		}
		available := c.activeFor(account.ID, account.owners()...)
		if len(selected) > 0 {
			available = c.manualTestsFor(account.ID, account.owners()...)
		}
		for _, test := range available {
			if len(selected) == 0 || selected[test.ID] {
				tests = append(tests, test)
			}
		}
		if len(tests) == 0 || (len(selected) > 0 && len(tests) != len(selected)) {
			return nil, errors.New("请选择已保存并启用的智商检测方案")
		}
		for _, test := range tests {
			if c.forTest(test).Model == "" {
				return nil, errors.New("检测方案缺少模型，请填写方案或全局模型")
			}
		}
	}
	if len(tests) > 8 {
		return nil, errors.New("每次最多选择 8 道题目")
	}
	c.TimeoutSeconds = manualTimeoutSeconds
	// Snapshot each submission's effective policy; editing settings never cancels it.
	job := s.manualJobs[account.ID]
	if job == nil || (job.Status != "running" && job.Status != "queued") {
		job = &ManualJob{ID: request.ID, AccountID: account.ID, Mode: request.Mode, Status: "queued", Results: []ManualResult{}}
		s.manualJobs[account.ID] = job
		s.manualQueue = append(s.manualQueue, job)
	}
	pending := map[string]bool{}
	for _, batch := range job.batches {
		for _, test := range batch.tests {
			pending[manualTestKey(batch.mode, test)] = true
		}
	}
	added := []TestCase{}
	for _, test := range tests {
		key := manualTestKey(request.Mode, test)
		if !pending[key] {
			added = append(added, test)
			pending[key] = true
		}
	}
	if len(added) > 0 {
		job.batches = append(job.batches, manualBatch{config: c, tests: added, mode: request.Mode, adminAuth: adminBearer})
		job.Total += len(added)
	}
	s.manualRequests[request.ID] = manualSubmission{fingerprint: fingerprint, job: job}
	s.pruneManualLocked()
	s.pumpManualLocked()
	view := s.manualViewLocked(job)
	view.Added = len(added)
	return view, nil
}

func (s *Service) runManualBatch(ctx context.Context, job *ManualJob, c Config, account Account, tests []TestCase, mode string) {
	if !s.refresh(ctx) {
		s.mu.Lock()
		job.Status = "failed"
		job.Error = "读取账号目录失败"
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	current, found := s.currentAccountLocked(account.ID)
	host := s.host
	s.mu.Unlock()
	if !found {
		s.mu.Lock()
		job.Status = "failed"
		job.Error = "账号已不在可见目录中"
		s.mu.Unlock()
		return
	}
	account = current
	if mode == "intelligence" {
		currentSuites := map[string]bool{}
		for _, test := range c.manualTestsFor(account.ID, account.owners()...) {
			currentSuites[planKey(c, test)] = true
		}
		for _, test := range tests {
			if !currentSuites[planKey(c, test)] {
				s.mu.Lock()
				job.Status = "failed"
				job.Error = "账号分组方案已变化，请刷新目录后重新选择方案"
				s.mu.Unlock()
				return
			}
		}
	}
	canProbe := account.Schedulable || account.manualPauseOnly
	skipReason := "账号限流、过期或暂不可用，本题已跳过"
	round := s.newDispatchRun(account.ID, mode)
	defer func() {
		if ctx.Err() == nil {
			round.finish()
		}
	}()
	for index, test := range tests {
		if ctx.Err() != nil {
			return
		}
		result := Result{At: time.Now().UTC(), Model: c.forTest(test).Model, Reasoning: c.forTest(test).Reasoning, Suite: c.suiteID(test), HistoryKey: historyKey(test), Status: "skipped", Message: skipReason}
		if canProbe {
			result = s.probeWithLimit(ctx, host, account, c, test, 16384)
		}
		if ctx.Err() != nil {
			return
		}
		if !s.recordDetection(ctx, host, account.ID, test.Name, round.source, result) {
			s.mu.Lock()
			job.Status = "failed"
			job.Error = "保存检测历史失败"
			s.mu.Unlock()
			return
		}
		round.add(test, result)
		s.mu.Lock()
		job.Results = append(job.Results, ManualResult{Mode: mode, ID: test.ID, Name: test.Name, Result: result})
		job.Completed++
		job.batches[0].tests = job.batches[0].tests[1:]
		s.mu.Unlock()
		if result.HTTPStatus != 0 && s.isStopped(account.ID) {
			canProbe = false
			skipReason = "已按状态码停调，本轮剩余题目已跳过"
		} else if result.Status == "limited" {
			canProbe = false
			skipReason = "上游已返回限流，本轮剩余题目已跳过"
		}
		if index+1 < len(tests) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			s.mu.Lock()
			current, exists := s.currentAccountLocked(account.ID)
			canProbe = canProbe && exists && (current.Schedulable || current.manualPauseOnly) && s.directoryError == ""
			s.mu.Unlock()
		}
	}
}

// planKey detects a changed plan before a manual run: the history suite no
// longer includes the model, so compare the effective model/reasoning too.
func planKey(c Config, t TestCase) string {
	e := c.forTest(t)
	return c.suiteID(t) + "\x00" + e.Model + "\x00" + e.Reasoning
}
