# sub2api-z · 项目说明

本文件描述 `sub2api-z` 当前状态与二开改动全景，供新开对话窗口快速接续。维护日期：2026-12-24。
开发约定见 [AGENTS.md](../../AGENTS.md)，任务与待办见 [TASKS.md](TASKS.md)，完整变更与验证日志见 [DEVELOPMENT_LOG.md](DEVELOPMENT_LOG.md)。

---

## 1. 仓库与上游基线

| 项目 | 说明 |
|------|------|
| **仓库目录** | `sub2api-z/`（独立 Git 仓库） |
| **上游仓库 (`upstream`)** | `https://github.com/Wei-Shaw/sub2api.git`（已禁用 push 防误推） |
| **远端仓库 (`origin`)** | `https://github.com/ZluxYao/sub2api-z.git`（当前 Public，未来可随时一键切 Private 转内部） |
| **当前上游基线版本** | **`v0.2.32`**（commit `998890b2d`，含 Claude 5.6、组合分组自定义选号错误、国产模型目录/定价与 Codex/OAuth 修复） |
| **当前二开版本** | **`v0.2.32-z.20`**（遵循 `v<官方版>-z.<累计序号>` 标准 SemVer，同步官方时 `-z.` 序号保持不变，0 改动兼容官方 Release Actions） |
| **官方镜像分支** | `main`（严格只快进同步 `upstream/main`，禁止直接提交二开） |
| **二开主分支** | `main-z`（当前开发分支，已合并官方 `v0.2.32`） |
| **参考仓库（只读）** | `../sub2api-zuchengchen`（`zuchengchen/sub2api`，仅按需参考不直接合并） |

---

## 2. 技术栈与目录结构

- **后端**（`backend/`）：Go `1.27.5` + Gin + Ent ORM + Google Wire + PostgreSQL 18 + Redis 8
  - `backend/cmd/server/`：服务入口与版本文件 `VERSION`
  - `backend/internal/handler/`：HTTP / Admin / Gateway 接口层
  - `backend/internal/service/`：核心业务、调度、计费、上游转发与协议适配
  - `backend/internal/repository/` + `backend/ent/schema/` + `backend/migrations/`：数据模型与 SQL 迁移（基线最新迁移号：`253_group_image_price_8k.sql`；二开新增：`254_backfill_codex_fingerprint_default_full.sql`、`255_account_lifecycle.sql`、`256_account_monitor.sql`、`257_builtin_account_monitor.sql`、`258_group_block_subagents.sql`、`259_cost_yield_ledger.sql`）
- **前端**（`frontend/`）：Vue 3 + TypeScript + Vite + TailwindCSS + Pinia + `vue-i18n`（包管理器：`pnpm`）
  - 构建产物输出至 `backend/internal/web/dist`（构建 Go 时使用 `-tags embed` 打包进单二进制）
- **二开专属文档**（`docs/z/`）：`PROJECT.md`、`TASKS.md`、`DEVELOPMENT_LOG.md`

---

## 3. 二开改动总清单（相对官方 `main`）

> 每次新增/调整二开功能时，在此登记模块、用途及触碰的原版文件，方便后续 `git merge main` 同步官方版本时快速核对。

