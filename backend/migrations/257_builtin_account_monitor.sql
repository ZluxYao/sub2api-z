-- sub2api-z: 原生内置账号检测（builtinmonitor）加密配置持久化表（独立表，不修改原版表）。
-- 首次启动若本表为空，将自动从 sub2api_plugin_installations (local.account-monitor) 只读迁移初始配置；
-- 后续保存完全独立，即使停用或卸载旧插件也可独立运行并保留全部配置。

CREATE TABLE IF NOT EXISTS account_monitor_builtin_config (
    plugin_key VARCHAR(160) PRIMARY KEY,
    config_encrypted TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
