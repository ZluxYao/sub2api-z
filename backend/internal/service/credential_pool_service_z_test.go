package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"
)

type memCredentialPoolRepo struct {
	mu          sync.Mutex
	settings    *CredentialPoolSettings
	items       map[int64]CredentialPoolItem
	nextItemID  int64
	jobs        map[int64]CredentialPoolJob
	nextJobID   int64
	events      []CredentialPoolEvent
	monitorStat map[int64]string
}

func newMemCredentialPoolRepo() *memCredentialPoolRepo {
	return &memCredentialPoolRepo{
		settings:    DefaultCredentialPoolSettings(),
		items:       map[int64]CredentialPoolItem{},
		nextItemID:  1,
		jobs:        map[int64]CredentialPoolJob{},
		nextJobID:   1,
		monitorStat: map[int64]string{},
	}
}

func (m *memCredentialPoolRepo) GetSettings(_ context.Context) (*CredentialPoolSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *m.settings
	cp.TargetGroupIDs = append([]int64(nil), m.settings.TargetGroupIDs...)
	return &cp, nil
}
func (m *memCredentialPoolRepo) SaveSettings(_ context.Context, s *CredentialPoolSettings) (*CredentialPoolSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *s
	cp.TargetGroupIDs = append([]int64(nil), s.TargetGroupIDs...)
	m.settings = &cp
	return &cp, nil
}
func (m *memCredentialPoolRepo) UpdateRuntimeGuardState(_ context.Context, consecutiveFailures int, autoPausedReason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings.ConsecutiveFailures = consecutiveFailures
	m.settings.AutoPausedReason = autoPausedReason
	return nil
}
func (m *memCredentialPoolRepo) ListItems(_ context.Context, status, _ string, _ int) ([]CredentialPoolItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []CredentialPoolItem
	for _, it := range m.items {
		if status != "" && status != "all" && it.Status != status {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}
func (m *memCredentialPoolRepo) GetItemByID(_ context.Context, id int64) (*CredentialPoolItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[id]
	if !ok {
		return nil, nil
	}
	return &it, nil
}
func (m *memCredentialPoolRepo) GetItemByEmail(_ context.Context, email string) (*CredentialPoolItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.Email == email {
			cp := it
			return &cp, nil
		}
	}
	return nil, nil
}
func (m *memCredentialPoolRepo) GetItemByBoundAccountID(_ context.Context, accountID int64) (*CredentialPoolItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, it := range m.items {
		if it.BoundAccountID == accountID {
			cp := it
			return &cp, nil
		}
	}
	return nil, nil
}
func (m *memCredentialPoolRepo) CreateItem(_ context.Context, item *CredentialPoolItem) (*CredentialPoolItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *item
	cp.ID = m.nextItemID
	m.nextItemID++
	cp.HasPassword = cp.PasswordEnc != ""
	cp.HasTOTP = cp.TOTPSecretEnc != ""
	cp.CreatedAt = time.Now()
	cp.UpdatedAt = cp.CreatedAt
	m.items[cp.ID] = cp
	return &cp, nil
}
func (m *memCredentialPoolRepo) UpdateItem(_ context.Context, item *CredentialPoolItem) (*CredentialPoolItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *item
	cp.HasPassword = cp.PasswordEnc != ""
	cp.HasTOTP = cp.TOTPSecretEnc != ""
	cp.UpdatedAt = time.Now()
	m.items[cp.ID] = cp
	return &cp, nil
}
func (m *memCredentialPoolRepo) DeleteItem(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, id)
	return nil
}
func (m *memCredentialPoolRepo) NextCandidates(_ context.Context, limit int) ([]CredentialPoolItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []CredentialPoolItem
	for id := int64(1); id < m.nextItemID && len(out) < limit; id++ {
		if it, ok := m.items[id]; ok && it.Status == CredentialItemCandidate {
			out = append(out, it)
		}
	}
	return out, nil
}
func (m *memCredentialPoolRepo) CreateJob(_ context.Context, job *CredentialPoolJob) (*CredentialPoolJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *job
	cp.ID = m.nextJobID
	m.nextJobID++
	cp.CreatedAt = time.Now()
	cp.UpdatedAt = cp.CreatedAt
	m.jobs[cp.ID] = cp
	return &cp, nil
}
func (m *memCredentialPoolRepo) GetJobByID(_ context.Context, id int64) (*CredentialPoolJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, nil
	}
	return &j, nil
}
func (m *memCredentialPoolRepo) ListJobs(_ context.Context, _ int) ([]CredentialPoolJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []CredentialPoolJob
	for _, j := range m.jobs {
		out = append(out, j)
	}
	return out, nil
}
func (m *memCredentialPoolRepo) ClaimNextQueuedJob(_ context.Context, workerID string) (*CredentialPoolJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id := int64(1); id < m.nextJobID; id++ {
		j, ok := m.jobs[id]
		if ok && j.Status == CredentialJobQueued && j.Engine == CredentialEngineLocalWorker {
			now := time.Now()
			j.Status = CredentialJobRunning
			j.Stage = "starting"
			j.WorkerID = workerID
			j.StartedAt = &now
			m.jobs[id] = j
			return &j, nil
		}
	}
	return nil, nil
}
func (m *memCredentialPoolRepo) UpdateJobStage(_ context.Context, jobID int64, stage string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[jobID]; ok {
		j.Stage = stage
		m.jobs[jobID] = j
	}
	return nil
}
func (m *memCredentialPoolRepo) FinishJob(_ context.Context, jobID int64, status, stage, errCode, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[jobID]; ok {
		now := time.Now()
		j.Status = status
		j.Stage = stage
		j.ErrorCode = errCode
		j.ErrorMessage = errMsg
		j.FinishedAt = &now
		m.jobs[jobID] = j
	}
	return nil
}
func (m *memCredentialPoolRepo) HasActiveJobForItem(_ context.Context, itemID int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ItemID == itemID && (j.Status == CredentialJobQueued || j.Status == CredentialJobRunning) {
			return true, nil
		}
	}
	return false, nil
}
func (m *memCredentialPoolRepo) FailStaleRunningJobs(_ context.Context, _ time.Time) (int64, error) {
	return 0, nil
}
func (m *memCredentialPoolRepo) AppendEvent(_ context.Context, ev *CredentialPoolEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *ev
	cp.ID = int64(len(m.events) + 1)
	cp.CreatedAt = time.Now()
	m.events = append(m.events, cp)
	return nil
}
func (m *memCredentialPoolRepo) ListEvents(_ context.Context, _ int) ([]CredentialPoolEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]CredentialPoolEvent(nil), m.events...), nil
}
func (m *memCredentialPoolRepo) CountEventsSince(_ context.Context, eventType string, since time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, ev := range m.events {
		if ev.EventType == eventType && !ev.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}
func (m *memCredentialPoolRepo) GetMonitorStatuses(_ context.Context, ids []int64) (map[int64]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[int64]string{}
	for _, id := range ids {
		if st, ok := m.monitorStat[id]; ok {
			out[id] = st
		}
	}
	return out, nil
}

type memPoolAccountRepo struct {
	AccountRepository
	mu       sync.Mutex
	accounts map[int64]*Account
	nextID   int64
}

func newMemPoolAccountRepo() *memPoolAccountRepo {
	return &memPoolAccountRepo{accounts: map[int64]*Account{}, nextID: 100}
}
func (m *memPoolAccountRepo) Create(_ context.Context, a *Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a.ID = m.nextID
	m.nextID++
	cp := *a
	m.accounts[cp.ID] = &cp
	return nil
}
func (m *memPoolAccountRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.accounts[id]
	if !ok {
		return nil, nil
	}
	cp := *a
	cp.GroupIDs = append([]int64(nil), a.GroupIDs...)
	return &cp, nil
}
func (m *memPoolAccountRepo) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Account
	for _, id := range ids {
		if a, ok := m.accounts[id]; ok {
			cp := *a
			out = append(out, &cp)
		}
	}
	return out, nil
}
func (m *memPoolAccountRepo) Update(_ context.Context, a *Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *a
	cp.GroupIDs = append([]int64(nil), a.GroupIDs...)
	m.accounts[cp.ID] = &cp
	return nil
}
func (m *memPoolAccountRepo) Delete(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.accounts, id)
	return nil
}
func (m *memPoolAccountRepo) ListByPlatform(_ context.Context, platform string) ([]Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Account
	for _, a := range m.accounts {
		if a.Platform == platform {
			cp := *a
			cp.GroupIDs = append([]int64(nil), a.GroupIDs...)
			out = append(out, cp)
		}
	}
	return out, nil
}
func (m *memPoolAccountRepo) SetSchedulable(_ context.Context, id int64, schedulable bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.accounts[id]; ok {
		a.Schedulable = schedulable
	}
	return nil
}
func (m *memPoolAccountRepo) BindGroups(_ context.Context, id int64, groupIDs []int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a, ok := m.accounts[id]; ok {
		a.GroupIDs = append([]int64(nil), groupIDs...)
	}
	return nil
}