| 编号 | 模块 / 功能 | 状态 | 新增文件 | 触碰的原版文件 |
|------|-------------|------|----------|----------------|
| Z-00 | 二开仓库初始化与规范文档体系 | 已完成 | `AGENTS.md`、`docs/z/PROJECT.md`、`docs/z/TASKS.md`、`docs/z/DEVELOPMENT_LOG.md` | `.gitignore`（末尾追加 `!AGENTS.md`、`!docs/z/` 白名单） |
| Z-01 | Codex 底层 TLS / HTTP / WS 传输指纹与 OAuth/Quota 统一通道（模块 A，移植自 `zuchengchen/sub2api` `41863ade5`） | 已完成 | `backend/internal/pkg/tlsfingerprint/{builtin_profiles,hybrid_keyshare}.go` 及测试、`backend/internal/pkg/codexwire/*`（含黄金测试）、`backend/internal/pkg/openai/codex_client_context.go`、`backend/internal/config/codex_native_tls_test.go`、`backend/internal/repository/{codex_device_transport,codex_quota_transport,codex_h2_response_lifecycle,http_upstream_codex_z}.go` 及测试、`backend/internal/service/{codex_business_http_context,openai_codex_tls_z,openai_ws_client_codexwire}.go` 及测试 | `backend/cmd/server/VERSION`、`backend/internal/config/config.go`、`backend/internal/pkg/tlsfingerprint/dialer.go`、`backend/internal/repository/{http_upstream,openai_oauth_service,req_client_pool}.go`、`backend/internal/service/{tls_fingerprint_profile_service,openai_plugin_transport,openai_ws_pool,openai_ws_v2_passthrough_adapter,openai_codex_models_service}.go` |
| Z-02 | Codex 全链路应用层指纹与会话收敛（模块 B1–B4，移植自 `zuchengchen/sub2api` `41863ade5`）：Linux CLI 设备画像、默认 `full` 收敛与种子回填、UUIDv7/窗口关联保形、Turn 元数据/State 归属、响应排除头、版本白名单锁定 `0.166.0`、OAuth/Quota/Models 契约闭环、非原生请求合成与 Rust serde 顶层/WS 帧键序及 `client_metadata` 抖动 | 已完成 | `backend/migrations/254_backfill_codex_fingerprint_default_full.sql`、`backend/internal/config/codex_wire_z.go`、`backend/internal/pkg/openai/{codex_catalog.go,codex_catalog_models.json,codex_catalog_test.go,codex_instructions_z.go,instructions_gpt5_5_0_163.txt}`、`backend/internal/service/{openai_oauth_owner,codex_device_profile,codex_wire_profile,codex_source_build_identity,codex_session_identity,openai_codex_fingerprint_convergence,openai_codex_http_identity,openai_codex_turn_identity,openai_codex_turn_state_commit,openai_codex_wire_metadata,openai_codex_response_exclusions,openai_codex_frame,codex_request_synth,codex_synth_helpers_z,image_token_estimate}.go`、`backend/internal/service/codex_official_tools_0_163.json` 及配套单测 | `backend/cmd/server/VERSION`、`backend/internal/config/config.go`、`backend/internal/pkg/openai/request.go`、`backend/internal/repository/openai_oauth_service.go`、`backend/internal/service/{openai_gateway_service,setting_gateway_runtime,openai_oauth_service,openai_quota_service,openai_codex_models_service,openai_codex_identity,openai_codex_account_identity,openai_codex_fingerprint,openai_codex_turn_metadata,openai_codex_turn_state,openai_codex_version_sync_service,openai_codex_transform,openai_gateway_request_body,openai_gateway_forward,openai_gateway_passthrough,openai_gateway_messages,openai_gateway_chat_completions,openai_ws_forwarder_v2,openai_ws_forwarder_support,openai_ws_forwarder_payload,openai_ws_forwarder_ingress,openai_ws_v2_passthrough_adapter,openai_ws_http_bridge,openai_ws_pool}.go` |
| Z-03 | OpenAI OAuth 默认参数前后端对齐（对齐 `zuchengchen/sub2api` `41863ade5`）：前端新建/编辑/批量编辑弹窗默认 `WS mode = ctx_pool`、`Codex 指纹收敛 = full` 显式落键（修复选 `off` 删键回落 `full` 的暗坑）、新增默认开启的「实验性线协议投影」开关及双语 i18n；后端 `IsOpenAIResponsesWebSocketV2Enabled` 对 OAuth 类默认开启、`prewarm_generate_enabled` 默认开启 | 已完成 | 无 | `backend/cmd/server/VERSION`、`backend/internal/config/config.go`、`backend/internal/service/account.go`、`backend/internal/service/{account_openai_passthrough_test,openai_account_scheduler_test,openai_ws_protocol_resolver_test,openai_ws_forwarder_v2_execution_scope_test,openai_ws_forwarder_success_test}.go`、`frontend/src/components/account/{CreateAccountModal,EditAccountModal,BulkEditAccountModal}.vue`、`frontend/src/components/account/__tests__/BulkEditAccountModal.spec.ts`、`frontend/src/i18n/locales/{zh,en}/admin/accounts.ts` |
| Z-04 | 账号安全三项加固（参考 `zuchengchen/sub2api` `41863ade5`，最小侵入）：① 按出口 IP 自动解析请求时区（代理/直连共享缓存 + 每小时刷新 + 账号手动 IANA 覆盖）并改写客户端本地时间/时区上下文，同时停止在 Codex WS 握手透传 `Accept-Language`，编辑账号弹窗新增请求时区与来源提示；② 边缘/反爬 403 识别（补充 `<head>` 片段与纯文本 Cloudflare/JS 挑战豁免，不扣账号 403 计数/不冷却）；③ OpenAI OAuth 请求期 HTTP 401 单飞恢复（先查 DB 新 token 重放，再通过 `OAuthRefreshAPI` 互斥刷新重放 1 次，排除模型权限类 401） | 已完成 | `backend/internal/service/{openai_request_timezone,openai_request_timezone_test,openai_local_time_rewrite,openai_local_time_rewrite_history,openai_local_time_rewrite_test,openai_local_time_rewrite_history_test,openai_local_time_helpers_z,openai_403_edge_challenge,ratelimit_service_403_edge_test,openai_oauth_401_recovery_z,openai_oauth_401_recovery_z_test}.go`、`frontend/src/components/account/OpenAIRequestTimezoneField.vue`、`frontend/src/components/account/__tests__/OpenAIRequestTimezoneField.spec.ts` | `backend/cmd/server/{VERSION,wire.go,wire_gen.go,wire_gen_test.go}`、`backend/internal/config/config.go`、`backend/internal/repository/proxy_probe_service.go`、`backend/internal/handler/dto/{types,mappers}.go`、`backend/internal/handler/admin/{account_handler,account_codex_import,openai_oauth_handler}.go`、`backend/internal/service/{admin_service,admin_account,admin_proxy,proxy,proxy_latency_cache,openai_gateway_service,openai_gateway_forward,openai_gateway_chat_completions,openai_ws_forwarder_payload,openai_ws_forwarder_ingress,openai_ws_v2_passthrough_adapter,openai_plugin_transport,ratelimit_service,wire,codex_source_build_auth_identity_test}.go`、`frontend/src/types/index.ts`、`frontend/src/components/account/EditAccountModal.vue`、`frontend/src/i18n/locales/{zh,en}/admin/accounts.ts` |
| Z-05 | 账号生命周期管理与历史复盘（原生独立模块，`v0.2.31-z.5` 奠基 + `v0.2.31-z.9` 补齐「套餐升级历程 + 正常/降智全过程时间轴」）：① 迁移 `255_account_lifecycle.sql` 新建 4 张独立表，首次自动回填历史账号与日志、每 5 分钟增量滚算；② 自动提取 OAuth `credentials.plan_type`（优先）/`extra`/名称回退并规范化为 `Free / Go / Plus / Team / Pro 100 / Pro 200 / Pro 500`，自动跟踪套餐变化（`plan_changed` 事件 + `external_meta.plan_history`）且支持详情页内手工补录历史升级阶段；③ 从 `builtinmonitor` 完整同步每一段 `normal ↔ degraded` 时间分段持久化到 `external_meta.degradation_timeline`（删号归档后永久保留），列表页直接展示套餐演进路径 pill 与迷你正常/降智比例时间条，详情弹窗顶部以「全生命周期轨迹」卡片统一展示 `Free → Plus → Pro` 阶段步进、全周期比例时间条、累计正常/降智时长、正常占比、切换次数与事件分类筛选 | 已完成 | `backend/migrations/{255_account_lifecycle.sql,account_lifecycle_migration_test.go}`、`backend/internal/repository/account_lifecycle_repo_z.go`、`backend/internal/service/{account_lifecycle_service_z,account_lifecycle_service_z_test}.go`、`backend/internal/handler/admin/{account_lifecycle_handler_z,account_lifecycle_handler_z_test}.go`、`frontend/src/api/admin/accountLifecycle.ts`、`frontend/src/i18n/locales/{zh,en}/admin/accountLifecycle.ts`、`frontend/src/components/account/AccountLifecycleDetailModal.vue`、`frontend/src/components/account/__tests__/AccountLifecycleDetailModal.spec.ts`、`frontend/src/views/admin/AccountLifecycleView.vue`、`frontend/src/views/admin/__tests__/AccountLifecycleView.spec.ts` | `backend/cmd/server/{VERSION,wire.go,wire_gen.go,wire_gen_test.go}`、`backend/internal/repository/wire.go`、`backend/internal/service/{wire,admin_service,admin_account,ratelimit_service,openai_gateway_service,openai_oauth_401_recovery_z,builtin_account_monitor_service_z}.go`、`backend/internal/builtinmonitor/builtin_runtime_z.go`、`backend/internal/handler/{handler,wire}.go`、`backend/internal/server/routes/admin.go`、`frontend/src/api/admin/index.ts`、`frontend/src/i18n/locales/{zh,en}/{common,admin/index,admin/accounts}.ts`、`frontend/src/router/index.ts`、`frontend/src/components/layout/AppSidebar.vue`、`frontend/src/components/admin/account/AccountActionMenu.vue`、`frontend/src/views/admin/AccountsView.vue` |
| Z-06 | 原生降智监控与「健康分组 + 微降智/降智」三规则自动调度（含旧插件一键导入 + 账号生命周期降智联动，零修改原版账号管理页与官方表） | 已完成 | `backend/migrations/{256_account_monitor.sql,account_monitor_migration_test.go}`、`backend/internal/repository/account_monitor_repo_z.go`、`backend/internal/service/{account_monitor_types_z,account_monitor_probe_z,account_monitor_service_z,account_monitor_service_z_test,plugin_manager_legacy_export_z,account_monitor_legacy_import_z,account_monitor_legacy_import_z_test}.go`、`backend/internal/handler/admin/{account_monitor_handler_z,account_monitor_handler_z_test}.go`、`frontend/src/api/admin/accountMonitor.ts`、`frontend/src/i18n/locales/{zh,en}/admin/accountMonitor.ts`、`frontend/src/components/account/AccountMonitorSettingsModal.vue`、`frontend/src/views/admin/AccountMonitorView.vue`、`frontend/src/views/admin/__tests__/AccountMonitorView.spec.ts` | `backend/cmd/server/{VERSION,wire.go,wire_gen.go,wire_gen_test.go}`、`backend/internal/repository/{wire,account_lifecycle_repo_z}.go`、`backend/internal/service/{wire,account_lifecycle_service_z,account_lifecycle_service_z_test}.go`、`backend/internal/handler/{handler,wire}.go`、`backend/internal/handler/admin/account_lifecycle_handler_z.go`、`backend/internal/server/routes/admin.go`、`frontend/src/api/admin/{index,accountLifecycle}.ts`、`frontend/src/i18n/locales/{zh,en}/{common,admin/index,admin/accountLifecycle}.ts`、`frontend/src/router/index.ts`、`frontend/src/components/layout/AppSidebar.vue`、`frontend/src/views/admin/{AccountLifecycleView.vue,__tests__/AccountLifecycleView.spec.ts}`、`frontend/src/components/account/AccountLifecycleDetailModal.vue` |
| Z-07 | 完整原生搬迁原 `account-monitor`（v0.5.113）引擎与原版完整独立 UI 到 `sub2api-z` 进程内（`v0.2.31-z.7` 搬迁 + `v0.2.31-z.8` 深度原生化与健康分组恢复 + `v0.2.32-z.17` 补齐独立 OpenAI API Key 进程内原生探针）：① 完整迁入 `backend/internal/builtinmonitor/`（60 个 Go 文件 + 嵌入式 `ui/` 静态资源）并进程内直连 `PluginKVStore` 与 `PluginAccountDirectory`；② 新增 `257_builtin_account_monitor.sql` 加密持久化独立配置并在首次启动自动承接旧插件配置；③ 在 Gin 路由直接挂载 `/account-monitor/` 与 `/account-monitor/api/*`；④ 移除「插件日志」「请求指纹」「请求内容 (ctx503)」等旧插件遗留无用入口并清理遗留文案与重复后台定时循环；⑤ 免手工「管理员 Key」（自动复用宿主 Admin API Key 或内存签发 10 分钟短时管理员 JWT）；⑥ 智商探针直连 `sub2api-z` 原生传输（OAuth 走 `codexwire` + Linux Codex CLI 并被动刷新 5h/7d 额度头；独立 OpenAI API Key 走进程内原生 `/v1/responses` 探针，真实透传题库 `prompt`/`instructions`/`reasoning.effort` 与模型映射/代理，Chat Completions-only 账号自动回退 `/admin/accounts/:id/test`，并同步修复 `account_test_service` 忽略自定义 `prompt` 的问题）；⑦ 添加账号/重新授权直连原生 `/admin/openai/{generate-auth-url,exchange-code}` 并对齐 Z-03 默认参数（`ws_mode=ctx_pool`、`codex_fingerprint_mode=full`、`codex_experimental_fingerprint_convergence=true`）；⑧ 支持单账号绑定专属「正常恢复分组（健康分组）」+ 全局默认正常通道兜底（降智/微降智移出，恢复正常自动回到专属健康分组或默认正常分组）；⑨ 账号表每行直达「生命周期」档案页（`/admin/account-lifecycle?account_id=<id>` 自动展开弹窗） | 已完成 | `backend/internal/builtinmonitor/*`（含 `healthy_groups_z_test.go`）、`backend/migrations/257_builtin_account_monitor.sql`、`backend/internal/service/{builtin_account_monitor_service_z,builtin_account_monitor_service_z_test}.go` | `backend/cmd/server/{VERSION,wire_gen.go}`、`backend/internal/repository/account_monitor_repo_z.go`、`backend/internal/service/{account_test_service,account_monitor_service_z,account_monitor_service_z_test,plugin_manager_legacy_export_z,wire}.go`、`backend/internal/handler/admin/{account_monitor_handler_z,account_monitor_handler_z_test}.go`、`backend/internal/web/embed_on.go`、`backend/internal/server/router.go`、`backend/migrations/account_monitor_migration_test.go`、`frontend/src/views/admin/{AccountMonitorView.vue,AccountLifecycleView.vue,__tests__/AccountMonitorView.spec.ts,__tests__/AccountLifecycleView.spec.ts}`、`frontend/src/i18n/locales/{zh,en}/{common,admin/accountMonitor}.ts` |
| Z-08 | Codex 指纹 P0/P1 加固与 4 项线协议/并发子代理接线补全（`v0.2.32-z.14`）：① `openai_privacy_service` 改用账号/规范 Codex CLI UA 并剥离浏览器头（消除 `req/v3` 暴露）+ 常规 Refresh 24h 补全节流；② 内置监控探针 `doNativeOAuthProbe` 完整对齐官方 HTTP `/responses` 形态（去 `OpenAI-Beta`、补齐 UUIDv7 `session-id`/`thread-id`/`window-id`/`turn-metadata`/`client_metadata` 与非原生合成）；③ 补齐 WS 转发链线协议收口（`relocateCodexWSTurnState`、`applyCodexWireLaneMetadata`、`prependCodexWSInstructionsItem`、`bodyRaw` 保序、4 扩展头透传与禁降 V1，并覆盖 WS Ingress 与 WS v2 透传去掉握手头 `x-codex-turn-state` 改入帧内 `client_metadata`）；④ 挂齐 `guardOpenAICodexTurnStatePayload` 3 处调用（HTTP 转发、HTTP 透传、WS 原生帧）防跨号切号串带 `turn-state`；⑤ `token_refresher` 按 JWT `exp`/`last_refresh` 写入真实 `refresh_reason`（`proactive_expiry`/`scheduled`/`forced`）并在落库后调用 `RetireAuthClient`；⑥ 绑定代理 OpenAI OAuth 全链路 Fail-Closed（含 WS passthrough / WS-HTTP bridge / `/codex/models`）；⑦ 同步 `openai_ws_execution_scope.go` 统一 `thread_id` 提取优先级并过滤匿名会话；⑧ 内置模式禁用 `builtinmonitor` 残留旧 `/account-monitor/api/oauth/*` 路由（返回 `410 Gone`） | 已完成 | `backend/internal/service/{openai_bound_proxy_guard_z,openai_codex_fingerprint_hardening_z_test}.go`、`backend/internal/builtinmonitor/oauth_blocked_z_test.go` | `backend/cmd/server/VERSION`、`backend/internal/builtinmonitor/manual.go`、`backend/internal/repository/openai_oauth_service.go`、`backend/internal/service/{builtin_account_monitor_service_z,oauth_refresh_api,openai_codex_models_service,openai_gateway_forward,openai_gateway_passthrough,openai_oauth_service,openai_privacy_service,openai_quota_service,openai_ws_execution_scope,openai_ws_execution_scope_test,openai_ws_forwarder_ingress,openai_ws_forwarder_ingress_session_test,openai_ws_forwarder_payload,openai_ws_forwarder_support,openai_ws_forwarder_v2,openai_ws_http_bridge,openai_ws_v2_passthrough_adapter,token_refresh_service,token_refresher}.go` |
| Z-09 | OpenAI OAuth 保号铁闸、WS 韧性、跨号净化与双面板可视化比对（`v0.2.32-z.18` 落地 + `v0.2.32-z.19` 改为软隔离平滑溢出防 503、消除 N+1 Redis RTT 并同步进「账号检测」主控面板）：① 套餐自动保号预设（Pro 3/2/35、Team 2/2/25、Plus 1/1/20，默认空闲窗口 5m；并发 ≥ 20 且未手动设限时自动进入 `burst` 速刷免限模式，同时支持手动覆盖或显式 `0` 关闭）；② 严格 RPM 原子单键 Redis Lua（`TryAcquireRPM`）+ 80% 软水线优先避让新会话 + 100% HTTP/WS 逐轮硬停切号（全池达硬顶返回 `429`）；③ OpenAI OAuth 活跃会话软隔离 `max_sessions`（单次 Redis Pipeline 批量预取计数与当前会话归属，老会话及同 `session-id` Codex 子代理共享槽位，清爽池优先、全池满员按最少活跃会话平滑溢出绝不报 503，失败前自动回滚释放）；④ WS Ingress 3 处 `TryAcquireAccountSlot` 升级为 `AcquireAccountSlotForWSWithWait`（上限 8s 短等 + 首轮队满/超时重选其他空闲号）；⑤ 跨号协议硬化（`openAICodexTurnStateSeed` 补齐 `codex_http_session_scope`/`client_metadata` 回落、`stateStore` 按 `accountID` 隔离 WS `turn-state`、含 `encrypted_content` 抑制质量型 `sticky_escape`、被迫切号发包前主动净化旧号密文）；⑥ 分组级 `block_subagents` 开关（迁移 `258` + Ent + API + 分组弹窗）；⑦ 原版管理端与内置「账号检测」控制面板双端同步透出（账号表实时展示并发/推荐并发提醒、活跃会话 `[A]`/`[M]`、严格 RPM `[A]`/`[M]` 与 `⚡ 速刷·不限` 徽章；单账号设置弹窗与批量设置均支持一键 Plus/Team/Pro/Team 速刷预设与三态控制） | 已完成 | `backend/migrations/258_group_block_subagents.sql`、`backend/internal/service/{openai_oauth_protection_z,openai_oauth_protection_z_test}.go`、`backend/internal/handler/gateway_helper_ws_wait_z_test.go`、`frontend/src/components/account/__tests__/AccountCapacityCell.openaiProtection.spec.ts` | `backend/cmd/server/{VERSION,wire_gen.go}`、`backend/ent/schema/group.go` 及生成文件、`backend/internal/builtinmonitor/ui/{index.html,assets/{styles.css,standalone.js,app.js,plan-models.js}}`、`backend/internal/repository/{rpm_cache,session_limit_cache,group_repo,api_key_repo}.go`、`backend/internal/service/{rpm_cache,session_limit_cache,openai_gateway_service,wire,group,admin_service,admin_group,admin_group_duplicate,api_key_auth_cache,api_key_auth_cache_impl,openai_account_scheduler,openai_gateway_scheduling,openai_gateway_forward,openai_plugin_transport,openai_ws_forwarder_v2,openai_ws_forwarder_ingress,openai_ws_state_store,openai_codex_turn_state,group_capacity_service}.go`、`backend/internal/handler/{gateway_helper,no_account_error,openai_gateway_handler}.go`、`backend/internal/handler/admin/{account_handler,group_handler}.go`、`backend/internal/handler/dto/{types,mappers}.go`、`frontend/src/types/index.ts`、`frontend/src/components/account/{AccountCapacityCell,EditAccountModal,BulkEditAccountModal}.vue`、`frontend/src/views/admin/GroupsView.vue`、`frontend/src/i18n/locales/{zh,en}/admin/{accounts,overview}.ts` |
| Z-10 | 成本与产出月度台账（`v0.2.32-z.20`）：① 独立迁移 `259_cost_yield_ledger.sql`（`cost_yield_settings` 含默认汇率与默认折扣 / `cost_ledger_entries` / `cost_ledger_items`，不改动官方表）；② 顶部三标签分离：「数据总览」（按周/按月/自定义日期/累计全部 + 美元/人民币切换 + 6 项核心产出成本卡 + 可保存折扣的产出收益/利润/ROI 预估 + 总表/计算结果 CSV 导出）、「成本录入」（默认汇率设置 + 一级总账与默认折叠的二级拆分台账，未拆分余量自动默认归入「账号」）、「Token 产出」（全部汇总 / 指定用户 / 指定 API Key + 按月/自定义日期 + 双轴趋势图 + 逐日明细与 CSV 导出）；③ 配套独立本地预览服务 `backend/cmd/cost-yield-preview` | 已完成 | `backend/migrations/{259_cost_yield_ledger.sql,cost_yield_migration_test.go}`、`backend/internal/repository/cost_yield_repo_z.go`、`backend/internal/service/{cost_yield_service_z,cost_yield_service_z_test}.go`、`backend/internal/handler/admin/{cost_yield_handler_z,cost_yield_handler_z_test}.go`、`backend/cmd/cost-yield-preview/main.go`、`frontend/src/api/admin/costYield.ts`、`frontend/src/i18n/locales/{zh,en}/admin/costYield.ts`、`frontend/src/components/admin/costYield/{CostLedgerEntryModal,CostYieldOverviewPanel}.vue`、`frontend/src/views/admin/{CostYieldView.vue,__tests__/CostYieldView.spec.ts}` | `backend/cmd/server/{VERSION,wire_gen.go}`、`backend/internal/repository/wire.go`、`backend/internal/service/wire.go`、`backend/internal/handler/{handler,wire}.go`、`backend/internal/server/routes/admin.go`、`frontend/src/api/admin/index.ts`、`frontend/src/router/index.ts`、`frontend/src/components/layout/AppSidebar.vue`、`frontend/src/i18n/locales/{zh,en}/{common,admin/index}.ts` |

