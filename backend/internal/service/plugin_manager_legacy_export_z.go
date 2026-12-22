package service

import (
	"context"
	"database/sql"
	"errors"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	"google.golang.org/grpc"
)

// sub2api-z: 只读访问已安装插件的配置与 KV，并为原生内置账号检测提供进程内 HostServiceClient（零 gRPC / 零子进程）。

// LegacyPluginDataSource abstracts read-only access to an installed plugin's decrypted config and KV store.
type LegacyPluginDataSource interface {
	GetLegacyPluginInstallation(ctx context.Context, pluginKey string) (version string, state string, configJSON []byte, found bool, err error)
	GetLegacyPluginKVStore() PluginKVStore
}

// GetLegacyPluginInstallation reads and decrypts the config of a plugin identified by pluginKey.
func (m *PluginManager) GetLegacyPluginInstallation(ctx context.Context, pluginKey string) (string, string, []byte, bool, error) {
	if m == nil || m.repo == nil {
		return "", "", nil, false, nil
	}
	inst, err := m.repo.GetByKey(ctx, pluginKey)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", nil, false, nil
		}
		if inst == nil {
			return "", "", nil, false, nil
		}
		return "", "", nil, false, err
	}
	if inst == nil {
		return "", "", nil, false, nil
	}
	raw, err := m.decryptConfig(inst)
	if err != nil {
		return inst.Version, inst.State, nil, true, err
	}
	return inst.Version, inst.State, []byte(raw), true, nil
}

// IsPluginActiveByKey reports whether an installed external plugin is currently enabled or starting.
func (m *PluginManager) IsPluginActiveByKey(ctx context.Context, pluginKey string) bool {
	if m == nil || m.repo == nil {
		return false
	}
	inst, err := m.repo.GetByKey(ctx, pluginKey)
	if err != nil || inst == nil {
		return false
	}
	return inst.State == "enabled" || inst.State == "starting"
}

// EncryptBuiltinConfig encrypts a JSON config blob using the host's configured SecretEncryptor.
func (m *PluginManager) EncryptBuiltinConfig(plaintext []byte) (string, error) {
	if m == nil || m.encryptor == nil {
		return string(plaintext), nil
	}
	return m.encryptor.Encrypt(string(plaintext))
}

// DecryptBuiltinConfig decrypts an encrypted config blob saved by EncryptBuiltinConfig.
func (m *PluginManager) DecryptBuiltinConfig(ciphertext string) ([]byte, error) {
	if ciphertext == "" {
		return nil, nil
	}
	if m == nil || m.encryptor == nil {
		return []byte(ciphertext), nil
	}
	plain, err := m.encryptor.Decrypt(ciphertext)
	if err != nil {
		return nil, err
	}
	return []byte(plain), nil
}

// GetLegacyPluginKVStore exposes the host plugin KV store for read-only migration imports.
func (m *PluginManager) GetLegacyPluginKVStore() PluginKVStore {
	if m == nil {
		return nil
	}
	return m.kvStore
}

// NewBuiltinMonitorHostClient builds a zero-IPC in-process HostServiceClient backed by the host's
// real PluginKVStore and PluginAccountDirectory under pluginKey (sharing existing Redis KV data).
func (m *PluginManager) NewBuiltinMonitorHostClient(pluginKey string) pluginv1.HostServiceClient {
	if m == nil {
		return nil
	}
	scope := newPluginAccountScope(pluginAccountScopeEntry{
		Platform:    PlatformOpenAI,
		AccountType: AccountTypeOAuth,
	})
	m.mu.Lock()
	directory := m.accountDirectory
	m.mu.Unlock()
	return &inProcessHostServiceClient{
		srv: newPluginHostServiceServer(pluginKey, m.kvStore, directory, scope),
	}
}

type inProcessHostServiceClient struct {
	srv *pluginHostServiceServer
}

func (c *inProcessHostServiceClient) KVGet(ctx context.Context, in *pluginv1.KVGetRequest, _ ...grpc.CallOption) (*pluginv1.KVGetResponse, error) {
	return c.srv.KVGet(ctx, in)
}

func (c *inProcessHostServiceClient) KVSet(ctx context.Context, in *pluginv1.KVSetRequest, _ ...grpc.CallOption) (*pluginv1.KVSetResponse, error) {
	return c.srv.KVSet(ctx, in)
}

func (c *inProcessHostServiceClient) KVDelete(ctx context.Context, in *pluginv1.KVDeleteRequest, _ ...grpc.CallOption) (*pluginv1.KVDeleteResponse, error) {
	return c.srv.KVDelete(ctx, in)
}

func (c *inProcessHostServiceClient) KVList(ctx context.Context, in *pluginv1.KVListRequest, _ ...grpc.CallOption) (*pluginv1.KVListResponse, error) {
	return c.srv.KVList(ctx, in)
}

func (c *inProcessHostServiceClient) ListAccounts(ctx context.Context, in *pluginv1.ListAccountsRequest, _ ...grpc.CallOption) (*pluginv1.ListAccountsResponse, error) {
	return c.srv.ListAccounts(ctx, in)
}

func (c *inProcessHostServiceClient) ResolveOutboundIdentity(ctx context.Context, in *pluginv1.ResolveOutboundIdentityRequest, _ ...grpc.CallOption) (*pluginv1.ResolveOutboundIdentityResponse, error) {
	return c.srv.ResolveOutboundIdentity(ctx, in)
}
