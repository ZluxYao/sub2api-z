package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// sub2api-z: 凭据管理 AES-256-GCM 独立加密保险箱。
// 优先读环境变量 SUB2API_CREDENTIAL_KEY，否则自动在数据目录 secrets/credential-pool.key 生成并持久化
// （目录不可写时自动回落到 settings 表），开箱即用无需手动配置环境变量。

const (
	credentialVaultEnvKey     = "SUB2API_CREDENTIAL_KEY"
	credentialVaultSettingKey = "credential_pool_vault_key_z"
	credentialVaultPrefix     = "v1:"
)

type CredentialVault struct {
	mu          sync.RWMutex
	key         []byte
	source      string // env | file | db
	keyPath     string
	settingRepo SettingRepository
}

type CredentialVaultStatus struct {
	Ready  bool   `json:"ready"`
	Source string `json:"source"` // env | file | db | unset
}

func NewCredentialVault(dataDir string, settingRepo SettingRepository) *CredentialVault {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = "./data"
	}
	return &CredentialVault{
		keyPath:     filepath.Join(dir, "secrets", "credential-pool.key"),
		settingRepo: settingRepo,
	}
}

func (v *CredentialVault) Status() CredentialVaultStatus {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return CredentialVaultStatus{
		Ready:  len(v.key) == 32,
		Source: v.source,
	}
}

func decodeVaultKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("empty key")
	}
	if len(raw) == 64 {
		if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, errors.New("credential vault key must be 32 bytes (64 hex chars or base64)")
}

// EnsureReady loads an existing key or lazily initializes a new 32-byte AES-256 key.
func (v *CredentialVault) EnsureReady(ctx context.Context) error {
	v.mu.RLock()
	if len(v.key) == 32 {
		v.mu.RUnlock()
		return nil
	}
	v.mu.RUnlock()

	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.key) == 32 {
		return nil
	}

	// 1. Explicit environment variable wins.
	if envRaw := strings.TrimSpace(os.Getenv(credentialVaultEnvKey)); envRaw != "" {
		k, err := decodeVaultKey(envRaw)
		if err != nil {
			return fmt.Errorf("%s 无效: %w", credentialVaultEnvKey, err)
		}
		v.key = k
		v.source = "env"
		return nil
	}

	// 2. Existing key file on disk.
	if v.keyPath != "" {
		if raw, err := os.ReadFile(v.keyPath); err == nil {
			if k, decErr := decodeVaultKey(string(raw)); decErr == nil {
				v.key = k
				v.source = "file"
				return nil
			}
		}
	}

	// 3. Existing key in settings table (DB fallback).
	if v.settingRepo != nil && ctx != nil {
		if dbVal, err := v.settingRepo.GetValue(ctx, credentialVaultSettingKey); err == nil && strings.TrimSpace(dbVal) != "" {
			if k, decErr := decodeVaultKey(dbVal); decErr == nil {
				v.key = k
				v.source = "db"
				return nil
			}
		}
	}

	// 4. Generate a fresh 32-byte random key and persist it (file first, then DB fallback).
	fresh := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, fresh); err != nil {
		return fmt.Errorf("生成凭据加密密钥失败: %w", err)
	}
	encoded := hex.EncodeToString(fresh)
	if v.keyPath != "" {
		if err := os.MkdirAll(filepath.Dir(v.keyPath), 0700); err == nil {
			if err := os.WriteFile(v.keyPath, []byte(encoded+"\n"), 0600); err == nil {
				v.key = fresh
				v.source = "file"
				return nil
			}
		}
	}
	if v.settingRepo != nil && ctx != nil {
		if err := v.settingRepo.Set(ctx, credentialVaultSettingKey, encoded); err == nil {
			v.key = fresh
			v.source = "db"
			return nil
		}
	}
	return errors.New("无法初始化凭据加密密钥，请检查数据目录权限或设置 SUB2API_CREDENTIAL_KEY")
}

func (v *CredentialVault) Encrypt(ctx context.Context, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if err := v.EnsureReady(ctx); err != nil {
		return "", err
	}
	v.mu.RLock()
	key := v.key
	v.mu.RUnlock()

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return credentialVaultPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (v *CredentialVault) Decrypt(ctx context.Context, ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if !strings.HasPrefix(ciphertext, credentialVaultPrefix) {
		return "", errors.New("凭据密文格式无效")
	}
	if err := v.EnsureReady(ctx); err != nil {
		return "", err
	}
	v.mu.RLock()
	key := v.key
	v.mu.RUnlock()

	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(ciphertext, credentialVaultPrefix))
	if err != nil {
		return "", errors.New("凭据密文解码失败")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("凭据密文长度无效")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", errors.New("凭据解密失败，请确认加密密钥文件未丢失")
	}
	return string(plain), nil
}