### 版本白名单升级说明（重要）
- 当前指纹身份为官方 **Linux Codex CLI**（默认 `codex-tui/0.166.0 (Ubuntu 26.4.0; x86_64) xterm-256color (codex-tui; 0.166.0)`，单账号可通过 `extra.codex_client_family` 选 `tui` / `exec` / `vscode`），底层 TLS 与 UA 严格自洽（不做 macOS / Windows 伪装）。
- 自动版本同步已按大佬口径锁定在 `verifiedCodexWireProfile` 白名单（当前仅 `0.163.0` / `0.164.0` / `0.166.0`，兜底 `0.166.0`），不会自动跟进未经抓包验证的新版 CLI。
- **后续升级新版 Codex CLI 版本时**：须在 Ubuntu 环境安装对应版本的官方 Linux Codex CLI，抓包录齐 TLS / H1 / H2 / WS / 请求体 golden 基准并补齐对应 wire profile 规则后，再将新版本号加入 `backend/internal/service/codex_wire_profile.go` 的 `verifiedCodexWireProfile` 白名单与 `codexCLIVersion`。

---

## 4. 本地开发与同步常用命令

### 同步官方最新主线
```bash
git fetch upstream --tags --prune
git checkout main && git merge --ff-only upstream/main
git checkout main-z && git merge main
```

