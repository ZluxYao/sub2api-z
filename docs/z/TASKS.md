# sub2api-z · 任务与交接清单

维护时区：Asia/Shanghai。最后更新：2026-12-30。
开发约定见 [AGENTS.md](../../AGENTS.md)，项目全景与二开索引见 [PROJECT.md](PROJECT.md)，完整开发与验证日志见 [DEVELOPMENT_LOG.md](DEVELOPMENT_LOG.md)。

> 本文件供新开对话窗口快速接续，**严禁写入密码、API Key、DSN 凭据或真实敏感内容**。

---

## 1. 当前快照

- **所在分支**：`main-z`（当前版本 `v0.2.32-z.31`，已推送发版）
- **官方基线**：`v0.2.32`（commit `998890b2d`）
- **远端配置**：`origin` 已绑定 `https://github.com/ZluxYao/sub2api-z.git`；`upstream` 已绑定 `https://github.com/Wei-Shaw/sub2api.git`（已禁用 push 防误推）
- **当前阶段**：已完成 `v0.2.32-z.31`（供应商新增「使用中 / 已收藏」分栏收纳 + 自动清理失效/停用/仅 OAuth 本地分组且不再显示无名 `#ID` + 上游分组变更显示新分组名并自动滚屏定位）

---

## 2. 已完成里程碑

