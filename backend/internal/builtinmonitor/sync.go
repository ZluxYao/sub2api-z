package builtinmonitor

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// External sync with the account manager. The manager pulls channel states and
// pushes GPT registration dates for the accounts it matched, with one token.
const (
	syncNamespace   = "sync"
	syncMaxItems    = 5000
	syncBodyLimit   = 1 << 20
	syncStateFormat = 1
)

var syncTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)

func validSyncToken(token string) error {
	if token != "" && !syncTokenPattern.MatchString(token) {
		return errors.New("同步 Token 须为 32–128 位字母、数字、下划线或连字符")
	}
	return nil
}

// syncTokenHeader survives reverse proxies that clear Authorization (the
// documented proxy config does). Authorization: Bearer is still accepted.
const syncTokenHeader = "X-Account-Monitor-Sync-Token"

// syncAuthorized compares the sync token in constant time.
func (s *Service) syncAuthorized(r *http.Request) bool {
	s.mu.Lock()
	token := s.config.SyncToken
	s.mu.Unlock()
	given := strings.TrimSpace(r.Header.Get(syncTokenHeader))
	if given == "" {
		given = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	return token != "" && len(given) == len(token) && subtle.ConstantTimeCompare([]byte(given), []byte(token)) == 1
}

type SyncAccount struct {
	AccountID   int64      `json:"account_id"`
	Name        string     `json:"name"`
	Email       string     `json:"email,omitempty"`      // official account email when known
	NameEmail   string     `json:"name_email,omitempty"` // email at the end of the account name
	Channel     string     `json:"channel"`
	ChannelName string     `json:"channel_name"`
	Status      string     `json:"status"` // normal or degraded
	Mode        string     `json:"mode"`   // auto or manual (manual when automatic dispatch is off)
	Since       *time.Time `json:"since,omitempty"`
	// Rounds are the latest check runs, newest first (v0.5.25+).
	Rounds []SyncRound `json:"rounds"`
}

type SyncStates struct {
	Format       int           `json:"format"`
	GeneratedAt  time.Time     `json:"generated_at"`
	Dispatch     bool          `json:"dispatch_enabled"`
	HasTimelines bool          `json:"has_timelines,omitempty"`
	Accounts     []SyncAccount `json:"accounts"`
}

type SyncTimelineAccount struct {
	AccountID   int64         `json:"account_id"`
	Name        string        `json:"name"`
	Email       string        `json:"email,omitempty"`      // official account email when known
	NameEmail   string        `json:"name_email,omitempty"` // email at the end of the account name
	Channel     string        `json:"channel,omitempty"`
	ChannelName string        `json:"channel_name,omitempty"`
	Mode        string        `json:"mode"`
	Timeline    *TimelineView `json:"timeline,omitempty"`
}

type SyncTimelines struct {
	Format      int                   `json:"format"`
	GeneratedAt time.Time             `json:"generated_at"`
	Accounts    []SyncTimelineAccount `json:"accounts"`
}

// accountEmailsLocked returns the official email (when read with the admin
// key) and the email at the end of the account name.
func (s *Service) accountEmailsLocked(a Account) (string, string) {
	official := ""
	if email := s.dispatch.emails[a.ID]; email != "" {
		official = emailOf(email, "")
	}
	return official, emailOf("", a.Name)
}

func (s *Service) syncStates() (SyncStates, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || s.state.RefreshedAt.IsZero() {
		return SyncStates{}, errors.New("账号目录尚未读取，请稍后重试")
	}
	// Status mode keeps the three states itself; group mode reads them from the bound groups.
	if !s.config.statusMode() && (s.config.Naming == nil || len(s.config.Naming.Channels) != 3) {
		return SyncStates{}, errors.New("插件尚未在统一命名中绑定 0、1、2 三个通道")
	}
	dispatching := s.config.Dispatch != nil && s.config.Dispatch.Enabled
	out := SyncStates{Format: syncStateFormat, GeneratedAt: time.Now().UTC(), Dispatch: dispatching, HasTimelines: true, Accounts: []SyncAccount{}}
	for _, a := range s.accounts {
		if a.isAPIKey() {
			continue
		}
		code, ok := s.channelLocked(a)
		if !ok {
			continue
		}
		official, fromName := s.accountEmailsLocked(a)
		item := SyncAccount{AccountID: a.ID, Name: a.Name, Email: official, NameEmail: fromName, Channel: code, ChannelName: channelNames[code], Status: "normal", Mode: "manual", Rounds: s.syncRoundsLocked(a)}
		// Detection conclusions drive status; channel 1 is only a buffer.
		if len(item.Rounds) > 0 && item.Rounds[0].Result == "degraded" {
			item.Status = "degraded"
		}
		if dispatching && !s.dispatch.manual[a.ID] && s.stops.held[a.ID] == nil {
			item.Mode = "auto"
		}
		if e := s.dispatch.entries[a.ID]; e != nil && e.Channel == code && !e.Since.IsZero() {
			since := e.Since.UTC()
			item.Since = &since
		}
		out.Accounts = append(out.Accounts, item)
	}
	return out, nil
}

// syncTimelines returns the full normal/degraded status timeline for every
// OpenAI OAuth account currently in the plugin directory, even when not bound
// to a 0/1/2 naming channel.
func (s *Service) syncTimelines() (SyncTimelines, error) {
	s.mu.Lock()
	host, eventsLoaded := s.host, s.dispatch.eventsLoaded
	s.mu.Unlock()
	if host != nil && !eventsLoaded {
		s.loadDispatchEvents(host)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || s.state.RefreshedAt.IsZero() {
		return SyncTimelines{}, errors.New("账号目录尚未读取，请稍后重试")
	}
	dispatching := s.config.Dispatch != nil && s.config.Dispatch.Enabled
	out := SyncTimelines{Format: syncStateFormat, GeneratedAt: time.Now().UTC(), Accounts: []SyncTimelineAccount{}}
	for _, a := range s.accounts {
		if a.isAPIKey() {
			continue
		}
		official, fromName := s.accountEmailsLocked(a)
		item := SyncTimelineAccount{
			AccountID: a.ID,
			Name:      a.Name,
			Email:     official,
			NameEmail: fromName,
			Mode:      "manual",
			Timeline:  s.timelineViewLocked(a.ID, 0),
		}
		if code, ok := s.channelLocked(a); ok {
			item.Channel = code
			item.ChannelName = channelNames[code]
		}
		if dispatching && !s.dispatch.manual[a.ID] && s.stops.held[a.ID] == nil {
			item.Mode = "auto"
		}
		out.Accounts = append(out.Accounts, item)
	}
	return out, nil
}

type syncRegistration struct {
	Email        string     `json:"email"`
	RegisteredAt *time.Time `json:"registered_at"`
}

type registrationStore struct {
	ReceivedAt time.Time            `json:"received_at"`
	Items      map[string]time.Time `json:"items"`
}

func (s *Service) storeRegistrations(ctx context.Context, items []syncRegistration) (int, int, error) {
	if len(items) > syncMaxItems {
		return 0, 0, errors.New("一次最多同步 5000 个账号")
	}
	store := registrationStore{ReceivedAt: time.Now().UTC(), Items: map[string]time.Time{}}
	for _, item := range items {
		email := strings.ToLower(strings.TrimSpace(item.Email))
		if !emailPattern.MatchString(email) || len(email) > 320 {
			return 0, 0, errors.New("邮箱格式无效：" + clip(item.Email, 60))
		}
		if item.RegisteredAt != nil {
			at := item.RegisteredAt.UTC()
			if at.Year() < 2015 || at.After(time.Now().Add(time.Hour)) {
				return 0, 0, errors.New("注册时间超出合理范围：" + email)
			}
			store.Items[email] = at
		}
	}
	s.mu.Lock()
	host := s.host
	s.mu.Unlock()
	if host == nil {
		return 0, 0, errors.New("宿主服务未连接")
	}
	data, _ := json.Marshal(store)
	kvCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := host.KVSet(kvCtx, &pluginv1.KVSetRequest{Namespace: syncNamespace, Key: "registrations", Value: data}); err != nil {
		return 0, 0, errors.New("保存注册时间失败")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.registrations = store
	matched := 0
	for _, a := range s.accounts {
		if s.registeredAtLocked(a) != nil {
			matched++
		}
	}
	return len(store.Items), matched, nil
}

func (s *Service) loadRegistrations(host pluginv1.HostServiceClient) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := host.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: syncNamespace, Key: "registrations"})
	if err != nil || !v.GetFound() {
		return
	}
	var store registrationStore
	if json.Unmarshal(v.Value, &store) != nil {
		return
	}
	s.mu.Lock()
	if s.registrations.ReceivedAt.Before(store.ReceivedAt) {
		s.registrations = store
	}
	s.mu.Unlock()
}