### 推送更新到远端
```bash
git push origin main main-z
```

### 本地开发检查与构建
```bash
# 前端双语校验 + 类型检查 + 构建到 backend/internal/web/dist
cd frontend && pnpm install --frozen-lockfile && pnpm run build

# 后端单测与构建（Linux amd64 嵌入式单二进制示例）
cd backend && go test -tags=unit ./...
cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags embed -trimpath -ldflags="-s -w" -o ../dist/sub2api-z-linux-amd64 ./cmd/server
```

---

## 5. 线上部署与常规升级方式（已登记）

> 核对自 `2026-12-23` 迁移记录与 [deploy/sub2api.service](../../deploy/sub2api.service)：用户线上为 **Linux `amd64` 二进制 + `systemd`（`/opt/sub2api/sub2api`，`sub2api:sub2api`，监听 `8080`）+ 1Panel OpenResty（前置可选 `audit-gateway:10010`）**；另保留 GHCR 镜像 `ghcr.io/zluxyao/sub2api:<version>` 作为备选。

### 标准原地升级命令（`linux/amd64` + `systemd`，带备份与校验）
```bash
VER="0.2.32-z.20"
cd /tmp && rm -rf /tmp/sub2api-upgrade && mkdir -p /tmp/sub2api-upgrade && cd /tmp/sub2api-upgrade
curl -fLO "https://github.com/ZluxYao/sub2api-z/releases/download/v${VER}/sub2api_${VER}_linux_amd64.tar.gz"
curl -fLO "https://github.com/ZluxYao/sub2api-z/releases/download/v${VER}/checksums.txt"
grep "sub2api_${VER}_linux_amd64.tar.gz" checksums.txt | sha256sum -c -
tar -xzf "sub2api_${VER}_linux_amd64.tar.gz" sub2api
sudo cp -a /opt/sub2api/sub2api "/opt/sub2api/sub2api.bak.$(date +%Y%m%d%H%M%S)"
sudo systemctl stop sub2api
sudo install -o sub2api -g sub2api -m 0755 /tmp/sub2api-upgrade/sub2api /opt/sub2api/sub2api
sudo systemctl start sub2api
sudo systemctl status sub2api --no-pager -l
sudo journalctl -u sub2api -n 50 --no-pager
```

### 一键回滚命令（如升级异常）
```bash
LATEST_BAK=$(ls -1t /opt/sub2api/sub2api.bak.* | head -n 1)
sudo systemctl stop sub2api && sudo cp -a "$LATEST_BAK" /opt/sub2api/sub2api && sudo systemctl start sub2api
```
