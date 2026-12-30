package service

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	reauthruntimez "github.com/Wei-Shaw/sub2api/internal/reauthruntime_z"
)

// sub2api-z: 凭据管理与 Team 候补号池核心服务（自动水位巡检、号死/降智自动踢出换新、
// 本地无浏览器 2FA Worker 调度与 Session Studio 远程引擎兼容）。

type CredentialPoolService struct {
	repo             CredentialPoolRepository
	accountRepo      AccountRepository
	proxyRepo        ProxyRepository
	settingRepo      SettingRepository
	lifecycleService *AccountLifecycleService
	vault            *CredentialVault
	runtime          *reauthruntimez.Manager
	workerToken      string
	httpClient       *http.Client

	mu           sync.Mutex
	cycleRunning bool
	lastBeatMu   sync.RWMutex
	lastBeatAt   time.Time
	lastWorkerID string

	// Optional hook for tests or custom pre-online verification.
	verifyOnlineFn func(ctx context.Context, acc *Account) error

	ctx      context.Context
	cancel   context.CancelFunc
	stopOnce sync.Once
	wg       sync.WaitGroup
}

func NewCredentialPoolService(
	cfg *config.Config,
	buildInfo BuildInfo,
	repo CredentialPoolRepository,
	accountRepo AccountRepository,
	proxyRepo ProxyRepository,
	settingRepo SettingRepository,
	lifecycleService *AccountLifecycleService,
) *CredentialPoolService {
	dataDir := strings.TrimSpace(os.Getenv("SUB2API_DATA_DIR"))
	port := 8080
	if cfg != nil {
		if dataDir == "" && strings.TrimSpace(cfg.Plugins.DataDir) != "" {
			dataDir = filepath.Dir(strings.TrimSpace(cfg.Plugins.DataDir))
		}
		if cfg.Server.Port > 0 {
			port = cfg.Server.Port
		}
	}
	if dataDir == "" {
		dataDir = "./data"
	}
	vault := NewCredentialVault(dataDir, settingRepo)

	envToken := strings.TrimSpace(os.Getenv("SUB2API_CREDENTIAL_WORKER_TOKEN"))
	externalMode := envToken != ""
	token := envToken
	if token == "" {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		token = hex.EncodeToString(b)
	}
	baseURL := strings.TrimSpace(os.Getenv("SUB2API_CREDENTIAL_LOOPBACK_URL"))
	if baseURL == "" {
		baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	}
	rt := reauthruntimez.New(reauthruntimez.Options{
		Root:        filepath.Join(dataDir, "reauth-runtime"),
		OverrideDir: strings.TrimSpace(os.Getenv("SUB2API_REAUTH_RUNTIME_DIR")),
		Version:     buildInfo.Version,
		ReleaseRepo: strings.TrimSpace(os.Getenv("SUB2API_REAUTH_RELEASE_REPO")),
		BaseURL:     baseURL,
		Token:       token,
		External:    externalMode,
		Concurrency: 2,
	})

	ctx, cancel := context.WithCancel(context.Background())
	s := &CredentialPoolService{
		repo:             repo,
		accountRepo:      accountRepo,
		proxyRepo:        proxyRepo,
		settingRepo:      settingRepo,
		lifecycleService: lifecycleService,
		vault:            vault,
		runtime:          rt,
		workerToken:      token,
		httpClient:       &http.Client{Timeout: 5 * time.Minute},
		ctx:              ctx,
		cancel:           cancel,
	}
	s.Start()
	return s
}

func (s *CredentialPoolService) Start() {
	if s == nil || s.repo == nil {
		return
	}
	s.wg.Add(1)
	go s.loop()
}

func (s *CredentialPoolService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		if s.runtime != nil {
			s.runtime.Stop()
		}
		s.wg.Wait()
	})
}

func (s *CredentialPoolService) ValidateWorkerToken(bearer string) bool {
	if s == nil || s.workerToken == "" {
		return false
	}
	raw := strings.TrimSpace(bearer)
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))
	if len(raw) != len(s.workerToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(raw), []byte(s.workerToken)) == 1
}

func (s *CredentialPoolService) loop() {
	defer s.wg.Done()
	// Warm up vault status best-effort without failing server startup.
	_ = s.vault.EnsureReady(s.ctx)

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	var lastRun time.Time

	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-ticker.C:
			settings, err := s.repo.GetSettings(s.ctx)
			if err != nil || settings == nil {
				continue
			}
			if s.runtime != nil {
				s.runtime.SetConcurrency(settings.WorkerConcurrency)
			}
			// Fail stale running jobs (> 25 min without heartbeat/stage update).
			if n, err := s.repo.FailStaleRunningJobs(s.ctx, now.Add(-25*time.Minute)); err == nil && n > 0 {
				slog.Warn("credential_pool_stale_jobs_failed", "count", n)
			}
			if !settings.Enabled {
				continue
			}
			interval := time.Duration(max(settings.CheckIntervalSeconds, 15)) * time.Second
			if now.Sub(lastRun) < interval {
				continue
			}
			lastRun = now
			if _, err := s.RunCycle(s.ctx); err != nil {
				slog.Warn("credential_pool_cycle_failed", "error", err)
			}
		}
	}
}

func (s *CredentialPoolService) EnsureWorker() reauthruntimez.Status {
	if s == nil || s.runtime == nil {
		return reauthruntimez.Status{Mode: "managed", State: "unavailable", Reason: "uninitialized"}
	}
	s.runtime.EnsureNow()
	return s.runtime.Status()
}

func (s *CredentialPoolService) GetSettings(ctx context.Context) (*CredentialPoolSettings, error) {
	return s.repo.GetSettings(ctx)
}