- [x] **2026-12-21 · 初始化 `sub2api-z` 仓库与开发规范**：从官方最新 `v0.2.31` 拉取建立独立仓库，分离 `main`（官方镜像）与 `main-z`（二开主分支），落地 `AGENTS.md` 与 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md` 并同步工作区根目录 `AGENTS.md`。
- [x] **2026-12-21 · 绑定并推送至 `ZluxYao/sub2api-z`**：绑定 `origin`、禁用 `upstream` 误推，推送 `main` 与 `main-z` 分支。
- [x] **2026-12-21 · `v0.2.31-z.1` 整合 Codex 底层 TLS / HTTP / WS 传输指纹（Z-01 / 模块 A）**：确立 `v<官方版>-z.<序号>` 标准 SemVer 规范；从 `zuchengchen/sub2api` (`41863ade5`) 最小侵入移植 `tlsfingerprint`、`codexwire` 及 HTTP/WS/OAuth/Quota/Models 统一 Codex CLI TLS 通道，所有核心单元测试与后端编译通过。
- [x] **2026-12-21 · `v0.2.31-z.2` 完成 Codex 全链路应用层指纹与合成移植（Z-02 / 模块 B1–B4）**：分两批提交完成 Linux CLI 设备画像、默认 `full` 收敛 + 迁移 `254` 种子回填、UUIDv7/窗口关联保形、Turn 元数据/State 归属、响应排除头、版本白名单锁定 `0.166.0`、OAuth/Quota/Models 契约闭环、非原生请求合成、原生顶层键序还原与 Rust serde 帧序 / `client_metadata` 键序抖动。
- [x] **2026-12-22 · `v0.2.31-z.3` 对齐 OpenAI OAuth 默认参数与前端投影开关（Z-03）**：前端新建/编辑/批量编辑弹窗默认 `WS mode = ctx_pool`、`Codex 指纹收敛 = full` 显式落键、新增默认开启的「实验性线协议投影」开关及双语 i18n；后端 `IsOpenAIResponsesWebSocketV2Enabled` 对 OAuth 默认开启、`prewarm_generate_enabled` 默认开启；已推送 `origin/main-z` 与 `v0.2.31-z.3` 标签。
- [x] **2026-12-22 · `v0.2.31-z.4` 账号安全三项加固（Z-04）**：完成出口 IP 自动时区解析 + 本地时间改写 + 停止 WS 透传 `Accept-Language`（含编辑弹窗时区覆盖与来源展示）、边缘/反爬 403 挑战页豁免（补充 `<head>` 与纯文本挑战）、以及 OpenAI OAuth HTTP 401 单飞自愈（DB 重读重放 + `OAuthRefreshAPI` 互斥刷新 1 次）。前后端测试、`go vet` 与 `-tags embed` 一体构建全部通过。
- [x] **2026-12-22 · `v0.2.31-z.5` 账号生命周期管理与历史复盘（Z-05，Phase 1）**：新增 4 张独立生命周期表（`255_account_lifecycle.sql`）、按日永久归档与历史回填滚算、删号前分组/代理快照与淘汰原因自动推断、运行期与管理面生命周期事件流水、同邮箱历史周期关联、独立「账号生命周期」页面及单号档案弹窗；已推送 `origin/main-z` 并通过 GitHub Actions 发布 `v0.2.31-z.5`。
- [x] **2026-12-22 · `v0.2.31-z.6` 原生降智监控与健康分组三规则调度（Z-06）**：新增 6 张独立表、旧插件预览与导入及账号生命周期降智联动，已推送发版。
- [x] **2026-12-22 · `v0.2.31-z.7` 完整原生搬迁 `account-monitor`（v0.5.113）引擎与原版界面（Z-07）**：已推送发版并在线上运行。
- [x] **2026-12-22 · `v0.2.31-z.8` 内置账号检测深度原生化与账号健康分组恢复**：已推送发版。
- [x] **2026-12-22 · `v0.2.31-z.9` 全生命周期轨迹 + 5h/7d 额度 ≥ 99% 自动跳过探针**：已推送发版。
- [x] **2026-12-22 · `v0.2.31-z.10` 生命周期三轨对齐日历、1 小时降噪主线、4 分栏默认在役付费与到期首位改 5**：已推送发版。
- [x] **2026-12-22 · `v0.2.31-z.11` 默认按账号名称排序 + 企业微信每日运营日报 + 付费全池 30 天全景图**：默认按 `account_name`（A→Z）排序，新增企微日报配置弹窗与定时推送、纯 Go 付费全池 30 天降智/产额双轴全景 PNG（含日均产额虚线与企微自动附图）、交互全景弹窗与详情页高区分度套餐色带，已推送发版。
- [x] **2026-12-22 · `v0.2.31-z.12` 企微领导版精简日报 + 真实报错 Top 3 + 防保存误发 + 内置中文字体**：彻底移除邮箱与账号名、聚合 `ops_error_logs` 真实报错内容、引入 `armed_at` + 15 分钟窗防止保存后立即补发、内置 67 KB SIL OFL Noto Sans SC 子集保证 Linux 无需装字体即可渲染高清中文全景图，已推送发版。
- [x] **2026-12-23 · `v0.2.31-z.13` 企微 7 天额度容量 + 三模版自定义 + 全景图产额与午夜刻度修复**：1:1 复刻「账号检测」顶部 4 项 7 天额度、新增「精简版 / 详细版 / 自定义」模版编排与点击插变量、修复 `RollupDailyStats` 时区与历史日产额过滤及午夜日期刻度偏移，已推送发版。
- [x] **2026-12-23 · `v0.2.32-z.13` 合并官方 `v0.2.32` 主线并发版**：快进 `main` 至 `upstream/main`（`998890b2d`）并合并入 `main-z`（仅 `VERSION` 冲突，无新 SQL 迁移撞号，10 个重叠文件全部自动合并并通过语义复核），按新约定保持 `-z.13` 不变发版 `v0.2.32-z.13`。
- [x] **2026-12-23 · `v0.2.32-z.14`（Z-08 Codex 指纹加固 + 4 项接线缺口补全）**：落地 Privacy 去 `req/v3` UA + 24h 节流、内置探针 HTTP 形态对齐、WS v2/Ingress/Passthrough 线协议收口（移除握手头 `x-codex-turn-state` 迁入帧内 `client_metadata`）、补齐 `guardOpenAICodexTurnStatePayload` 3 处跨号守卫、补齐 WS passthrough/bridge/`models` 绑定代理 Fail-Closed、同步 `openai_ws_execution_scope.go`、补齐 `refresh_reason` 与 `RetireAuthClient`、封堵内置旧 OAuth 路由；单元测试、`go vet` 与 `-tags embed` 一体构建通过，已推送发版 `v0.2.32-z.14`。
- [x] **2026-12-23 · Codex 指纹、会话与并发子代理八方静态对比咨询**：只读对比 `codex-rs`、官方 `sub2api`、`sub2api-z`、`sub2api-zuchengchen`、`sub2api-ranxi2001`、`vm2api`、朋友的 `rust-g` 与 `codex-proxy-rs`，并查验 `0.166.0` 真机抓包黄金库确认 `x-codex-installation-id` 为 `0.166.0` 之后新增的请求头（当前锁定 `0.166.0` 期间保持剥离，未来升级新版 CLI 黄金版本库时一并放行）。
- [x] **2026-12-23 · `v0.2.32-z.15` 企微「规范日报」预设与 Pro/Plus 拆分、今日实时产出变量**：新增 `standard_brief`（「规范日报」）预设（Pro号/Plus号总数与正常/降智拆分 + 今日实时产出，不含 Free 号），补充 9 个自定义模版变量与前端一键载入按钮，单元测试与前后端一体编译通过，已推送发版 `v0.2.32-z.15`。
- [x] **2026-12-23 · `v0.2.32-z.16` 调整「规范日报」预设为严格总数 + 降智格式**：按管理层规范将 `standard_brief` 默认输出精简为 `Pro号（降智Pro号）`、`Plus号（降智Plus号）`、`今日产出`（自定义变量池仍完整保留 `正常Pro号` 与 `正常Plus号`），测试与前后端构建通过并推送发版 `v0.2.32-z.16`。
- [x] **2026-12-23 · `v0.2.32-z.17` 修复独立 OpenAI API Key 账号智商检测始终发 `"hi"` 缺陷**：为内置 `builtinmonitor` 补齐独立 OpenAI API Key 进程内原生探针 `DoNativeAPIKeyProbe`（直连账号配置的 `/v1/responses`，真实携带题库 `prompt`、探针 `instructions`、策略 `reasoning.effort`、模型映射、代理与自定义请求头，不伪造 Codex CLI UA 避免上游 `sub2api` 跳过非原生合成；Chat Completions-only 账号自动回退 `/admin/accounts/:id/test`），并同步修复 `account_test_service.go` 的 `createOpenAITestPayloadWithPrompt` 透传自定义 `prompt`；单测、`go vet` 与 `-tags embed` 编译全部通过并推送发版 `v0.2.32-z.17`。
- [x] **2026-12-24 · `v0.2.32-z.18`（Z-09 OpenAI OAuth 保号铁闸、速刷自动免限、WS 韧性、跨号净化与可视化比对）**：落地套餐自动保号预设（Pro `3/2/35`、Team `2/2/25`、Plus `1/1/20`，15 分钟空闲窗；并发 ≥ 20 未手动设限时自动进入 `burst` 速刷免限模式，支持手动覆盖与显式 `0` 关闭）、Redis Lua 原子严格 RPM（80% 软水线避让新会话 + 100% HTTP/WS 逐轮硬停切号）、OpenAI OAuth 活跃会话上限 `max_sessions`（老会话及同 `session-id` Codex 子代理共享槽位、新会话满员分流与失败释放）、WS Ingress 3 处短等槽（上限 8s）与首轮重选、`openAICodexTurnStateSeed` 剥头回落 + `stateStore` 按 `accountID` 隔离、含 `encrypted_content` 抑制质量逃逸 + 跨号主动净化旧号密文、分组级 `block_subagents`（迁移 `258` + Ent + API + 分组弹窗），以及管理端账号表容量列实时徽章（含 `速刷·不限` 标记）与编辑/批量编辑一键 Plus/Team/Pro/速刷预设；前后端单测、i18n 校验、`go vet` 与 `-tags embed` 编译全部通过并推送发版 `v0.2.32-z.18`。
- [x] **2026-12-24 · `v0.2.32-z.19` 修复 `z.18` 全池 503 / 选号 N+1 Redis 风暴 + 保号/速刷控制完整同步进「账号检测」主控面板**：① 修复 `SessionLimitCache` 5m/15m 窗口错位并新增 `GetActiveSessionStatusBatch` 单次 Pipeline 预取与 `TouchSession`，消除 100+ 账号选号串行 Redis RTT；② 默认会话空闲窗调为 `5m`，并将 `max_sessions` 与 80% 软 RPM 改为「软隔离优先 + 满池平滑溢出最少会话/最低 RPM 账号」，绝不因会话占坑触发 503；③ `classifySelectionFailureError` 识别 `oauth_rpm_limited` 升级返回 `429`；④ 在 `builtinmonitor/ui/` 主表、单账号设置与批量设置完整同步保号/速刷可视化与一键配置，并发读取失败时透出具体错误原因；前后端单测、构建、`go vet` 与 `-tags embed` 编译全部通过。
- [x] **2026-12-24 · `v0.2.32-z.20`（Z-10「成本与产出」+ 调度 3 处边界收口）**：落地独立迁移 `259_cost_yield_ledger.sql`、后端 `cost_yield_{repo,service,handler}_z.go` 与前端「数据总览 / 成本录入 / Token 产出」三标签页面（按周/按月/自定义日期/累计全部、美元/人民币双口径切换、每 \$1 标准产出成本与每百万 Token 成本、可保存折扣的收益/利润/ROI 预估、一级总账+默认折叠的二级拆分、按指定用户或指定 API Key 查看每日 Token 与标准金额及 CSV 导出），一并合入 3 处调度深度体检边界补丁并完成本地验收、交叉编译与发版推送。
- [x] **2026-12-24 · `v0.2.32-z.21`（Z-11 缝合最强版 OpenAI SIWC 集成）**：融合 `sub2api-no2api`（零新表 `auth_mode=siwc` + WS 支持）+ `ranxi2001`（JWKS 验签、兑换前原子消费、19 字段清洗、工具 namespace 分组、白名单出站头、403 `subscription_sharing_user_not_eligible` 终态隔离）+ `open-webui-chatgpt-siwc`（WS 保留 `previous_response_id` 吃 Prompt Cache、剥离 3 类内部 WS metadata 事件、`earliest_refresh_at` 节流、非流式 WS `output_item.done` 兜底恢复），同步适配连接测试、内置监控探针、前端创建/重授权弹窗与 `SIWC` 账号徽章，前后端单测、i18n、`go vet` 与 `-tags embed` 编译全过。

- [x] **2026-12-24 · `v0.2.32-z.22`（Z-09 增强：OpenAI OAuth 保号护栏全局总开关、四档全局预设、`Pro 500` 独立档位、Team 默认无上限与全账号含 API 实时观测）**：① 后端新增 `openai_oauth_protection_global_z.go` 与 `/api/v1/admin/settings/openai-oauth-protection`（复用 `settings` 表持久化、进程内原子指针无锁热读取、启动自动加载）；② 独立拆分 `pro500`（识别 `promax`/`pro500`/`Pro 500`），四档支持显式填 `0` = 无上限（Plus `1/2/20`、Team/Business 默认 `0/0/0` 无上限、Pro `4/5/40`、Pro 500 `6/8/60`），新增全局总开关（关掉立即全局放开防不够用且保留原配置）；③ **全账号实时观测**：所有 OAuth 无上限/全局关闭账号以及全部 API Key 账号均在请求链轻量化记录活跃会话与当前分钟 RPM（仅观测不拦截），列表/详情接口全量批查并返回；④ `/account-monitor/` 顶部状态栏新增一键全局开关 + 全局设置弹窗，且每条账号（含 API Key 与无上限账号）实时展示 `并发`、`会话`、`RPM`；⑤ 原版 Vue 后台「系统设置 → 网关」同步全局配置卡、账号表容量列全账号展示 `n/∞` 实时会话与 RPM 观测徽章；前后端单测、`check:i18n`、`pnpm run build`、`go vet` 与 `-tags embed` 编译全过，已提交推送发版。

- [x] **2026-12-24 · `v0.2.32-z.23`（同账号双授权「OA 仅查额度 + SIWC 专职打请求」+ 自有「账号管理」面板补齐 SIWC + 统一更名为「账号管理」）**：① 零 SQL 迁移在单 OpenAI OAuth 账号同时存储 OA（顶层键）与 SIWC（独立 `siwc_*` 键，历史纯 SIWC 自动兼容并无损迁移），新增 `POST /api/v1/admin/accounts/:id/siwc-binding`（`bind_siwc`/`bind_oa`/`set_mode`/`unbind_siwc`）与三路隔离 Token 缓存键；② 开启 SIWC 后，**全部推理、WS、连接测试、智商探针 100% 走 SIWC**，显式禁用 OA 的 Codex Compact 探针、Codex 额度推理探针（`probeOpenAICodexSnapshot`）、Codex 模型清单拉取与 OA Privacy 调用；仅只读 `/wham/usage`（5h/7d 额度、套餐、重置券）通过专用 `GetOAAccessTokenForQuota` 走 OA，且 OA 401 绝不禁用正在服务的 SIWC 账号；③ `SensitiveCredentialKeys` 补齐 `siwc_access_token`/`siwc_refresh_token`/`siwc_id_token` 防脱敏泄露；④ `/account-monitor/` 新增双授权状态卡（一键开/关 SIWC、独立绑定/重授权 SIWC 与 OA）、`SIWC`+`OA额度`/`SIWC备用` 徽章与 SIWC 新建/重授权，Vue `ReAuthAccountModal` 同步保留双授权且 `AccountsView` 兼容 `lite=1` 展示 `SIWC`；⑤ 将「账号检测」统一更名为「账号管理」（保留 `/account-monitor/` URL 与路由不变）。已提交推送发版。
- [x] **2026-12-24 · `v0.2.32-z.24`（SIWC 默认应用名改 `OpenClaw` + 授权后先手动验证再启用 + 403 无资格醒目标识）**：① `SIWCAgentNameHint` 默认由 `Sub2API` 改为 `OpenClaw`（单账号记住 `siwc_agent_name` 保持授权名与出站 `User-Agent` 一致）；② 已有 OA 账号绑定 SIWC 时默认 `activate=false`（保存为「待验证」备用态，不自动切流量）；③ 新增 `POST /api/v1/admin/accounts/:id/siwc-verify` 与「账号管理」双授权卡片「验证 SIWC」按钮（拿 `siwc_access_token` 独立向 `/v1/responses` 发轻量探测，200 落库 `verified` 后才解锁开启开关；403 落库 `ineligible` 并展示醒目红标 `SIWC 403无资格` 且禁止启用）；④ 运行期网关 4 个入口命中 403 `subscription_sharing_user_not_eligible` 时亦异步打上 `SIWC 403无资格` 标识。

- [x] **2026-12-24 · `v0.2.32-z.25`（热修「验证 SIWC」路由 + 主页行内一键「验证SIWC / 启用SIWC」）**：① 在 `backend/internal/builtinmonitor/ui/assets/standalone.js` 顶层分发白名单补齐 `"account.siwc-verify"`；② 在主表「平台 / 类型」列为已绑定 SIWC 账号直接提供行内 **`验证SIWC`** / **`重验`** / **`启用SIWC`** 按钮（按账号独立并发执行、不锁整页）。

- [x] **2026-12-24 · `v0.2.32-z.26`（修复「验证 SIWC」硬编码 `gpt-5.4` 报 400 `model_not_found`）**：① `VerifyOpenAISIWC` 改为先拿 `siwc_access_token` 调 `GET https://api.openai.com/v1/models` 动态发现该账号当前可用模型（过滤生图/语音等非 Responses 模型，辅以账号支持模型/映射及 `gpt-6.3-astra`/`gpt-6.2-sol`/`gpt-6.1-sol` 兜底），遇到 400 `model_not_found` 自动顺延试下一候选（最多 3 个）；② 改直连 `httpUpstream.Do` 绕过 `doOpenAIAccountTestUpstream` 的 Codex OAuth 插件拦截；③ 返回并展示实际验证通过的模型名；新增内存 HTTP 桩竞态单测 `TestVerifyOpenAISIWC_ModelDiscoveryFallbackAnd403`。

