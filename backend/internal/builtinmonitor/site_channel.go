package builtinmonitor

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
)

// Site channels are probe targets only. A negative, JS-safe ID keeps each
// key's queue, timers, history and timeline separate from real account IDs.
type SiteChannel struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Policy string `json:"policy_id"`
	Sealed string `json:"sealed"`
}

func (c Config) siteChannel(id int64) (SiteChannel, bool) {
	for _, ch := range c.SiteChannels {
		if ch.ID == id {
			return ch, true
		}
	}
	return SiteChannel{}, false
}

func (c Config) siteAccounts() []Account {
	var rows []Account
	for _, ch := range c.SiteChannels {
		rows = append(rows, Account{ID: ch.ID, Name: ch.Name, Schedulable: true})
	}
	return rows
}

func (c Config) validateSiteChannels() error {
	if len(c.SiteChannels) > 100 {
		return errors.New("本站检测通道最多 100 个")
	}
	seen := map[int64]bool{}
	for i := range c.SiteChannels {
		ch := &c.SiteChannels[i]
		ch.Name = strings.TrimSpace(ch.Name)
		if ch.ID >= 0 || ch.ID < -1<<52 || ch.Name == "" || len(ch.Name) > 160 || seen[ch.ID] {
			return errors.New("本站检测通道名称无效或 Key 重复")
		}
		seen[ch.ID] = true
		raw, err := base64.RawURLEncoding.DecodeString(ch.Sealed)
		if err != nil || len(raw) < 36 || len(raw) > 1052 {
			return errors.New("请重新填写本站 API Key")
		}
		if ch.Policy != "off" && c.policy(ch.Policy).ID == "" {
			return errors.New("本站检测通道引用的策略不存在：" + ch.Name)
		}
	}
	return nil
}

// The wrapping key stays in plugin KV. Only the authenticated ciphertext
// leaves the plugin, so a configuration read never returns the API key.
func (s *Service) siteWrappingKey(ctx context.Context, h pluginv1.HostServiceClient, create bool) ([]byte, error) {
	s.siteKeyMu.Lock()
	defer s.siteKeyMu.Unlock()
	const key = "site.wrap"
	v, err := h.KVGet(ctx, &pluginv1.KVGetRequest{Namespace: supplierNS, Key: key})
	if err != nil {
		return nil, errors.New("无法读取本站检测密钥")
	}
	if v.GetFound() && len(v.Value) == 32 {
		return v.Value, nil
	}
	if !create || v.GetFound() {
		return nil, errors.New("本站检测密钥不可用，请重新绑定 Key")
	}
	b := make([]byte, 32)
	rand.Read(b)
	if _, err = h.KVSet(ctx, &pluginv1.KVSetRequest{Namespace: supplierNS, Key: key, Value: b}); err != nil {
		return nil, errors.New("无法保存本站检测密钥")
	}
	return b, nil
}

func siteCipher(wrap []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(wrap)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func siteChannelID(wrap []byte, key string) int64 {
	mac := hmac.New(sha256.New, wrap)
	mac.Write([]byte("site-channel/" + key))
	return -1 - int64(binary.BigEndian.Uint64(mac.Sum(nil))>>12)
}

func siteAAD(id int64) []byte { return []byte(fmt.Sprintf("site-channel/%d", id)) }

func (s *Service) siteURL() string {
	return strings.TrimSuffix(s.adminBase(), "/api/v1") + "/v1"
}

var siteHTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s *Service) sealSiteChannel(ctx context.Context, h pluginv1.HostServiceClient, key string) (SiteChannel, error) {
	key = strings.TrimSpace(key)
	if !fullSupplierKey(key) || len(key) > 1024 {
		return SiteChannel{}, errors.New("请填写完整的本站 API Key")
	}
	// Check the key without issuing a billable completion. The gateway alone
	// determines the group; no destination or routing override comes from the UI.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.siteURL()+"/models", nil)
	if err != nil {
		return SiteChannel{}, errors.New("本站接口地址无效")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := siteHTTP.Do(req)
	if err != nil {
		return SiteChannel{}, errors.New("无法连接本站模型接口，请稍后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return SiteChannel{}, fmt.Errorf("本站 Key 校验失败（HTTP %d），请检查 Key 和通道权限", resp.StatusCode)
	}
	var models struct {
		Data []json.RawMessage `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&models) != nil || models.Data == nil {
		return SiteChannel{}, errors.New("本站模型列表格式异常")
	}
	wrap, err := s.siteWrappingKey(ctx, h, true)
	if err != nil {
		return SiteChannel{}, err
	}
	aead, err := siteCipher(wrap)
	if err != nil {
		return SiteChannel{}, errors.New("无法加密本站 Key")
	}
	id := siteChannelID(wrap, key)
	sealed := aead.Seal(nil, nil, []byte(key), siteAAD(id))
	return SiteChannel{ID: id, Sealed: base64.RawURLEncoding.EncodeToString(sealed)}, nil
}

func (s *Service) siteToken(ctx context.Context, h pluginv1.HostServiceClient, id int64) (string, error) {
	s.mu.Lock()
	ch, ok := s.config.siteChannel(id)
	s.mu.Unlock()
	if !ok {
		return "", errors.New("本站检测通道已移除")
	}
	wrap, err := s.siteWrappingKey(ctx, h, false)
	if err != nil {
		return "", err
	}
	aead, err := siteCipher(wrap)
	if err != nil {
		return "", errors.New("无法解密本站 Key")
	}
	sealed, _ := base64.RawURLEncoding.DecodeString(ch.Sealed)
	plain, err := aead.Open(nil, nil, sealed, siteAAD(id))
	if err != nil || siteChannelID(wrap, string(plain)) != id {
		return "", errors.New("本站 Key 已失效，请重新绑定")
	}
	return string(plain), nil
}