func (s *CredentialPoolService) UpdateSettings(ctx context.Context, in UpdateCredentialPoolSettingsInput) (*CredentialPoolSettings, error) {
	cur, err := s.repo.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if in.Enabled != nil {
		cur.Enabled = *in.Enabled
	}
	if in.TargetGroupIDs != nil {
		uniq := make([]int64, 0, len(in.TargetGroupIDs))
		for _, gid := range in.TargetGroupIDs {
			if gid > 0 && !slices.Contains(uniq, gid) {
				uniq = append(uniq, gid)
			}
		}
		cur.TargetGroupIDs = uniq
	}
	if in.MinOnlineCount != nil {
		if *in.MinOnlineCount < 0 || *in.MinOnlineCount > 500 {
			return nil, fmt.Errorf("%w: 最少在线正常号数须在 0–500 之间", ErrCredentialPoolInvalidInput)
		}
		cur.MinOnlineCount = *in.MinOnlineCount
	}
	if in.KickOnDead != nil {
		cur.KickOnDead = *in.KickOnDead
	}
	if in.KickOnDegraded != nil {
		cur.KickOnDegraded = *in.KickOnDegraded
	}
	if in.KickOnQuotaExhausted != nil {
		cur.KickOnQuotaExhausted = *in.KickOnQuotaExhausted
	}
	if in.KickAction != nil {
		act := strings.TrimSpace(*in.KickAction)
		if act != CredentialKickActionPause && act != CredentialKickActionMoveGroup && act != CredentialKickActionDelete {
			return nil, fmt.Errorf("%w: 无效的踢出动作", ErrCredentialPoolInvalidInput)
		}
		cur.KickAction = act
	}
	if in.KickTargetGroupID != nil {
		if *in.KickTargetGroupID < 0 {
			return nil, fmt.Errorf("%w: 淘汰目标分组无效", ErrCredentialPoolInvalidInput)
		}
		cur.KickTargetGroupID = *in.KickTargetGroupID
	}
	if cur.KickAction == CredentialKickActionMoveGroup && cur.KickTargetGroupID <= 0 {
		return nil, fmt.Errorf("%w: 选择「移至指定分组」时请选择淘汰目标分组", ErrCredentialPoolInvalidInput)
	}
	if in.VerifyBeforeOnline != nil {
		cur.VerifyBeforeOnline = *in.VerifyBeforeOnline
	}
	if in.LoginEngine != nil {
		eng := strings.TrimSpace(*in.LoginEngine)
		if eng != CredentialEngineLocalWorker && eng != CredentialEngineSessionStudio {
			return nil, fmt.Errorf("%w: 无效的登录引擎", ErrCredentialPoolInvalidInput)
		}
		cur.LoginEngine = eng
	}
	if in.SessionStudioURL != nil {
		raw := strings.TrimSpace(*in.SessionStudioURL)
		if raw != "" {
			u, parseErr := url.Parse(raw)
			if parseErr != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
				return nil, fmt.Errorf("%w: 远程登录接口需要是合法的 http/https 地址", ErrCredentialPoolInvalidInput)
			}
		}
		cur.SessionStudioURL = raw
	}
	if in.ClearStudioHeaders {
		cur.SessionStudioHeadersEnc = ""
	} else if len(in.SessionStudioHeaders) > 0 {
		rawHdr, _ := json.Marshal(in.SessionStudioHeaders)
		enc, encErr := s.vault.Encrypt(ctx, string(rawHdr))
		if encErr != nil {
			return nil, encErr
		}
		cur.SessionStudioHeadersEnc = enc
	}
	if in.ProxyMode != nil {
		pm := strings.TrimSpace(*in.ProxyMode)
		if pm != CredentialProxyModeAutoPool && pm != CredentialProxyModeFixed && pm != CredentialProxyModeNone {
			return nil, fmt.Errorf("%w: 无效的代理分配模式", ErrCredentialPoolInvalidInput)
		}
		cur.ProxyMode = pm
	}
	if in.FixedProxyID != nil {
		if *in.FixedProxyID > 0 {
			cur.FixedProxyID = *in.FixedProxyID
		} else {
			cur.FixedProxyID = 0
		}
	}
	if in.RequireProxy != nil {
		cur.RequireProxy = *in.RequireProxy
	}
	if in.MaxReplenishPerHour != nil {
		if *in.MaxReplenishPerHour < 1 || *in.MaxReplenishPerHour > 100 {
			return nil, fmt.Errorf("%w: 每小时最大补位数须在 1–100 之间", ErrCredentialPoolInvalidInput)
		}
		cur.MaxReplenishPerHour = *in.MaxReplenishPerHour
	}
	if in.MaxConsecutiveFail != nil {
		if *in.MaxConsecutiveFail < 1 || *in.MaxConsecutiveFail > 50 {
			return nil, fmt.Errorf("%w: 连续失败熔断阈值须在 1–50 之间", ErrCredentialPoolInvalidInput)
		}
		cur.MaxConsecutiveFailures = *in.MaxConsecutiveFail
	}
	if in.DefaultConcurrency != nil {
		if *in.DefaultConcurrency < 1 || *in.DefaultConcurrency > 200 {
			return nil, fmt.Errorf("%w: 默认并发须在 1–200 之间", ErrCredentialPoolInvalidInput)
		}
		cur.DefaultConcurrency = *in.DefaultConcurrency
	}
	if in.DefaultPriority != nil {
		if *in.DefaultPriority < 1 || *in.DefaultPriority > 100000 {
			return nil, fmt.Errorf("%w: 默认优先级须在 1–100000 之间", ErrCredentialPoolInvalidInput)
		}
		cur.DefaultPriority = *in.DefaultPriority
	}
	if in.CheckIntervalSeconds != nil {
		if *in.CheckIntervalSeconds < 15 || *in.CheckIntervalSeconds > 3600 {
			return nil, fmt.Errorf("%w: 巡检间隔须在 15–3600 秒之间", ErrCredentialPoolInvalidInput)
		}
		cur.CheckIntervalSeconds = *in.CheckIntervalSeconds
	}
	if in.WorkerConcurrency != nil {
		if *in.WorkerConcurrency < 1 || *in.WorkerConcurrency > 8 {
			return nil, fmt.Errorf("%w: 本地 Worker 并发数须在 1–8 之间", ErrCredentialPoolInvalidInput)
		}
		cur.WorkerConcurrency = *in.WorkerConcurrency
	}
	if cur.LoginEngine == CredentialEngineSessionStudio && cur.SessionStudioURL == "" && cur.Enabled {
		return nil, fmt.Errorf("%w: 使用 Session Studio 远程引擎时请填写接口地址", ErrCredentialPoolInvalidInput)
	}

	saved, err := s.repo.SaveSettings(ctx, cur)
	if err != nil {
		return nil, err
	}
	if s.runtime != nil {
		s.runtime.SetConcurrency(saved.WorkerConcurrency)
		if saved.Enabled && saved.LoginEngine == CredentialEngineLocalWorker {
			s.runtime.Ensure()
		}
	}
	return saved, nil
}

func (s *CredentialPoolService) ResumeAutoReplenish(ctx context.Context) (*CredentialPoolSettings, error) {
	if err := s.repo.UpdateRuntimeGuardState(ctx, 0, ""); err != nil {
		return nil, err
	}
	_ = s.repo.AppendEvent(ctx, &CredentialPoolEvent{
		EventType: "resumed",
		Summary:   "管理员手动恢复自动补位（已清零连续失败计数）",
	})
	return s.repo.GetSettings(ctx)
}

func (s *CredentialPoolService) GetOverview(ctx context.Context) (*CredentialPoolOverview, error) {
	settings, err := s.repo.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	_ = s.vault.EnsureReady(ctx)
	ov := &CredentialPoolOverview{
		Settings: settings,
		Vault:    s.vault.Status(),
	}
	if s.runtime != nil {
		ov.Runtime = s.runtime.Status()
	}
	s.lastBeatMu.RLock()
	if !s.lastBeatAt.IsZero() {
		t := s.lastBeatAt
		ov.WorkerLastHeartbeatAt = &t
		ov.WorkerOnline = time.Since(t) < 45*time.Second
	}
	s.lastBeatMu.RUnlock()

	eval, err := s.evaluateOnlinePool(ctx, settings)
	if err == nil {
		ov.OnlineHealthyCount = len(eval.healthy)
		ov.OnlineDeadCount = len(eval.dead)
		ov.OnlineDegradedCount = len(eval.degraded)
		ov.OnlineTotalInTargets = eval.total
	}

	items, err := s.repo.ListItems(ctx, "all", "", 500)
	if err == nil {
		for _, it := range items {
			switch it.Status {
			case CredentialItemCandidate:
				ov.CandidateCount++
				if it.SourceKind == CredentialSourceOAuthAccount {
					ov.CandidateOAuthCount++
				} else {
					ov.Candidate2FACount++
				}
			case CredentialItemLoggingIn, CredentialItemVerifying:
				ov.InFlightCount++
			case CredentialItemActive:
				ov.ActiveItemCount++
			case CredentialItemFailed:
				ov.FailedItemCount++
			case CredentialItemKicked:
				ov.KickedItemCount++
			}
		}
	}

	now := time.Now()
	shanghai := time.FixedZone("Asia/Shanghai", 8*3600)
	nowCN := now.In(shanghai)
	todayStart := time.Date(nowCN.Year(), nowCN.Month(), nowCN.Day(), 0, 0, 0, 0, shanghai)
	ov.ReplenishedLastHour, _ = s.repo.CountEventsSince(ctx, "promoted", now.Add(-time.Hour))
	ov.ReplenishedToday, _ = s.repo.CountEventsSince(ctx, "promoted", todayStart)
	ov.KickedToday, _ = s.repo.CountEventsSince(ctx, "kicked", todayStart)
	return ov, nil
}