- [x] **2026-12-25 · `v0.2.32-z.27`（修复 SIWC 工具调用报 `Missing required parameter: 'tools[i].description'`）**：① 取消 [openai_siwc_gateway_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_gateway_z.go) 中从 `ranxi2001` 继承的「强行包裹 `namespace:functions`（且漏填必填 `description`）」逻辑，原样保留扁平 `function`/`custom` 工具声明（对齐 `open-webui-chatgpt-siwc` 与 `sub2api-no2api`）；② 新增 `normalizeSIWCLocalTool` 自动拍平嵌套 Chat Completions `function` 字段，并为缺失 `description` 的 `namespace` / `function` / `custom` 工具补齐非空描述；放行 `web_search_preview_2025_03_11` 与 `tool_search`。
- [x] **2026-12-29 · `v0.2.32-z.28`（账号生命周期分栏清晰化 + 无凭据迁移导出）**：① 账号删除时生命周期档案与每日统计/降智历史/事件流保持永久沉淀不删除，前端「账号生命周期」页将顶部视图标签用视觉分隔清晰拆分为现役池（「在役付费」/「当前在用」`stage=active`/「已到期 / 免费」）与已结束归档（「历史已删 · 已结束」`stage=archived` + 永久保留提示横幅 /「全部沉淀」）；② 新增 `GET /api/v1/admin/account-lifecycle/export-migration` 与「导出迁移数据」弹窗，支持按范围（全部沉淀 / 仅当前在用 / 仅历史已删）与平台导出不含任何 Token/凭据的 `sentinel-migration-v1` JSON（可直接导入 CPR Sentinel）。
- [x] **2026-12-30 · `v0.2.32-z.29`（Z-12 供应商支持「独立 API / 自营号池（免登录）」与融合调度一键切档位）**：① 接入供应商新增「独立 API / 自营号池（免登录）」模式，直接勾选绑定已有本地 OpenAI API Key 账号（放行本机/内网地址如 CPR，不改写原账号密钥、代理与模型，解绑默认保留原账号）；② 标记「自有号池（自营）」后自动汇总进顶部「自有号池」卡片与「真实利润」自有产出，不计外部采购余额成本、不触发余额不足停调；外部纯 Key 上游可选手填固定成本倍率按官方价折算估算成本/毛利并参与融合调度价格线；③ 独立通道探针直连进程内 `DoNativeAPIKeyProbe`；④ 新增 `POST /account-monitor/api/suppliers/mix-mode` 与通道行/明细 5 档一键切换器（`先用档` / `基准档` / `兜底档` / `自动排位` / `手动固定`），选固定档位立即改写原版优先级并持久化；完成 `-race` 单测、`go vet`、`-tags embed` 构建与浏览器桌面/窄屏实测验收。
- [x] **2026-12-30 · `v0.2.32-z.30`（修复 `sub2api` 供应商改动分组误报 `待核对` + Z-13「凭据与候补池」及无浏览器本地 2FA 登录 Worker、Team 自动踢出换号与最少在线水位补位）**：① 修复 [supplier_routing.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_routing.go) 与 [supplier-editor.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/supplier-editor.js)，改动本地账号分组不再触发 `待核对` 或冻结熔断/融合调度评分（仅 `base_url` 变更提醒）；② 新增独立迁移 `260_credential_pool_z.sql` 与 AES-256-GCM 加密凭据库，支持 `邮箱----密码----2FA` 批量导入及绑定已有本地 OpenAI OAuth 备胎账号；③ 实现定时巡检自动踢出死号/降智/（可选）7d 满额账号，并按配置的最少在线正常号数 (`min_online_count`) 自动从候补队列顶班补位（含每小时补位上限、连续失败自动暂停+恢复、强制代理防裸奔与上线前校验）；④ 落地托管式无浏览器本地 2FA 登录 Worker（`backend/internal/reauthruntime_z/` + `tools/reauth-runtime-z/` + `.github/workflows/reauth-runtime-z.yml`），在 Linux 服务器首次使用时自动从 GitHub Release 下载校验 `sub2api-reauth_<ver>_linux_amd64.tar.gz` 并监督运行（亦兼容远程 `Session Studio`）；⑤ 落地 Vue 3「凭据与候补池」页（`/admin/credential-pool`），完成前后端 `-race` 单测、`check:i18n`、`vue-tsc`、`go vet`、`-tags embed` 一体编译与浏览器桌面/窄屏实测验收。
- [x] **2026-12-30 · `v0.2.32-z.31`（供应商「已收藏」分栏收纳 + 自动清理不可用本地分组 `#ID` + 上游分组变更提示优化）**：① `SupplierConfig` 新增 `archived` 字段，供应商页面新增「使用中 / 已收藏」分栏与一键「移入收藏 / 移回使用中 / 暂停管理」（已收藏不计入上方看板汇总与融合调度，历史账单保留于「真实利润」）；② 前后端同步改为拉取含停用分组的完整目录（`/admin/groups/all?include_inactive=true`），设置页不再展示无名 `#56` 按钮，自动忽略已删除/已停用/仅 OAuth 分组并明确告知中文名称与原因、保存时强制写回原版账号清理，后端 `validateSupplierGroups` 返回精准中文报错；③ 上游分组变更提示条显示新分组名称、主按钮高亮，未确认直接保存时自动展开并滚动定位；完成 Go `-race` 单测、`go vet`、`node --check`、`-tags embed` 编译与本地浏览器 `1440×900` / `390×844` 全流程验收。

