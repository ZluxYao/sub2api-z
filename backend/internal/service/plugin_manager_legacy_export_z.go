package service

import (
	"context"
	"database/sql"
	"errors"
)

// sub2api-z: 只读访问已安装插件的配置与 KV（用于一键导入旧 account-monitor 插件数据，不修改原插件）。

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
		// Some repo implementations return wrapped not-found errors.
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

// GetLegacyPluginKVStore exposes the host plugin KV store for read-only migration imports.
func (m *PluginManager) GetLegacyPluginKVStore() PluginKVStore {
	if m == nil {
		return nil
	}
	return m.kvStore
}