func (s *CredentialPoolService) ListItems(ctx context.Context, status, search string, limit int) ([]CredentialPoolItem, error) {
	items, err := s.repo.ListItems(ctx, status, search, limit)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 || s.accountRepo == nil {
		return items, nil
	}
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		if it.BoundAccountID > 0 {
			ids = append(ids, it.BoundAccountID)
		}
	}
	if len(ids) == 0 {
		return items, nil
	}
	accs, _ := s.accountRepo.GetByIDs(ctx, ids)
	accMap := make(map[int64]*Account, len(accs))
	for _, a := range accs {
		if a != nil {
			accMap[a.ID] = a
		}
	}
	monMap, _ := s.repo.GetMonitorStatuses(ctx, ids)
	for i := range items {
		if a, ok := accMap[items[i].BoundAccountID]; ok {
			items[i].AccountName = a.Name
			items[i].AccountStatus = a.Status
			sc := a.Schedulable
			items[i].AccountSchedulable = &sc
			if st, ok := monMap[a.ID]; ok {
				items[i].MonitorStatus = st
			}
		}
	}
	return items, nil
}

func (s *CredentialPoolService) ListJobs(ctx context.Context, limit int) ([]CredentialPoolJob, error) {
	return s.repo.ListJobs(ctx, limit)
}

func (s *CredentialPoolService) ListEvents(ctx context.Context, limit int) ([]CredentialPoolEvent, error) {
	return s.repo.ListEvents(ctx, limit)
}

type parsedCredentialLine struct {
	Email      string
	Password   string
	TOTPSecret string
}

func parseCredentialLine(line string) (parsedCredentialLine, error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return parsedCredentialLine{}, nil
	}
	var parts []string
	switch {
	case strings.Contains(line, "----"):
		parts = strings.Split(line, "----")
	case strings.Contains(line, "\t"):
		parts = strings.Split(line, "\t")
	case strings.Contains(line, "|"):
		parts = strings.Split(line, "|")
	case strings.Contains(line, ","):
		parts = strings.Split(line, ",")
	default:
		return parsedCredentialLine{}, errors.New("格式错误，请使用 邮箱----密码----2FA（兼容逗号/制表符）")
	}
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return parsedCredentialLine{}, errors.New("缺少邮箱或密码")
	}
	addr, err := mail.ParseAddress(parts[0])
	if err != nil || !strings.Contains(addr.Address, "@") {
		return parsedCredentialLine{}, errors.New("邮箱格式无效")
	}
	totp := ""
	if len(parts) >= 3 {
		totp = strings.ReplaceAll(strings.ToUpper(parts[2]), " ", "")
	}
	return parsedCredentialLine{
		Email:      strings.ToLower(strings.TrimSpace(addr.Address)),
		Password:   parts[1],
		TOTPSecret: totp,
	}, nil
}

func normalizePlanHint(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "team", "plus", "pro", "auto":
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return "team"
	}
}

func (s *CredentialPoolService) BatchImportCredentials(ctx context.Context, in BatchImportCredentialsInput) (*BatchImportCredentialsResult, error) {
	if err := s.vault.EnsureReady(ctx); err != nil {
		return nil, err
	}
	rawLines := strings.Split(strings.ReplaceAll(in.Lines, "\r\n", "\n"), "\n")
	res := &BatchImportCredentialsResult{}
	planHint := normalizePlanHint(in.PlanHint)
	label := strings.TrimSpace(in.Label)
	seen := map[string]bool{}
	validCount := 0
	var toPromote []int64

	for idx, raw := range rawLines {
		parsed, err := parseCredentialLine(raw)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("第 %d 行：%s", idx+1, err.Error()))
			continue
		}
		if parsed.Email == "" {
			continue
		}
		validCount++
		if validCount > 200 {
			res.Errors = append(res.Errors, "单次最多导入 200 条，超出部分已忽略")
			break
		}
		if seen[parsed.Email] {
			res.Skipped++
			continue
		}
		seen[parsed.Email] = true

		pwEnc, err := s.vault.Encrypt(ctx, parsed.Password)
		if err != nil {
			return nil, err
		}
		totpEnc, err := s.vault.Encrypt(ctx, parsed.TOTPSecret)
		if err != nil {
			return nil, err
		}

		existing, err := s.repo.GetItemByEmail(ctx, parsed.Email)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			existing.PasswordEnc = pwEnc
			if totpEnc != "" {
				existing.TOTPSecretEnc = totpEnc
			}
			if label != "" {
				existing.Label = label
			}
			existing.PlanHint = planHint
			existing.SourceKind = CredentialSourcePassword2FA
			if in.ProxyID > 0 {
				existing.ProxyID = in.ProxyID
			}
			if existing.Status == CredentialItemFailed || existing.Status == CredentialItemKicked || existing.Status == CredentialItemDisabled {
				existing.Status = CredentialItemCandidate
				existing.LastError = ""
				existing.FailCount = 0
			}
			updated, upErr := s.repo.UpdateItem(ctx, existing)
			if upErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("第 %d 行更新失败：%v", idx+1, upErr))
				continue
			}
			res.Updated++
			if in.AutoLoginNow && updated.Status == CredentialItemCandidate {
				toPromote = append(toPromote, updated.ID)
			}
			continue
		}

		created, crErr := s.repo.CreateItem(ctx, &CredentialPoolItem{
			Email:         parsed.Email,
			Label:         label,
			PlanHint:      planHint,
			SourceKind:    CredentialSourcePassword2FA,
			PasswordEnc:   pwEnc,
			TOTPSecretEnc: totpEnc,
			ProxyID:       nonNegInt64(in.ProxyID),
			Status:        CredentialItemCandidate,
			SortOrder:     0,
		})
		if crErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("第 %d 行写入失败：%v", idx+1, crErr))
			continue
		}
		res.Imported++
		if in.AutoLoginNow {
			toPromote = append(toPromote, created.ID)
		}
	}

	if res.Imported+res.Updated > 0 {
		_ = s.repo.AppendEvent(ctx, &CredentialPoolEvent{
			EventType: "manual_import",
			Summary:   fmt.Sprintf("批量导入凭据：新增 %d 条、更新 %d 条、跳过 %d 条", res.Imported, res.Updated, res.Skipped),
			Detail:    map[string]any{"imported": res.Imported, "updated": res.Updated, "skipped": res.Skipped, "label": label},
		})
	}
	for _, id := range toPromote {
		if _, err := s.PromoteItem(ctx, id, "manual_login"); err == nil {
			res.Queued++
		}
	}
	return res, nil
}