---

## 3. 进行中 / 下一步待办

- [ ] **部署后实机验收 `v0.2.32-z.31`（供应商收藏收纳 + 不可用本地分组自动清理）**：推送发版并升级线上后，验证原带 `#56` 等失效/停用/仅 OAuth 分组的通道打开「设置」即可自动清理并正常保存、将弃用/欠费供应商一键「移入收藏」并「暂停管理」后主列表清爽无干扰。
- [ ] **部署后实机验收 `v0.2.32-z.30`（Z-13 凭据与候补池 + 供应商分组修复）**：① 升级线上后确认「供应商」中改动过本地分组的 `sub2api` 通道不再出现 `待核对` / `未评估`；② 确认 PostgreSQL 自动执行 `260_credential_pool_z.sql` 迁移，并在「凭据与候补池」配置目标分组、`min_online_count`、代理策略与踢出规则；③ 验证 GitHub Actions `Build Reauth Runtime (sub2api-z)` 成功上传 `sub2api-reauth_0.2.32-z.30_linux_amd64.tar.gz` 与 `.sha256` 至 Release，并在 Linux 服务器点击「启动本地 Worker」完成首次自动下载校验、导入 1–2 个测试 Team 账密+2FA 走完真实无浏览器登录建号与死号/降智自动踢出补位闭环。
- [ ] **部署后实机验收 `v0.2.32-z.29`**：升级线上后在「账号管理 → 供应商」点「接入供应商 → 独立 API / 自营号池（免登录）」绑定本地 CPR OpenAI API Key 账号，核验顶部「自有号池」流量聚合、智商探针、一键切换先用/基准/兜底档与「真实利润」口径。
- [ ] **P0 候选 · 防对话串与防降智专项加固 + 同步官方 `v0.2.33`**：① 修复 `StripOpenAIEncryptedReasoningForCrossAccount`（补齐 `compaction`/`compaction_summary`/`context_compaction` 整项删除、耦合服务端 `id`/`encrypted_function_args`/嵌套密文清理）；② 移植 `vm2api` 风格 `encrypted_content` 铸造账号所有权 LRU 表（事前零破绽剥离）；③ 合并官方 `v0.2.33`（PR #9618/#9708/#9672/#9658），并堵住 `ctx_pool` 空闲连接跨用户复用、`GenerateSessionHash` 补 `APIKeyID` 与 WS 入口 `previous_response_id` 跨用户归属校验；④ 评估接入 `vm2api` 零探针被动降智观测与 CPR 风格 `follow_only` 子线程锁原号。
- [ ] **部署后实机验收 `v0.2.32-z.24`**：推送发版并升级线上后，实测新授权 SIWC 显示 `OpenClaw`、授权完默认停留在「SIWC 待验证」、点「验证 SIWC」能准确识别 200（解锁启用）与 403（标红 `SIWC 403无资格` 并阻止误启用）。