func makeFakeIDToken(email, plan string) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	claims, _ := json.Marshal(map[string]any{
		"email": email,
		"exp":   time.Now().Add(time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_plan_type":  plan,
			"chatgpt_account_id": "acct_" + email,
			"chatgpt_user_id":    "user_" + email,
		},
	})
	body := base64.RawURLEncoding.EncodeToString(claims)
	return fmt.Sprintf("%s.%s.sig", hdr, body)
}

func TestCredentialPoolKickDeadAndDegradedThenReplenishWithWorker(t *testing.T) {
	repo := newMemCredentialPoolRepo()
	accRepo := newMemPoolAccountRepo()
	vault := NewCredentialVault(t.TempDir(), nil)
	ctx := context.Background()

	// Seed 3 accounts in target group 10: 1 healthy, 1 dead (401), 1 degraded (monitor).
	accRepo.accounts[1] = &Account{ID: 1, Name: "team-healthy", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, GroupIDs: []int64{10}}
	accRepo.accounts[2] = &Account{ID: 2, Name: "team-dead", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusError, ErrorMessage: "401 invalid_grant", Schedulable: true, GroupIDs: []int64{10}}
	accRepo.accounts[3] = &Account{ID: 3, Name: "team-degraded", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, GroupIDs: []int64{10}}
	// Plus 1 standby OAuth account ready to be bound as candidate.
	accRepo.accounts[4] = &Account{ID: 4, Name: "team-standby", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: false, Credentials: map[string]any{"access_token": "tok_standby", "email": "standby@example.com"}}
	repo.monitorStat[3] = AccountMonitorStatusDegraded

	svc := &CredentialPoolService{
		repo:        repo,
		accountRepo: accRepo,
		vault:       vault,
		workerToken: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		ctx:         ctx,
	}

	// Configure min_online_count = 3 on group 10, kick dead & degraded.
	enabled := true
	minOnline := 3
	_, err := svc.UpdateSettings(ctx, UpdateCredentialPoolSettingsInput{
		Enabled:        &enabled,
		TargetGroupIDs: []int64{10},
		MinOnlineCount: &minOnline,
	})
	if err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}

	// Bind standby OAuth account #4 and batch-import 1 password+2FA candidate.
	bindRes, err := svc.BindStandbyAccounts(ctx, BindStandbyAccountsInput{AccountIDs: []int64{4}, Label: "batch-A", PlanHint: "team"})
	if err != nil || bindRes.Imported != 1 {
		t.Fatalf("BindStandbyAccounts unexpected result: res=%+v err=%v", bindRes, err)
	}
	impRes, err := svc.BatchImportCredentials(ctx, BatchImportCredentialsInput{
		Lines:    "fresh@example.com----SecretPass123----JBSWY3DPEHPK3PXP\n",
		Label:    "batch-A",
		PlanHint: "team",
	})
	if err != nil || impRes.Imported != 1 {
		t.Fatalf("BatchImportCredentials unexpected result: res=%+v err=%v", impRes, err)
	}

	// Run one cycle: should kick #2 (dead) and #3 (degraded), immediately promote #4 (standby OAuth),
	// and queue a local_worker login job for fresh@example.com!
	summary, err := svc.RunCycle(ctx)
	if err != nil {
		t.Fatalf("RunCycle failed: %v", err)
	}
	if summary.KickedCount != 2 || summary.PromotedCount != 1 || summary.QueuedLoginCount != 1 {
		t.Fatalf("unexpected cycle summary: %+v", summary)
	}
	if accRepo.accounts[2].Schedulable || len(accRepo.accounts[2].GroupIDs) != 0 {
		t.Fatalf("expected dead account #2 to be paused and removed from target group, got %+v", accRepo.accounts[2])
	}
	if accRepo.accounts[3].Schedulable || len(accRepo.accounts[3].GroupIDs) != 0 {
		t.Fatalf("expected degraded account #3 to be paused and removed from target group, got %+v", accRepo.accounts[3])
	}
	if !accRepo.accounts[4].Schedulable || len(accRepo.accounts[4].GroupIDs) != 1 || accRepo.accounts[4].GroupIDs[0] != 10 {
		t.Fatalf("expected standby account #4 to be promoted to group 10 and schedulable, got %+v", accRepo.accounts[4])
	}

	// Local worker claims the queued 2FA job, verifies decrypted secrets, and completes it!
	claimed, err := svc.WorkerClaim(ctx, "worker-1")
	if err != nil || claimed == nil {
		t.Fatalf("expected worker to claim job, got claimed=%+v err=%v", claimed, err)
	}
	if claimed.Email != "fresh@example.com" || claimed.Password != "SecretPass123" || claimed.TOTPSecret != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("unexpected claimed credentials: %+v", claimed)
	}
	if err := svc.WorkerComplete(ctx, claimed.JobID, WorkerCompleteJobInput{
		WorkerID:     "worker-1",
		AccessToken:  "at_fresh",
		RefreshToken: "rt_fresh",
		IDToken:      makeFakeIDToken("fresh@example.com", "team"),
		ExpiresIn:    3600,
	}); err != nil {
		t.Fatalf("WorkerComplete failed: %v", err)
	}

	// Verify pool now has 3 healthy online accounts (#1, #4, and newly created #100)!
	ov, err := svc.GetOverview(ctx)
	if err != nil {
		t.Fatalf("GetOverview failed: %v", err)
	}
	if ov.OnlineHealthyCount != 3 || ov.ActiveItemCount != 2 || ov.CandidateCount != 0 || !ov.WorkerOnline {
		t.Fatalf("unexpected overview after replenish: %+v", ov)
	}
}