func (s *CredentialPoolService) BindStandbyAccounts(ctx context.Context, in BindStandbyAccountsInput) (*BatchImportCredentialsResult, error) {
	if len(in.AccountIDs) == 0 {
		return nil, fmt.Errorf("%w: 请至少选择一个本地 OpenAI OAuth 账号", ErrCredentialPoolInvalidInput)
	}
	accs, err := s.accountRepo.GetByIDs(ctx, in.AccountIDs)
	if err != nil {
		return nil, err
	}
	accMap := map[int64]*Account{}
	for _, a := range accs {
		if a != nil {
			accMap[a.ID] = a
		}
	}
	res := &BatchImportCredentialsResult{}
	planHint := normalizePlanHint(in.PlanHint)
	label := strings.TrimSpace(in.Label)
	for _, aid := range in.AccountIDs {
		acc := accMap[aid]
		if acc == nil || acc.Platform != PlatformOpenAI || acc.Type != AccountTypeOAuth {
			res.Errors = append(res.Errors, fmt.Sprintf("账号 #%d 不是有效的 OpenAI OAuth 账号", aid))
			continue
		}
		if existing, _ := s.repo.GetItemByBoundAccountID(ctx, aid); existing != nil {
			res.Skipped++
			continue
		}
		email := extractAccountEmailForPool(acc)
		if email == "" {
			email = fmt.Sprintf("account-%d@local", aid)
		}
		var proxyID int64
		if acc.ProxyID != nil && *acc.ProxyID > 0 {
			proxyID = *acc.ProxyID
		}
		_, crErr := s.repo.CreateItem(ctx, &CredentialPoolItem{
			Email:          email,
			Label:          label,
			PlanHint:       planHint,
			SourceKind:     CredentialSourceOAuthAccount,
			BoundAccountID: aid,
			ProxyID:        proxyID,
			Status:         CredentialItemCandidate,
		})
		if crErr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("绑定账号 #%d 失败：%v", aid, crErr))
			continue
		}
		// Put standby account into non-schedulable waiting state so it doesn't burn quota before promotion.
		if acc.Schedulable {
			_ = s.accountRepo.SetSchedulable(ctx, aid, false)
		}
		res.Imported++
	}
	if res.Imported > 0 {
		_ = s.repo.AppendEvent(ctx, &CredentialPoolEvent{
			EventType: "manual_import",
			Summary:   fmt.Sprintf("已将 %d 个本地 OAuth 账号加入候补池（已置为待命态）", res.Imported),
		})
	}
	return res, nil
}

func (s *CredentialPoolService) UpdateItem(ctx context.Context, id int64, in UpdateCredentialItemInput) (*CredentialPoolItem, error) {
	item, err := s.repo.GetItemByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, fmt.Errorf("%w: 候补项不存在", ErrCredentialPoolInvalidInput)
	}
	if in.Label != nil {
		item.Label = strings.TrimSpace(*in.Label)
	}
	if in.PlanHint != nil {
		item.PlanHint = normalizePlanHint(*in.PlanHint)
	}
	if in.SortOrder != nil {
		item.SortOrder = *in.SortOrder
	}
	if in.ProxyID != nil {
		item.ProxyID = nonNegInt64(*in.ProxyID)
	}
	if in.Status != nil {
		st := strings.TrimSpace(*in.Status)
		switch st {
		case CredentialItemCandidate, CredentialItemDisabled:
			item.Status = st
			if st == CredentialItemCandidate {
				item.LastError = ""
				item.FailCount = 0
			}
		default:
			return nil, fmt.Errorf("%w: 仅支持切换为候补待命或停用状态", ErrCredentialPoolInvalidInput)
		}
	}
	if in.Password != nil && strings.TrimSpace(*in.Password) != "" {
		enc, encErr := s.vault.Encrypt(ctx, strings.TrimSpace(*in.Password))
		if encErr != nil {
			return nil, encErr
		}
		item.PasswordEnc = enc
		item.SourceKind = CredentialSourcePassword2FA
	}
	if in.TOTPSecret != nil {
		raw := strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(*in.TOTPSecret)), " ", "")
		if raw == "" {
			item.TOTPSecretEnc = ""
		} else {
			enc, encErr := s.vault.Encrypt(ctx, raw)
			if encErr != nil {
				return nil, encErr
			}
			item.TOTPSecretEnc = enc
		}
	}
	return s.repo.UpdateItem(ctx, item)
}

func (s *CredentialPoolService) DeleteItem(ctx context.Context, id int64) error {
	return s.repo.DeleteItem(ctx, id)
}

type poolEvaluation struct {
	total    int
	healthy  []Account
	dead     []Account
	degraded []Account
	quota    []Account
}