- [ ] **部署后实机验收 `v0.2.32-z.22`**：线上升级后在 `/account-monitor/` 与原版「系统设置 → 网关」实测桌面/窄屏排版、一键开关、修改全局阈值后保存重开、重启持久化恢复，以及 Team 无上限与 API Key 账号实时活跃会话 / RPM 观测曲线。

- [ ] **部署后实机验收 `v0.2.32-z.21`（Z-11 SIWC）**：提交推送发版并升级线上后，使用具备 SIWC 资格的真实 ChatGPT 账号完成浏览器创建授权、连接测试、HTTP/SSE 与 WebSocket（`wss://api.openai.com/v1/responses`）多轮推理、Token 刷新与和原生 Codex 混池切号验收；确认前端新建/重授权弹窗桌面与窄屏排版。
- [ ] **部署后实机验收 `v0.2.32-z.20`**：线上升级至 `v0.2.32-z.20` 后，验证真实 PostgreSQL 自动执行 `259_cost_yield_ledger.sql` 迁移，并在「成本与产出」页面核验「数据总览」按周/按月/累计全部聚合、一二级成本录入保存重开以及「Token 产出」按指定用户 / 指定 API Key 实查性能。
- [x] **2026-12-24 · `v0.2.32-z.19` 发版前调度体检补丁**：已修复默认 Legacy 调度器清爽池满并发立即平滑溢出 `softSpillover`、`shuffleOpenAIAccountsWithinSortGroups` 保序、Redis Pipeline `NOSCRIPT` 自动重载 + 预取失败零 N+1 fail-open，以及 Layer 1 粘性回流防误踢与 `concurrency_full` 密文逃逸抑制（单测、`-race`、`go vet`、`-tags embed` 全过）。
- [x] **2026-12-24 · `v0.2.32-z.19` 调度深度体检 3 处边界收口**：① `handleOpenAIUpstreamTransportError` 统一将 `ErrOpenAIOAuthRPMExhausted` 转为 429 failover（不记传输错/不报 502），`openai_ws_http_bridge.go` 首轮转 429 切号、续轮写 429 事件并 `1013` 重连，`/v1/messages` 入口补齐 `RegisterOpenAIOAuthSession` / 严格 RPM 预扣 / 失败释放，WS 严格续链命中会话/RPM 上限时直接 `1013` 退出防误报 `previous_response_not_found`；② `resolveAccountByPreviousResponseIDForCapability` 前置跳过 100% RPM 硬顶账号（保留绑定）；③ Legacy Layer 3 兜底等待在清爽池 DB 复检全失效时回退 `softSpillover`（新增 4 组 `-race` 单测 + `go vet` + `-tags embed` 全过）。
- [ ] **部署后实机验收 `v0.2.32-z.18` / `z.19`**：提交并推送 `v0.2.32-z.19` 后，在线上实际打开账号列表与 `/account-monitor/`（检查容量列保号徽章与 `速刷·不限` 宽窄屏排版）、编辑/批量编辑弹窗保存重开，以及真实 PostgreSQL 验证 `258_group_block_subagents.sql` 迁移。
- [ ] **P0 候选 · 排队探测替补号、过载公平闸与 WS 边缘退避**：评估移植 `zuchengchen` 的 HTTP 排队探测替补号（`waitForSlotWithAlternative`）、过载公平排队闸（`openAIOverloadGate`）、WS 边缘 403 退避（`openai_ws_edge_backoff`）与后台 429 恢复探针（`openai_429_recovery_probe`）；注：瞬时 429 软缓冲与同号重试窗口（`openAIOAuth429RetryWindow=2m`）已随官方 `v0.2.32` 内置。
- [ ] **P1 候选 · 粘性会话 CAS 保护、HTTP `zstd` 默认开启与 Guardian 协议细节**：给 `openai_sticky_compat.go` 补 Redis CAS 防排队覆写（借鉴 `ranxi2001`）；评估 OpenAI OAuth 默认开启 `codex_request_compression`（zstd level 3）；放宽只读子代理父亲和并处理 `x-codex-guardian` 与 Guardian 跳过 `x-codex-routing-hint`。
- [ ] **未来升级新版 Codex CLI 黄金版本库（超过 `0.166.0`）时必做**：在 Ubuntu 实机录齐新版 CLI 黄金包后，将 `x-codex-installation-id` 移出 `codexHTTPNonOfficialHeaders`/`codexWSNonOfficialHeaders` 并按新版 `codex-rs` 规则在 OpenAI 官方域名 HTTP/WS 头上发送。
- [ ] **后续备选（P2 进阶）**：按 `(account_id, proxy_url)` 严格隔离的轻量 Cloudflare/`__oailb` Cookie Jar（对齐官方 `codex-rs`）、移植 `zuchengchen` 的 `openai_ws_delta_chain` 与 `compat_cc2_` 分片缓存键。
- [ ] **后续备选**：收编 `/zlux/test` 账号资产台账（加密保管邮箱/密码/2FA/GPT 凭据/卡号并与账号生命周期自动关联）。

---

## 4. 后续备选池（渐进式收编路线）

- **Phase 3 · 外部供应商管理迁移（`v0.2.31-z.7` 候选）**：将插件中的外部供应商（余额/账单/利润核算、API Key 智商与熔断融合调度）在原生监控之上独立落地，实现与 API Key 智商监控联动。
- **Phase 4 · 账号资产台账收编（替代 `/zlux/test`）**：独立加密表安全保管邮箱/密码/2FA、GPT 密码/2FA、卡号、注册时间、升级状态与月费成本，通过邮箱自动关联到 `account_lifecycle_profiles`。
