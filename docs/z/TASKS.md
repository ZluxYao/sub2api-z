# sub2api-z · 任务与交接清单

维护时区：Asia/Shanghai。最后更新：2026-12-22。
开发约定见 [AGENTS.md](../../AGENTS.md)，项目全景与二开索引见 [PROJECT.md](PROJECT.md)，完整开发与验证日志见 [DEVELOPMENT_LOG.md](DEVELOPMENT_LOG.md)。

> 本文件供新开对话窗口快速接续，**严禁写入密码、API Key、DSN 凭据或真实敏感内容**。

---

## 1. 当前快照

- **所在分支**：`main-z`（当前版本 `v0.2.31-z.7`）
- **官方基线**：`v0.2.31`（commit `eb78a3370`，含进程级蓝绿热重载 PR #9589）
- **远端配置**：`origin` 已绑定 `https://github.com/ZluxYao/sub2api-z.git`；`upstream` 已绑定 `https://github.com/Wei-Shaw/sub2api.git`（已禁用 push 防误推）
- **当前阶段**：已完成并提交发布 `v0.2.31-z.7`（Z-07 完整原生内置原 `account-monitor` v0.5.113 引擎与原版独立 UI，零独立进程/零数据丢失，自动同步给账号生命周期）；待线上实机升级并停用旧插件切换接管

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
- [x] **2026-12-22 · `v0.2.31-z.7` 完整原生搬迁 `account-monitor`（v0.5.113）引擎与原版界面（Z-07）**：将原插件 60 个 Go 源码与完整 `ui/` 静态资源原生迁入 `backend/internal/builtinmonitor/` 并直接挂载 `/account-monitor/`（零独立进程/零 gRPC/零 OpenResty 配置），进程内直连 `PluginKVStore` 零迁移承接全部既有历史/时间线/供应商/503/指纹数据，首次启动自动只读继承旧插件加密配置到 `257_builtin_account_monitor.sql`，停用旧插件后 10 秒内自动接管定时与调度，同时持续向账号生命周期同步降智状态与轮次。

---

## 3. 进行中 / 下一步待办

- [x] **本地提交并推送 `main-z`、打 `v0.2.31-z.7` 标签发版**：已在本机模拟数据拉起完整页面供用户实测确认后提交推送至 `origin/main-z` 与 `v0.2.31-z.7` 标签触发 GitHub Release 构建。
- [ ] **实机联调与切换**：升级 `v0.2.31-z.7` 后打开侧边栏「账号检测」或独立访问 `/account-monitor/` 核对原版界面与既有数据，确认无误后在「插件管理」停用旧 `.s2plugin` 让内置版自动接管后台定时与调度。
- [ ] **后续备选**：收编 `/zlux/test` 账号资产台账（加密保管邮箱/密码/2FA/GPT 凭据/卡号并与账号生命周期自动关联）。

---

## 4. 后续备选池（渐进式收编路线）

- **Phase 3 · 外部供应商管理迁移（`v0.2.31-z.7` 候选）**：将插件中的外部供应商（余额/账单/利润核算、API Key 智商与熔断融合调度）在原生监控之上独立落地，实现与 API Key 智商监控联动。
- **Phase 4 · 账号资产台账收编（替代 `/zlux/test`）**：独立加密表安全保管邮箱/密码/2FA、GPT 密码/2FA、卡号、注册时间、升级状态与月费成本，通过邮箱自动关联到 `account_lifecycle_profiles`。