func (s *CredentialPoolService) evaluateOnlinePool(ctx context.Context, settings *CredentialPoolSettings) (*poolEvaluation, error) {
	out := &poolEvaluation{}
	if settings == nil || len(settings.TargetGroupIDs) == 0 || s.accountRepo == nil {
		return out, nil
	}
	all, err := s.accountRepo.ListByPlatform(ctx, PlatformOpenAI)
	if err != nil {
		return nil, err
	}
	targetSet := map[int64]bool{}
	for _, gid := range settings.TargetGroupIDs {
		targetSet[gid] = true
	}
	var inTargets []Account
	var ids []int64
	for _, a := range all {
		if a.Type != AccountTypeOAuth || a.IsCredentialShadow() {
			continue
		}
		matched := false
		for _, gid := range a.GroupIDs {
			if targetSet[gid] {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		inTargets = append(inTargets, a)
		ids = append(ids, a.ID)
	}
	out.total = len(inTargets)
	monMap, _ := s.repo.GetMonitorStatuses(ctx, ids)
	now := time.Now()
	for _, a := range inTargets {
		if isAccountDeadForPool(a, now) {
			out.dead = append(out.dead, a)
			continue
		}
		if monMap[a.ID] == AccountMonitorStatusDegraded {
			out.degraded = append(out.degraded, a)
			continue
		}
		if isAccount7dQuotaExhausted(a) {
			out.quota = append(out.quota, a)
			if settings.KickOnQuotaExhausted {
				continue
			}
		}
		if a.Status == StatusActive && a.Schedulable && !isTempBlockedForPool(a, now) {
			out.healthy = append(out.healthy, a)
		}
	}
	return out, nil
}

func isAccountDeadForPool(a Account, now time.Time) bool {
	if a.Status != StatusActive {
		return true
	}
	if a.AutoPauseOnExpired && a.ExpiresAt != nil && !a.ExpiresAt.After(now) {
		return true
	}
	msg := strings.ToLower(a.ErrorMessage)
	for _, marker := range []string{
		"invalid_grant", "refresh_token_reused", "refresh_token_invalidated",
		"account_deactivated", "account_deleted", "token_invalidated",
		"token_revoked", "unauthorized", "401", "banned", "suspended",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

func isTempBlockedForPool(a Account, now time.Time) bool {
	for _, t := range []*time.Time{a.RateLimitResetAt, a.OverloadUntil, a.TempUnschedulableUntil} {
		if t != nil && t.After(now) {
			return true
		}
	}
	return false
}

func isAccount7dQuotaExhausted(a Account) bool {
	if a.Extra == nil {
		return false
	}
	for _, key := range []string{"codex_7d_used_percent", "codex_secondary_used_percent"} {
		if raw, ok := a.Extra[key]; ok {
			switch v := raw.(type) {
			case float64:
				if v >= 99 {
					return true
				}
			case int:
				if v >= 99 {
					return true
				}
			}
		}
	}
	return false
}

// RunCycle executes one full health check -> auto-kick -> auto-replenish pass.
func (s *CredentialPoolService) RunCycle(ctx context.Context) (*CredentialPoolCycleSummary, error) {
	s.mu.Lock()
	if s.cycleRunning {
		s.mu.Unlock()
		return &CredentialPoolCycleSummary{}, nil
	}
	s.cycleRunning = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.cycleRunning = false
		s.mu.Unlock()
	}()

	settings, err := s.repo.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if len(settings.TargetGroupIDs) == 0 {
		return &CredentialPoolCycleSummary{}, nil
	}
	eval, err := s.evaluateOnlinePool(ctx, settings)
	if err != nil {
		return nil, err
	}
	summary := &CredentialPoolCycleSummary{
		OnlineHealthyBefore: len(eval.healthy),
	}

	// 1. Kick dead / degraded / quota-exhausted accounts out of TargetGroupIDs.
	type kickCandidate struct {
		acc    Account
		reason string
	}
	var toKick []kickCandidate
	if settings.KickOnDead {
		for _, a := range eval.dead {
			toKick = append(toKick, kickCandidate{acc: a, reason: "dead"})
		}
	}
	if settings.KickOnDegraded {
		for _, a := range eval.degraded {
			toKick = append(toKick, kickCandidate{acc: a, reason: "degraded"})
		}
	}
	if settings.KickOnQuotaExhausted {
		for _, a := range eval.quota {
			toKick = append(toKick, kickCandidate{acc: a, reason: "quota_exhausted"})
		}
	}
	for _, kc := range toKick {
		if err := s.kickAccountInternal(ctx, settings, kc.acc, kc.reason); err == nil {
			summary.KickedCount++
		}
	}

	// 2. Check guardrails before auto-replenishing.
	if settings.AutoPausedReason != "" {
		summary.AutoPaused = true
		summary.AutoPausedReason = settings.AutoPausedReason
		return summary, nil
	}
	if settings.MinOnlineCount <= 0 {
		return summary, nil
	}

	// Count currently in-flight promotions so we don't over-spawn login jobs.
	items, _ := s.repo.ListItems(ctx, "all", "", 500)
	inFlight := 0
	for _, it := range items {
		if it.Status == CredentialItemLoggingIn || it.Status == CredentialItemVerifying {
			inFlight++
		}
	}
	deficit := settings.MinOnlineCount - (len(eval.healthy) + inFlight)
	if deficit <= 0 {
		return summary, nil
	}

	recentPromoted, _ := s.repo.CountEventsSince(ctx, "promoted", time.Now().Add(-time.Hour))
	hourlyRemaining := settings.MaxReplenishPerHour - recentPromoted
	if hourlyRemaining <= 0 {
		_ = s.repo.AppendEvent(ctx, &CredentialPoolEvent{
			EventType: "rate_limited",
			Summary:   fmt.Sprintf("已达每小时补位上限（%d/%d），暂缓本轮补位以防雪崩", recentPromoted, settings.MaxReplenishPerHour),
		})
		return summary, nil
	}
	need := min(deficit, hourlyRemaining)
	candidates, err := s.repo.NextCandidates(ctx, need)
	if err != nil {
		return summary, err
	}
	for _, cand := range candidates {
		promotedNow, queuedNow, pErr := s.promoteCandidateWithSettings(ctx, settings, &cand, "auto_replenish")
		if pErr != nil {
			if strings.Contains(pErr.Error(), "代理池已无可用代理") {
				_ = s.autoPauseGuard(ctx, settings, pErr.Error())
				summary.AutoPaused = true
				summary.AutoPausedReason = pErr.Error()
				break
			}
			continue
		}
		if promotedNow {
			summary.PromotedCount++
		}
		if queuedNow {
			summary.QueuedLoginCount++
		}
	}
	return summary, nil
}

func (s *CredentialPoolService) kickAccountInternal(ctx context.Context, settings *CredentialPoolSettings, acc Account, reason string) error {
	targetSet := map[int64]bool{}
	for _, gid := range settings.TargetGroupIDs {
		targetSet[gid] = true
	}
	switch settings.KickAction {
	case CredentialKickActionDelete:
		if err := s.accountRepo.Delete(ctx, acc.ID); err != nil {
			return err
		}
	case CredentialKickActionMoveGroup:
		nextGroups := make([]int64, 0, len(acc.GroupIDs)+1)
		for _, gid := range acc.GroupIDs {
			if !targetSet[gid] {
				nextGroups = append(nextGroups, gid)
			}
		}
		if settings.KickTargetGroupID > 0 && !slices.Contains(nextGroups, settings.KickTargetGroupID) {
			nextGroups = append(nextGroups, settings.KickTargetGroupID)
		}
		if err := s.accountRepo.BindGroups(ctx, acc.ID, nextGroups); err != nil {
			return err
		}
		_ = s.accountRepo.SetSchedulable(ctx, acc.ID, false)
	default: // pause
		nextGroups := make([]int64, 0, len(acc.GroupIDs))
		for _, gid := range acc.GroupIDs {
			if !targetSet[gid] {
				nextGroups = append(nextGroups, gid)
			}
		}
		if err := s.accountRepo.BindGroups(ctx, acc.ID, nextGroups); err != nil {
			return err
		}
		_ = s.accountRepo.SetSchedulable(ctx, acc.ID, false)
	}

	now := time.Now()
	var itemID int64
	if item, _ := s.repo.GetItemByBoundAccountID(ctx, acc.ID); item != nil {
		item.Status = CredentialItemKicked
		item.KickedReason = reason
		item.KickedAt = &now
		_, _ = s.repo.UpdateItem(ctx, item)
		itemID = item.ID
	}

	reasonLabel := map[string]string{
		"dead":            "账号失效/401/封禁",
		"degraded":        "智商检测降智",
		"quota_exhausted": "7天额度耗尽",
		"manual":          "管理员手动踢出",
	}[reason]
	if reasonLabel == "" {
		reasonLabel = reason
	}
	_ = s.repo.AppendEvent(ctx, &CredentialPoolEvent{
		EventType: "kicked",
		ItemID:    itemID,
		AccountID: acc.ID,
		Summary:   fmt.Sprintf("已踢出账号 #%d（%s）：%s（动作：%s）", acc.ID, acc.Name, reasonLabel, settings.KickAction),
		Detail:    map[string]any{"reason": reason, "action": settings.KickAction},
	})
	return nil
}

// KickItem manually kicks an active item's bound account and optionally triggers immediate replacement.
func (s *CredentialPoolService) KickItem(ctx context.Context, itemID int64, replaceNow bool) (*CredentialPoolCycleSummary, error) {
	item, err := s.repo.GetItemByID(ctx, itemID)
	if err != nil || item == nil {
		return nil, fmt.Errorf("%w: 候补项不存在", ErrCredentialPoolInvalidInput)
	}
	settings, err := s.repo.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if item.BoundAccountID > 0 {
		if acc, _ := s.accountRepo.GetByID(ctx, item.BoundAccountID); acc != nil {
			if err := s.kickAccountInternal(ctx, settings, *acc, "manual"); err != nil {
				return nil, err
			}
		}
	} else {
		now := time.Now()
		item.Status = CredentialItemKicked
		item.KickedReason = "manual"
		item.KickedAt = &now
		_, _ = s.repo.UpdateItem(ctx, item)
	}
	if replaceNow {
		return s.RunCycle(ctx)
	}
	return &CredentialPoolCycleSummary{KickedCount: 1}, nil
}

// PromoteItem manually promotes a candidate or retries a failed/kicked item.
func (s *CredentialPoolService) PromoteItem(ctx context.Context, itemID int64, trigger string) (*CredentialPoolItem, error) {
	item, err := s.repo.GetItemByID(ctx, itemID)
	if err != nil || item == nil {
		return nil, fmt.Errorf("%w: 候补项不存在", ErrCredentialPoolInvalidInput)
	}
	if trigger == "" {
		trigger = "manual_login"
	}
	settings, err := s.repo.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	_, _, err = s.promoteCandidateWithSettings(ctx, settings, item, trigger)
	if err != nil {
		return nil, err
	}
	return s.repo.GetItemByID(ctx, itemID)
}

func (s *CredentialPoolService) promoteCandidateWithSettings(ctx context.Context, settings *CredentialPoolSettings, item *CredentialPoolItem, trigger string) (promoted bool, queued bool, err error) {
	// Case 1: Already has a bound standby OpenAI OAuth account -> promote directly!
	if item.SourceKind == CredentialSourceOAuthAccount && item.BoundAccountID > 0 {
		acc, getErr := s.accountRepo.GetByID(ctx, item.BoundAccountID)
		if getErr != nil || acc == nil {
			item.Status = CredentialItemFailed
			item.LastError = "绑定的本地 OAuth 账号已不存在"
			item.FailCount++
			_, _ = s.repo.UpdateItem(ctx, item)
			return false, false, errors.New(item.LastError)
		}
		if err := s.activateAccountForPool(ctx, settings, item, acc); err != nil {
			return false, false, err
		}
		return true, false, nil
	}

	// Case 2: password_2fa -> needs login via local_worker or session_studio!
	if item.PasswordEnc == "" {
		return false, false, fmt.Errorf("%w: 该候补项未配置登录密码", ErrCredentialPoolInvalidInput)
	}
	if active, _ := s.repo.HasActiveJobForItem(ctx, item.ID); active {
		return false, false, nil
	}
	proxyID, err := s.resolveProxyForCandidate(ctx, settings, item.ProxyID)
	if err != nil {
		return false, false, err
	}
	item.ProxyID = proxyID
	item.Status = CredentialItemLoggingIn
	item.LastError = ""
	if _, err := s.repo.UpdateItem(ctx, item); err != nil {
		return false, false, err
	}

	engine := settings.LoginEngine
	if engine != CredentialEngineSessionStudio {
		engine = CredentialEngineLocalWorker
	}
	job, err := s.repo.CreateJob(ctx, &CredentialPoolJob{
		ItemID:      item.ID,
		TriggerType: trigger,
		Engine:      engine,
		Status:      CredentialJobQueued,
		Stage:       "queued",
		ProxyID:     proxyID,
	})
	if err != nil {
		return false, false, err
	}

	if engine == CredentialEngineSessionStudio {
		go s.runSessionStudioJob(job.ID)
	} else if s.runtime != nil {
		s.runtime.Ensure()
	}
	return false, true, nil
}

func (s *CredentialPoolService) resolveProxyForCandidate(ctx context.Context, settings *CredentialPoolSettings, existingProxyID int64) (int64, error) {
	if existingProxyID > 0 {
		return existingProxyID, nil
	}
	switch settings.ProxyMode {
	case CredentialProxyModeFixed:
		if settings.FixedProxyID > 0 {
			return settings.FixedProxyID, nil
		}
		if settings.RequireProxy {
			return 0, errors.New("代理池已无可用代理（未指定固定代理）")
		}
		return 0, nil
	case CredentialProxyModeAutoPool:
		if s.proxyRepo != nil {
			proxies, err := s.proxyRepo.ListActiveWithAccountCount(ctx)
			if err == nil && len(proxies) > 0 {
				now := time.Now()
				var eligible []ProxyWithAccountCount
				for _, p := range proxies {
					if p.IsActive() && !p.IsExpired(now) {
						eligible = append(eligible, p)
					}
				}
				if len(eligible) > 0 {
					sort.Slice(eligible, func(i, j int) bool {
						if eligible[i].AccountCount != eligible[j].AccountCount {
							return eligible[i].AccountCount < eligible[j].AccountCount
						}
						return eligible[i].ID < eligible[j].ID
					})
					return eligible[0].ID, nil
				}
			}
		}
		if settings.RequireProxy {
			return 0, errors.New("代理池已无可用代理，已暂停补位防裸奔")
		}
		return 0, nil
	default:
		if settings.RequireProxy {
			return 0, errors.New("开启了强制代理但当前代理模式为直连")
		}
		return 0, nil
	}
}

func (s *CredentialPoolService) activateAccountForPool(ctx context.Context, settings *CredentialPoolSettings, item *CredentialPoolItem, acc *Account) error {
	if settings.VerifyBeforeOnline {
		item.Status = CredentialItemVerifying
		_, _ = s.repo.UpdateItem(ctx, item)
		if err := s.verifyAccountBeforeOnline(ctx, acc); err != nil {
			s.recordPromotionFailure(ctx, settings, item, "验身未通过："+err.Error())
			return err
		}
	}

	// Ensure Z-03 defaults (WS ctx_pool + Codex full fingerprint + experimental projection)
	if acc.Extra == nil {
		acc.Extra = map[string]any{}
	}
	if _, ok := acc.Extra["openai_ws_mode"]; !ok {
		acc.Extra["openai_ws_mode"] = "ctx_pool"
	}
	if _, ok := acc.Extra["codex_fingerprint_mode"]; !ok {
		acc.Extra["codex_fingerprint_mode"] = "full"
	}
	if _, ok := acc.Extra["codex_experimental_fingerprint_convergence"]; !ok {
		acc.Extra["codex_experimental_fingerprint_convergence"] = true
	}

	if item.ProxyID > 0 && (acc.ProxyID == nil || *acc.ProxyID == 0) {
		pid := item.ProxyID
		acc.ProxyID = &pid
	}
	if settings.DefaultConcurrency > 0 && acc.Concurrency <= 0 {
		acc.Concurrency = settings.DefaultConcurrency
	}
	if settings.DefaultPriority > 0 {
		acc.Priority = settings.DefaultPriority
	}
	acc.Status = StatusActive
	acc.Schedulable = true
	acc.ErrorMessage = ""

	if err := s.accountRepo.Update(ctx, acc); err != nil {
		return err
	}
	if len(settings.TargetGroupIDs) > 0 {
		merged := slices.Clone(acc.GroupIDs)
		for _, gid := range settings.TargetGroupIDs {
			if !slices.Contains(merged, gid) {
				merged = append(merged, gid)
			}
		}
		if err := s.accountRepo.BindGroups(ctx, acc.ID, merged); err != nil {
			return err
		}
	}

	now := time.Now()
	item.BoundAccountID = acc.ID
	item.Status = CredentialItemActive
	item.LastError = ""
	item.FailCount = 0
	item.PromotedAt = &now
	_, _ = s.repo.UpdateItem(ctx, item)
	_ = s.repo.UpdateRuntimeGuardState(ctx, 0, "")
	_ = s.repo.AppendEvent(ctx, &CredentialPoolEvent{
		EventType: "promoted",
		ItemID:    item.ID,
		AccountID: acc.ID,
		Summary:   fmt.Sprintf("候补账号 %s（#%d）已成功上线接单（分组 %v，优先级 %d）", item.Email, acc.ID, settings.TargetGroupIDs, acc.Priority),
		Detail:    map[string]any{"group_ids": settings.TargetGroupIDs, "priority": acc.Priority, "concurrency": acc.Concurrency},
	})
	return nil
}

func (s *CredentialPoolService) verifyAccountBeforeOnline(ctx context.Context, acc *Account) error {
	if s.verifyOnlineFn != nil {
		return s.verifyOnlineFn(ctx, acc)
	}
	token, _ := acc.Credentials["access_token"].(string)
	if strings.TrimSpace(token) == "" {
		return errors.New("缺少 access_token")
	}
	if idToken, _ := acc.Credentials["id_token"].(string); strings.TrimSpace(idToken) != "" {
		if _, err := openai.ParseIDToken(idToken); err != nil {
			return fmt.Errorf("id_token 无效: %w", err)
		}
	}
	return nil
}

func (s *CredentialPoolService) recordPromotionFailure(ctx context.Context, settings *CredentialPoolSettings, item *CredentialPoolItem, reason string) {
	item.Status = CredentialItemFailed
	item.LastError = truncateSafeText(reason, 240)
	item.FailCount++
	_, _ = s.repo.UpdateItem(ctx, item)

	nextFails := settings.ConsecutiveFailures + 1
	pausedReason := settings.AutoPausedReason
	if nextFails >= settings.MaxConsecutiveFailures {
		pausedReason = fmt.Sprintf("连续 %d 次登录/补位失败（最近：%s），已自动暂停补位防烧号", nextFails, item.LastError)
	}
	_ = s.repo.UpdateRuntimeGuardState(ctx, nextFails, pausedReason)
	_ = s.repo.AppendEvent(ctx, &CredentialPoolEvent{
		EventType: "login_failed",
		ItemID:    item.ID,
		AccountID: item.BoundAccountID,
		Summary:   fmt.Sprintf("候补账号 %s 登录/上线失败：%s", item.Email, item.LastError),
	})
	if pausedReason != "" && pausedReason != settings.AutoPausedReason {
		_ = s.repo.AppendEvent(ctx, &CredentialPoolEvent{
			EventType: "auto_paused",
			ItemID:    item.ID,
			Summary:   pausedReason,
		})
	}
}

func (s *CredentialPoolService) autoPauseGuard(ctx context.Context, settings *CredentialPoolSettings, reason string) error {
	_ = s.repo.UpdateRuntimeGuardState(ctx, settings.ConsecutiveFailures, reason)
	return s.repo.AppendEvent(ctx, &CredentialPoolEvent{
		EventType: "auto_paused",
		Summary:   reason,
	})
}

// Worker endpoints called by the local browserless 2FA login worker.

func (s *CredentialPoolService) WorkerClaim(ctx context.Context, workerID string) (*WorkerClaimedJob, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" {
		workerID = "worker"
	}
	s.lastBeatMu.Lock()
	s.lastBeatAt = time.Now()
	s.lastWorkerID = workerID
	s.lastBeatMu.Unlock()

	job, err := s.repo.ClaimNextQueuedJob(ctx, workerID)
	if err != nil || job == nil {
		return nil, err
	}
	item, err := s.repo.GetItemByID(ctx, job.ItemID)
	if err != nil || item == nil {
		_ = s.repo.FinishJob(ctx, job.ID, CredentialJobFailed, "failed", "item_missing", "候补项已删除")
		return nil, nil
	}
	password, err := s.vault.Decrypt(ctx, item.PasswordEnc)
	if err != nil {
		_ = s.repo.FinishJob(ctx, job.ID, CredentialJobFailed, "failed", "decrypt_failed", err.Error())
		if settings, sErr := s.repo.GetSettings(ctx); sErr == nil {
			s.recordPromotionFailure(ctx, settings, item, err.Error())
		}
		return nil, nil
	}
	totpSecret, _ := s.vault.Decrypt(ctx, item.TOTPSecretEnc)
	proxyURL := ""
	pid := job.ProxyID
	if pid == 0 {
		pid = item.ProxyID
	}
	if pid > 0 && s.proxyRepo != nil {
		if p, pErr := s.proxyRepo.GetByID(ctx, pid); pErr == nil && p != nil {
			proxyURL = p.URL()
		}
	}
	return &WorkerClaimedJob{
		JobID:      job.ID,
		ItemID:     item.ID,
		Email:      item.Email,
		Password:   password,
		TOTPSecret: totpSecret,
		ProxyURL:   proxyURL,
		PlanHint:   item.PlanHint,
	}, nil
}

func (s *CredentialPoolService) WorkerProgress(ctx context.Context, jobID int64, in WorkerProgressInput) error {
	s.lastBeatMu.Lock()
	s.lastBeatAt = time.Now()
	s.lastBeatMu.Unlock()
	return s.repo.UpdateJobStage(ctx, jobID, truncateSafeText(in.Stage, 60))
}

func (s *CredentialPoolService) WorkerComplete(ctx context.Context, jobID int64, in WorkerCompleteJobInput) error {
	s.lastBeatMu.Lock()
	s.lastBeatAt = time.Now()
	s.lastBeatMu.Unlock()

	job, err := s.repo.GetJobByID(ctx, jobID)
	if err != nil || job == nil {
		return errors.New("任务不存在")
	}
	item, err := s.repo.GetItemByID(ctx, job.ItemID)
	if err != nil || item == nil {
		_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", "item_missing", "候补项不存在")
		return errors.New("候补项不存在")
	}
	settings, err := s.repo.GetSettings(ctx)
	if err != nil {
		return err
	}
	return s.applyLoginCredentials(ctx, settings, job, item, in)
}

func (s *CredentialPoolService) WorkerFail(ctx context.Context, jobID int64, in WorkerFailJobInput) error {
	s.lastBeatMu.Lock()
	s.lastBeatAt = time.Now()
	s.lastBeatMu.Unlock()

	job, err := s.repo.GetJobByID(ctx, jobID)
	if err != nil || job == nil {
		return nil
	}
	errCode := truncateSafeText(strings.TrimSpace(in.ErrorCode), 64)
	if errCode == "" {
		errCode = "login_failed"
	}
	errMsg := truncateSafeText(strings.TrimSpace(in.ErrorMessage), 240)
	if errMsg == "" {
		errMsg = errCode
	}
	_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", errCode, errMsg)
	if item, _ := s.repo.GetItemByID(ctx, job.ItemID); item != nil {
		if settings, sErr := s.repo.GetSettings(ctx); sErr == nil {
			s.recordPromotionFailure(ctx, settings, item, errMsg)
		}
	}
	return nil
}

func (s *CredentialPoolService) applyLoginCredentials(ctx context.Context, settings *CredentialPoolSettings, job *CredentialPoolJob, item *CredentialPoolItem, cred WorkerCompleteJobInput) error {
	if strings.TrimSpace(cred.AccessToken) == "" || strings.TrimSpace(cred.RefreshToken) == "" {
		_ = s.repo.FinishJob(ctx, job.ID, CredentialJobFailed, "failed", "credentials_incomplete", "登录返回的 OAuth 凭据不完整")
		s.recordPromotionFailure(ctx, settings, item, "登录返回的 OAuth 凭据不完整")
		return errors.New("credentials_incomplete")
	}
	_ = s.repo.UpdateJobStage(ctx, job.ID, "creating_account")

	email := strings.TrimSpace(cred.Email)
	planType := strings.TrimSpace(cred.PlanType)
	chatgptAccountID := strings.TrimSpace(cred.ChatGPTAccountID)
	chatgptUserID := strings.TrimSpace(cred.ChatGPTUserID)
	orgID := strings.TrimSpace(cred.OrganizationID)

	if strings.TrimSpace(cred.IDToken) != "" {
		if claims, err := openai.ParseIDToken(cred.IDToken); err == nil && claims != nil {
			ui := claims.GetUserInfo()
			if ui.Email != "" {
				email = ui.Email
			}
			if ui.PlanType != "" {
				planType = ui.PlanType
			}
			if ui.ChatGPTAccountID != "" {
				chatgptAccountID = ui.ChatGPTAccountID
			}
			if ui.ChatGPTUserID != "" {
				chatgptUserID = ui.ChatGPTUserID
			}
			if ui.OrganizationID != "" {
				orgID = ui.OrganizationID
			}
		}
	}
	if email == "" {
		email = item.Email
	}
	if planType == "" && item.PlanHint != "" && item.PlanHint != "auto" {
		planType = item.PlanHint
	}

	expSec := cred.ExpiresIn
	if expSec < 3600 {
		expSec = 3600
	}
	expiresAt := time.Now().Add(time.Duration(expSec) * time.Second).UTC().Format(time.RFC3339)
	credsMap := map[string]any{
		"access_token":  strings.TrimSpace(cred.AccessToken),
		"refresh_token": strings.TrimSpace(cred.RefreshToken),
		"expires_at":    expiresAt,
		"email":         email,
	}
	if strings.TrimSpace(cred.IDToken) != "" {
		credsMap["id_token"] = strings.TrimSpace(cred.IDToken)
	}
	if planType != "" {
		credsMap["plan_type"] = planType
	}
	if chatgptAccountID != "" {
		credsMap["chatgpt_account_id"] = chatgptAccountID
	}
	if chatgptUserID != "" {
		credsMap["chatgpt_user_id"] = chatgptUserID
	}
	if orgID != "" {
		credsMap["organization_id"] = orgID
	}

	var acc *Account
	if item.BoundAccountID > 0 {
		acc, _ = s.accountRepo.GetByID(ctx, item.BoundAccountID)
	}
	if acc == nil {
		var proxyPtr *int64
		if job.ProxyID > 0 {
			pid := job.ProxyID
			proxyPtr = &pid
		} else if item.ProxyID > 0 {
			pid := item.ProxyID
			proxyPtr = &pid
		}
		accName := email
		if item.Label != "" {
			accName = item.Label + " " + email
		}
		acc = &Account{
			Name:        accName,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Credentials: credsMap,
			Extra: map[string]any{
				"openai_ws_mode":                           "ctx_pool",
				"codex_fingerprint_mode":                   "full",
				"codex_experimental_fingerprint_convergence": true,
				"credential_pool_item_id":                  item.ID,
			},
			ProxyID:     proxyPtr,
			Concurrency: max(settings.DefaultConcurrency, 1),
			Priority:    max(settings.DefaultPriority, 1),
			Status:      StatusActive,
			Schedulable: false,
		}
		if err := s.accountRepo.Create(ctx, acc); err != nil {
			_ = s.repo.FinishJob(ctx, job.ID, CredentialJobFailed, "failed", "create_account_failed", err.Error())
			s.recordPromotionFailure(ctx, settings, item, "创建本地账号失败："+err.Error())
			return err
		}
	} else {
		if acc.Credentials == nil {
			acc.Credentials = map[string]any{}
		}
		for k, v := range credsMap {
			acc.Credentials[k] = v
		}
		if err := s.accountRepo.Update(ctx, acc); err != nil {
			_ = s.repo.FinishJob(ctx, job.ID, CredentialJobFailed, "failed", "update_account_failed", err.Error())
			s.recordPromotionFailure(ctx, settings, item, "更新本地账号凭据失败："+err.Error())
			return err
		}
	}

	_ = s.repo.UpdateJobStage(ctx, job.ID, "verifying")
	if err := s.activateAccountForPool(ctx, settings, item, acc); err != nil {
		_ = s.repo.FinishJob(ctx, job.ID, CredentialJobFailed, "failed", "verify_failed", err.Error())
		return err
	}
	_ = s.repo.FinishJob(ctx, job.ID, CredentialJobSucceeded, "succeeded", "", "")
	return nil
}

// runSessionStudioJob executes remote Session Studio HTTP relogin protocol when configured.
func (s *CredentialPoolService) runSessionStudioJob(jobID int64) {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Minute)
	defer cancel()

	job, err := s.repo.GetJobByID(ctx, jobID)
	if err != nil || job == nil {
		return
	}
	item, err := s.repo.GetItemByID(ctx, job.ItemID)
	if err != nil || item == nil {
		_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", "item_missing", "候补项不存在")
		return
	}
	settings, err := s.repo.GetSettings(ctx)
	if err != nil || settings == nil || strings.TrimSpace(settings.SessionStudioURL) == "" {
		_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", "session_studio_not_configured", "未配置远程 Session Studio 地址")
		s.recordPromotionFailure(ctx, settings, item, "未配置远程 Session Studio 地址")
		return
	}
	password, err := s.vault.Decrypt(ctx, item.PasswordEnc)
	if err != nil {
		_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", "decrypt_failed", err.Error())
		s.recordPromotionFailure(ctx, settings, item, err.Error())
		return
	}
	totpSecret, _ := s.vault.Decrypt(ctx, item.TOTPSecretEnc)

	_ = s.repo.UpdateJobStage(ctx, jobID, "connecting")
	payload, _ := json.Marshal(map[string]any{
		"action":     "start",
		"email":      item.Email,
		"auth_mode":  "password_2fa",
		"password":   password,
		"mfa_secret": totpSecret,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, settings.SessionStudioURL, bytes.NewReader(payload))
	if err != nil {
		_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", "invalid_url", err.Error())
		s.recordPromotionFailure(ctx, settings, item, err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/x-ndjson, application/json")
	if settings.SessionStudioHeadersEnc != "" {
		if rawHdr, dErr := s.vault.Decrypt(ctx, settings.SessionStudioHeadersEnc); dErr == nil {
			var hdrs map[string]string
			if json.Unmarshal([]byte(rawHdr), &hdrs) == nil {
				for k, v := range hdrs {
					req.Header.Set(k, v)
				}
			}
		}
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", "transport_error", "远程登录服务连接失败")
		s.recordPromotionFailure(ctx, settings, item, "远程登录服务连接失败")
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("远程登录服务返回 HTTP %d", resp.StatusCode)
		_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", "http_error", msg)
		s.recordPromotionFailure(ctx, settings, item, msg)
		return
	}

	var result map[string]any
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 4<<20))
	scanner.Buffer(make([]byte, 0, 64<<10), 2<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) == nil {
			if _, ok := obj["credential"]; ok {
				result = obj
				break
			}
			if _, ok := obj["error"]; ok {
				result = obj
				break
			}
		}
	}
	if result == nil {
		_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", "empty_result", "远程登录未返回有效凭据")
		s.recordPromotionFailure(ctx, settings, item, "远程登录未返回有效凭据")
		return
	}
	if errObj, ok := result["error"].(map[string]any); ok {
		code, _ := errObj["code"].(string)
		if code == "" {
			code = "relogin_rejected"
		}
		_ = s.repo.FinishJob(ctx, jobID, CredentialJobFailed, "failed", code, code)
		s.recordPromotionFailure(ctx, settings, item, code)
		return
	}
	credMap, _ := result["credential"].(map[string]any)
	strField := func(k string) string {
		v, _ := credMap[k].(string)
		return strings.TrimSpace(v)
	}
	_ = s.applyLoginCredentials(ctx, settings, job, item, WorkerCompleteJobInput{
		WorkerID:         "session_studio",
		AccessToken:      strField("access_token"),
		RefreshToken:     strField("refresh_token"),
		IDToken:          strField("id_token"),
		Email:            strField("email"),
		PlanType:         strField("plan_type"),
		ChatGPTAccountID: strField("chatgpt_account_id"),
		ChatGPTUserID:    strField("chatgpt_user_id"),
		OrganizationID:   strField("organization_id"),
	})
}

func extractAccountEmailForPool(acc *Account) string {
	if acc == nil {
		return ""
	}
	if acc.Credentials != nil {
		if e, ok := acc.Credentials["email"].(string); ok && strings.TrimSpace(e) != "" {
			return strings.ToLower(strings.TrimSpace(e))
		}
	}
	if acc.Extra != nil {
		if e, ok := acc.Extra["email"].(string); ok && strings.TrimSpace(e) != "" {
			return strings.ToLower(strings.TrimSpace(e))
		}
	}
	return ""
}

func nonNegInt64(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

func truncateSafeText(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}