func (s *Service) registeredAtLocked(a Account) *time.Time {
	official, fromName := s.accountEmailsLocked(a)
	for _, email := range []string{fromName, official} {
		if at, ok := s.registrations.Items[strings.ToLower(email)]; ok && email != "" {
			return &at
		}
	}
	return nil
}

// serveSync handles the token-authenticated account manager endpoints.
func (s *Service) serveSync(w http.ResponseWriter, r *http.Request, path string, fail func(int, string)) {
	if !s.syncAuthorized(r) {
		fail(401, "同步 Token 无效或未开启同步")
		return
	}
	switch {
	case path == "sync/states" && r.Method == http.MethodGet:
		states, err := s.syncStates()
		if err != nil {
			fail(503, err.Error())
			return
		}
		_ = json.NewEncoder(w).Encode(states)
	case path == "sync/timelines" && r.Method == http.MethodGet:
		timelines, err := s.syncTimelines()
		if err != nil {
			fail(503, err.Error())
			return
		}
		_ = json.NewEncoder(w).Encode(timelines)
	case path == "sync/registrations" && r.Method == http.MethodPost:
		var body struct {
			Items []syncRegistration `json:"items"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, syncBodyLimit))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&body) != nil || decoder.Decode(new(any)) != io.EOF {
			fail(400, "注册时间数据格式无效")
			return
		}
		stored, matched, err := s.storeRegistrations(r.Context(), body.Items)
		if err != nil {
			fail(400, err.Error())
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]int{"stored": stored, "matched": matched})
	default:
		fail(404, "接口不存在")
	}
}
