# sub2api-z · 开发日志

记录时区：Asia/Shanghai。新记录放在顶部。每次工作须记录需求/问题、具体改动与涉及文件、验证方法和结果、已知限制与交付状态；咨询排查、上游同步与纯文档治理也需记录。

---

## 2026-12-30 · `v0.2.32-z.31`（供应商新增「已收藏」分栏收纳 + 自动清理不可用本地分组且不再显示无名 `#ID` + 上游分组变更提示优化）

- **需求 / 问题**：
  1. 用户在「供应商设置」中保存外部 `sub2api` 通道时反复报错 `本地分组不可用或不允许 API Key，请检查分组和管理员权限`，原因是本地账号残留已删除/已停用/仅限 OAuth 的分组（前端仅显示无名 `#56` 按钮，既看不懂来源又阻塞保存）；
  2. 暂时不想使用或已欠费停用的供应商占据主列表，用户希望将其一键挪入「收藏」收纳，不影响日常查看与主看板汇总；
  3. 上游更换 Key 所属分组时提示条仅显示两个数字编号且容易漏点「确认新分组」。
- **具体改动与涉及文件**：
  1. **后端不可用分组精准中文诊断与收藏字段**：
     - [supplier_client.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_client.go)：`SupplierConfig` 新增 `Archived bool`（`json:"archived,omitempty"`，零 SQL 迁移，向后兼容）；
     - [supplier_accounts.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_accounts.go)：将 `supplierGroupsValid` 升级为 `validateSupplierGroups`，优先拉取 `/admin/groups/all?include_inactive=true`（旧桩失败时回退 `?platform=openai`），精确点名每个不可用分组及原因（`已删除分组 #ID` / `「名称」（已停用）` / `「名称」（仅限 OAuth，不允许 API Key）` / `「名称」（非 OpenAI 分组）`）；
     - [supplier_standalone_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_standalone_z_test.go)：新增 `TestValidateSupplierGroupsReportsExactReasonsAndArchivedConfig` 竞态单测。
  2. **前端自动清理不可用分组、消除无名 `#ID` 与上游分组变更交互优化**：
     - [standalone.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/standalone.js)：`suppliers.groups` 改为请求 `/admin/groups/all?include_inactive=true` 并保留 `name`、`usable` 与 `reason` 元信息；
     - [supplier-editor.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/supplier-editor.js)：① 「本地分组 · 多选」仅展示可用的 OpenAI API Key 分组，不再出现无名 `#56` 按钮；② 打开通道或切换绑定账号时，若存在已删除/已停用/仅 OAuth/非 OpenAI 分组则自动从选中列表剔除，并在下方明确展示中文名称与原因（`已自动忽略不可用分组：...（保存后同步清理）`），保存时即使本地旧配置无变更也强制写回原版账号完成清理；③ 上游分组变更提示条补充新分组中文名、高亮「确认新分组」主按钮，漏点提交时自动展开通道并滚屏定位；④ `sub2api` 与独立供应商设置弹窗均支持并保留 `archived` 勾选状态。
  3. **前端供应商「使用中 / 已收藏」分栏收纳**：
     - [suppliers.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/suppliers.js) & [styles.css](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/styles.css)：① 列表顶部新增复用 `.sp-segment` 风格的「使用中 (M) / 已收藏 (N)」切换条；② 供应商卡片右上角支持一键「移入收藏」「移回使用中」，已收藏卡片额外提供一键「暂停管理 / 恢复管理」；③ 顶部 4 项 KPI 汇总、自有号池汇总与融合调度仅统计「使用中」供应商，历史账单仍完整保留于「真实利润」。
  4. **版本与文档**：[VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 递增为 `0.2.32-z.31`，同步更新 [PROJECT.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/PROJECT.md) 与 [TASKS.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/TASKS.md)。
- **验证方法与结果**：
  - 语法与后端检查：`node --check`（`standalone.js`、`suppliers.js`、`supplier-editor.js`）、`go vet ./internal/builtinmonitor/...`、`go test -v -race -tags=unit -count=1 ./internal/builtinmonitor/...`（11/11 通过）、`go build -tags embed -o /dev/null ./cmd/server`：**全部通过**；
  - 浏览器本地模拟实测（本地模拟后端 `127.0.0.1:18931` 加载真实 `backend/internal/builtinmonitor/ui` 资源，`1440×900` 与 `390×844`）：
    - 验证「移入收藏」→「已收藏 (1)」→ 一键「暂停管理」→「移回使用中」完整闭环与 0 控制台报错；
    - 验证 `zakoapi.ai` 打开设置更新通道列表后显示「上游分组 #235 已改为 #105（CodexPro-默认）」、「本地分组 · 多选」仅显示可用分组（无 `#56/#57/#58`）并明确提示 `已自动忽略不可用分组：已删除分组 #56、「旧停用分组」（已停用）、「纯OAuth专享组」（仅限 OAuth）`，点击「确认新分组」并「保存并完成」后经 `/_debug/last_apply` 核实写回 `groups: [1, 2]`、`group_id: 105`；
    - 过程中发现并修复 `.sp-view-bar` 在「使用中」标签下调用 `replaceChildren(seg, null)` 渲染出多余 `"null"` 文本节点的问题，复测确认彻底消除；`390×844` 窄屏实测无横向溢出、无按钮裁切；
  - **未验证项**：尚未提交推送发版及在真实生产 Linux 服务器上实机升级验证。
- **交付状态**：已提交至 `main-z` 并打 annotated tag `v0.2.32-z.31` 推送至 `origin`，触发 GitHub Actions 构建发版。

---

## 2026-12-30 · `v0.2.32-z.30`（修复 `sub2api` 供应商改动分组误报 `待核对` + Z-13「凭据与候补池」及无浏览器本地 2FA 登录 Worker、Team 自动踢出换号与最少在线水位补位）

- **需求 / 问题**：
  1. 在主后台给 `sub2api` 供应商通道绑定的本地账号新增或调整分组时，供应商页错误将通道标为「待核对 / 本地账号地址或分组变化，请核对设置」，导致通道卡在「未评估」且冻结熔断与融合调度；
  2. 新增完整的「凭据与候补池」模块，集中加密保管 Team 账号 `邮箱----密码----2FA` 或绑定已有本地 OAuth 备胎账号，支持设置目标正常分组与**最少在线正常号数 (`min_online_count`)**，在账号死亡（401/封号/停用/过期）或降智（智商检测判为降智）时自动踢出并从候补队列顶班补位，并内置零手动安装依赖的本地无浏览器 2FA 登录 Worker。
- **具体改动与涉及文件**：
  1. **修复 `sub2api` 供应商本地分组变更误报 `待核对`**：
     - [supplier_routing.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_routing.go)：移除 `routeChannel` 中 `sameSupplierGroups` 比对限制，仅保留 `base_url` 一致性校验，提示文案收口为「本地账号地址变化，请核对设置」；
     - [supplier-editor.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/supplier-editor.js)：打开供应商编辑弹窗时优先读取本地账号实时 `group_ids`，不再用旧配置覆盖；
     - [supplier_standalone_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_standalone_z_test.go)：新增 `TestSub2APISupplierAllowsLocalGroupChangesWithoutWarning` 竞态单测。
  2. **数据库迁移与加密凭据库**：
     - 新增 [260_credential_pool_z.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/260_credential_pool_z.sql)（4 张独立表：`credential_pool_settings`、`credential_pool_items`、`credential_pool_jobs`、`credential_pool_events`，不改动任何官方表）与迁移单测 [credential_pool_migration_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/credential_pool_migration_test.go)；
     - 新增 [credential_pool_crypto_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/credential_pool_crypto_z.go)：AES-256-GCM 独立加密库（密钥优先级：`SUB2API_CREDENTIAL_KEY` 环境变量 → `<dataDir>/secrets/credential-pool.key` 0600 密钥文件 → `settings` 表兜底），前端 API 绝不回传明文密码与 2FA 密钥。
  3. **候补池核心服务、自动踢出/补位引擎与 Admin/Worker API**：
     - 新增 [credential_pool_types_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/credential_pool_types_z.go)、[credential_pool_repo_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/credential_pool_repo_z.go)、[credential_pool_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/credential_pool_service_z.go)、[credential_pool_handler_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/credential_pool_handler_z.go) 及端到端竞态单测 [credential_pool_service_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/credential_pool_service_z_test.go)；
     - 挂载至 [repository/wire.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/wire.go)、[service/wire.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/wire.go)、[handler/handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/handler.go)、[handler/wire.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/wire.go)、[server/routes/admin.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/server/routes/admin.go)、[cmd/server/wire.go](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/wire.go)、[cmd/server/wire_gen.go](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/wire_gen.go) 与 [cmd/server/wire_gen_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/wire_gen_test.go)；
     - 完整支持：目标正常组统计、自动踢出死号 / 降智（联动 `account_monitor_account_state`）/ 可选 7d 满额号（`pause` / `move_group` / `delete`）、优先无感顶班已授权备胎再排队 2FA 自动登录、防烧号护栏（`max_replenish_per_hour`、`max_consecutive_failures` 自动暂停+一键恢复、`require_proxy` 强制代理禁止裸奔、`verify_before_online`），以及 Worker 拉取/上报和远程 `Session Studio` 引擎兼容。
  4. **托管式无浏览器本地 2FA 登录 Worker 与独立 CI 打包**：
     - 新增 [backend/internal/reauthruntime_z/](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/reauthruntime_z/runtime.go)（含安全防路径穿越/防符号链接解压、SHA-256 校验、`--check` 自检、子进程监督重启与单测），支持 `managed`（Linux 首次使用自动下载校验 Release 便携包）、`override`（`SUB2API_REAUTH_RUNTIME_DIR`）与 `external`（`SUB2API_CREDENTIAL_WORKER_TOKEN`）三种运行模式；
     - 新增 [tools/reauth-runtime-z/](file:///Users/zlux/subPlugin/sub2api-z/tools/reauth-runtime-z/worker.py)（基于 `poxiao33/toSub2` 便携 Python/Node 协议栈）及独立 GitHub Actions 工作流 [.github/workflows/reauth-runtime-z.yml](file:///Users/zlux/subPlugin/sub2api-z/.github/workflows/reauth-runtime-z.yml)（零修改官方 `release.yml`，随 `v*-z.*` 自动构建并上传 `sub2api-reauth_<ver>_linux_amd64.tar.gz` 与 `.sha256`）。
  5. **原生前端「凭据与候补池」页面（双语 `zh`/`en`）**：
     - 新增 [credentialPool.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/api/admin/credentialPool.ts)、[zh/admin/credentialPool.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/credentialPool.ts)、[en/admin/credentialPool.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/credentialPool.ts)、[CredentialPoolView.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/CredentialPoolView.vue) 与 [CredentialPoolView.spec.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/__tests__/CredentialPoolView.spec.ts)；
     - 挂载至侧边栏 [AppSidebar.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/layout/AppSidebar.vue)、路由 [router/index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/router/index.ts)、API 索引与中英文公共词条。
  6. **版本与文档**：[VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 递增为 `0.2.32-z.30`，同步更新 [PROJECT.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/PROJECT.md) 与 [TASKS.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/TASKS.md)。
- **验证方法与结果**：
  - 后端竞态单测与静态检查：`go test -v -race -tags=unit -count=1 ./internal/reauthruntime_z/... ./internal/builtinmonitor/... ./migrations`、`go test -v -race -tags=unit -count=1 ./internal/service -run "TestCredentialPool"`、`go test -v -tags=unit -count=1 ./cmd/server -run "TestProvide"`（含 `CredentialPoolService` cleanup）、`go vet`：**全部通过**；
  - 脚本语法检查：`python3 -m py_compile`（`tools/reauth-runtime-z/*.py`）、`node --check`（`*.mjs` 与 `supplier-editor.js`）、`bash -n tools/reauth-runtime-z/build.sh`：**全部通过**；
  - 前端测试、i18n 一致性与构建：`vitest run src/views/admin/__tests__/CredentialPoolView.spec.ts`（6/6 通过）、`pnpm run check:i18n`（3/3 通过）、`vue-tsc -b` + `vite build`：**全部通过**（过程中发现并修复 vue-i18n v11 占位符中的 `@` 转义问题）；
  - 嵌入式单二进制编译：`go build -tags embed -o /dev/null ./cmd/server`：**通过**；
  - 浏览器本地模拟实测（本地模拟后端 `127.0.0.1:18099` 加载真实 `backend/internal/web/dist` 构建产物）：
    - 走查 `1440×900` 桌面与 `768×900` 窄屏、三标签切换（候补与凭据列表 / 自动换号流水 / 登录任务队列）、长邮箱截断、批量导入空提交错误保留草稿 + 切换 OAuth 备胎标签清错、水位规则修改保存并即时刷新 KPI；
    - 发现并即时修复 5 项界面细节：移除与顶栏重复的卡片标题、将更新时间并入状态列使 6 列表格在 `1440×900` 实现零横向溢出（`1118px === 1118px`，所有操作按钮完整可见）、为凭据徽章加 `whitespace-nowrap` 杜绝竖排断字、将易误解的 `2 / -1` 改为语义清晰的 `已踢出淘汰 1` 徽章、取消 KPI 第 4 卡标题截断并在导入弹窗切页时清理校验提示；复检确认全部修复且 0 控制台报错；
  - **未验证项（实话说明）**：① 尚未在真实 PostgreSQL 数据库上实跑 `260_credential_pool_z.sql` 迁移；② 尚未在真实 Linux `amd64` 生产服务器上实测首次自动下载 GitHub Actions 构建的 `sub2api-reauth_0.2.32-z.30_linux_amd64.tar.gz` 并对真实 OpenAI Team 账号跑通无浏览器 2FA 登录（该便携运行包由推送标签后 GitHub Actions `ubuntu-latest` Docker 构建并附加到 Release）。
- **交付状态**：即将提交至 `main-z` 并打 annotated tag `v0.2.32-z.30` 推送至 `origin`，触发官方 `Release` 与独立 `Build Reauth Runtime (sub2api-z)` 双工作流构建发版。

---

## 2026-12-30 · 参考仓库同步与调研：`sub2api-zuchengchen` / `sub2api-ranxi2001` 一键授权登录与「凭证运营（Token Guard V2）」

- **需求**：拉取参考仓库 `sub2api-zuchengchen`（`main-czc`）与 `sub2api-ranxi2001`（`production`）最新版本，核查其中一键授权登录与「凭证守护 / 凭证运营」机制的实现与名称。
- **同步与源码核查结果（只读拉取与调研，未改动 `sub2api-z` 业务代码）**：
  - `sub2api-zuchengchen` 已快进至 `a7cd77137`（`czc-v2026.12.29.1` / `0.2.29.18`，新增独立 Rust `codex-transport` 传输层与会话路由修复）；
  - `sub2api-ranxi2001` 已快进至 `34001d28e`（`v2.33.4`，含 `CustomUpstream`、供应商看板、QQBot 审核与账号性能指标）；
  - 两仓共用同一套一键授权登录与凭证守护系统：代码名 **`Token Guard V2`**（`account_token_guard_v2` / `TokenGuardV2View.vue`），UI 中文正式名为 **「凭证运营」**（搭配 **「2FA 登录导入」**），支持 `账号----密码----2FA` 批量首次登录（默认调远程 `Session Studio` 协议或本地 Worker）、本地独立加密密钥落库密码与 2FA、定时巡检失败后由纯 HTTP 协议无浏览器本地 Worker（基于 `poxiao33/toSub2` + Python/Node 便携运行包）自动重登，并支持 **SIWC / Codex / Excel OAuth 授权**、**2FA 自动换绑** 与 **导出 ChatGPT Session**（`ranxi2001` 仅在巡检循环多了一处 `QueueMissingExcelAuthorizations`）。
- **验证方法与结果**：仅 `git pull --ff-only` 拉取参考仓与静态源码核查；无 `sub2api-z` 业务改动、无版本变更。

---

## 2026-12-30 · `v0.2.32-z.29`（Z-12 供应商支持「独立 API / 自营号池（免登录）」与融合调度一键切档位）

- **需求**：
  1. 用户自有账号迁至 CPR（`codex-proxy-rs`）后，以本地 OpenAI API Key 账号接入 `sub2api-z`，希望能在「账号管理 → 供应商」页免登录将其纳管为独立/自营号池供应商（同时兼容非 `sub2api` 的第三方纯 Key 上游）；
  2. 融合调度支持为通道提供多档位选择（默认自有基准档 P10，可一键切至先用档 P5、兜底档 P20、按规则自动排位或手动固定）。
- **具体改动与涉及文件**：
  1. **后端独立供应商、本地采集、原生探针、利润隔离与档位切换**：
     - 新增 [supplier_standalone_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_standalone_z.go)：定义 `standalone` 供应商与 `mix_mode`（`ahead`/`own`/`behind`/`auto`/`manual`），实现独立供应商校验、本地免登录同步（今日本地缓存率、1h/1d 首字与 TPS、近 1 小时上游报错率、本地钱包+订阅收入，外部纯 Key 按官方价×固定成本倍率估算成本/毛利）、`keep` 无损解绑（保留原账号及调度状态），以及 `setChannelMixMode`（持久化 `mix_mode` 并对固定档位即时写入原版账号优先级）；
     - 最小侵入挂载：[service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/service.go)、[supplier_client.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_client.go)、[supplier_detect.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_detect.go)、[probe.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/probe.go)（独立通道直走进程内 `DoNativeAPIKeyProbe`）、[supplier_monitor.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_monitor.go)（新增 `POST /suppliers/mix-mode` 与独立同步分发）、[supplier_routing.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_routing.go)（放行本机/内网/HTTP 地址与本地分组变动、自营号池跳过余额不足熔断）、[supplier_accounts.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_accounts.go)、[supplier_mix.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_mix.go)（固定档位评估、自营号池自动排位免价格线限制）、[supplier_compare.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_compare.go) 与 [profit.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/profit.go)（自营号池排除外部采购成本、保留在自有产出中）；
     - 新增竞态单测 [supplier_standalone_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_standalone_z_test.go)。
  2. **供应商前端 UI（`/account-monitor/`）**：
     - [standalone.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/standalone.js)：转发 `suppliers.mix-mode`；
     - [supplier-editor.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/supplier-editor.js)：新建供应商顶部新增「登录 sub2api 站点 / 独立 API / 自营号池（免登录）」模式切换；独立表单支持勾选已有本地 OpenAI API Key 账号（含已占用防冲突提示）、勾选「标记为自有号池（自营，如 CPR）」、外部纯 Key 默认/单通道固定成本倍率、融合调度默认档位与检测策略，解绑默认「仅解除供应商绑定（保留原账号与调度状态）」；
     - [suppliers.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/suppliers.js)、[supplier-mix.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/supplier-mix.js)、[styles.css](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/styles.css)：顶部「自有号池」卡片自动汇总自营号池通道实时流量与分组；概览 4 卡与卡片头部区分自营号池与外部通道；通道行与明细弹窗新增 5 档融合调度一键选择器并修复紧凑 `<select>` 右侧内边距避免文字压住下拉箭头。
  3. **版本与文档**：[VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 递增为 `0.2.32-z.29`，同步更新 [PROJECT.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/PROJECT.md) 与 [TASKS.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/TASKS.md)。
- **验证方法与结果**：
  - JS 语法检查：`node --check` 校验 `standalone.js`、`supplier-mix.js`、`suppliers.js`、`supplier-editor.js`：**全部通过**；
  - 后端竞态单测与静态检查：`go test -v -race -tags=unit -count=1 ./internal/builtinmonitor/...`（9/9 通过，0 竞态）、`go vet ./internal/builtinmonitor/...`：**全部通过**；
  - 嵌入式单二进制编译：`go build -tags embed -o /dev/null ./cmd/server`：**通过**；
  - 浏览器本地模拟实测（本地模拟后端 `127.0.0.1:18923` 加载真实 UI 资源）：完整走查新建自营号池 `CPR 自有号池`（绑定 `#101`）、顶部「自有号池」卡片实时点亮、行内一键切档位（`基准档 P10` → `先用档 P5` 优先级即时更新且融合调度移入先用档）、新建外部纯 Key 供应商 `第三方纯Key站`（固定成本倍率 `0.35×`、防冲突灰态禁用 `#101`、混合概览与成本毛利核算）、通道明细弹窗与 `390×844` 窄屏排版：**全部功能通过，0 JS 控制台报错**，并据此顺手修复了 `.sp-mix-mode` 右侧 `padding-right`；
  - **未验证项**：尚未在真实线上环境与生产 CPR 实例中实测智商探针及真实流量同步，待推送升级后在生产环境核验。
- **交付状态**：已提交至 `main-z` 并打 annotated tag `v0.2.32-z.29` 推送至 `origin` 触发 GitHub Actions 发版。

---

## 2026-12-30 · 产品与架构咨询：将自有 CPR 号池纳入「供应商」页作为独立/自营供应商

- **问题**：用户自有账号已迁移至 CPR（`codex-proxy-rs`），目前 `sub2api-z`「供应商」页（`builtinmonitor`）的「自有 OAuth 号池」显示 `0 个`，而「接入供应商」强制要求登录另一台公网 `sub2api`（账密或 `rt_` Refresh Token），导致自有 CPR 号池或非 `sub2api` 独立 API 渠道无法以供应商形式纳管。
- **源码核查与设计建议（仅咨询与方案讨论，未改业务代码）**：
  - 核查 [supplier_client.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_client.go)、[supplier_monitor.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_monitor.go)、[supplier_traffic.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_traffic.go)、[supplier_mix.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/supplier_mix.go)、[suppliers.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/suppliers.js) 与 [supplier-editor.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/supplier-editor.js)：当前供应商指标中缓存率、首字 TTFT、输出 TPS、上游报错率、智商检测、熔断恢复与融合调度均高度依赖本地账号与本地日志，仅余额/账单/拉 Key 依赖上游 `sub2api` 登录态。
  - 建议新增「独立 API / 自营号池供应商（免登录）」类型：支持直接绑定已有本地 OpenAI API Key 账号（含内网/本机 CPR 地址）或新建托管通道，按「自营号池（归入自有号池汇总与融合调度基准档，不混入外部采购余额成本）」或「外部纯 Key 供应商（可选手工固定成本倍率参与毛利与融合调度）」区分。
- **验证方法与结果**：仅只读代码核查与方案输出；无业务代码改动、无版本变更与构建。

---

## 2026-12-29 · `v0.2.32-z.28`（账号生命周期清晰分离「当前在用 / 历史已删·已结束」+ 无凭据迁移导出）

- **需求**：
  1. 删除账号后，账号生命周期档案、每日统计、降智时间轴与事件流水永久保留不被删除，且页面清晰区分「当前仍在 `sub2api` 使用的账号」与「已删除、生命周期已结束的归档账号」；
  2. 新增一键迁移导出功能，将 `sub2api-z` 沉淀的生命周期数据（不含任何 Token、密钥或账号凭据）导出为兼容 CPR Sentinel（`sentinel-migration-v1`）的 JSON，支持按范围（全部沉淀 / 仅当前在用 / 仅历史已删）与平台筛选导出。
- **具体改动与涉及文件**：
  1. **后端迁移导出接口（仅新增独立 `*_z.go` 文件与最小挂载点）**：
     - [account_lifecycle_export_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_export_z.go)：定义 `LifecycleMigrationBundle`、`LifecycleMigratedAccount`、`NormalizeLifecycleMigrationFilter` 与 `ExportMigrationBundle`，输出与 `cpr-sentinel` `POST api/migration/preview` / `import` 完全对齐的 `sentinel-migration-v1` JSON（Unix 毫秒时间戳、零凭据字段）；
     - [account_lifecycle_export_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/account_lifecycle_export_z.go)：实现 `ExportMigrationAccounts`，关联 `account_lifecycle_profiles`、`accounts`（仅读非敏感元数据列）、`account_lifecycle_daily_stats` 与 `account_monitor_account_state`（账单地区），支持 `scope = all | active | paid_active | expired_free | archived` 与 `platform = openai | all | <具体平台>`；
     - [account_lifecycle_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_service_z.go)、[account_lifecycle_handler_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/account_lifecycle_handler_z.go)、[admin.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/server/routes/admin.go)：注册 `GET /api/v1/admin/account-lifecycle/export-migration`，返回 `Content-Disposition: attachment; filename="sub2api-lifecycle-migration-<scope>-<ts>.json"` 与 `Cache-Control: no-store`；
     - [account_lifecycle_service_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_service_z_test.go)、[account_lifecycle_handler_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/account_lifecycle_handler_z_test.go)：新增 `TestAccountLifecycleExportMigrationBundle` 与 Handler 导出端点单测。
  2. **前端分栏优化与导出弹窗**：
     - [accountLifecycle.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/api/admin/accountLifecycle.ts)：新增 `exportMigrationBundle` 下载封装；
     - [AccountLifecycleView.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/AccountLifecycleView.vue)：顶部视图标签以视觉分隔清晰区分现役池（「在役付费」/ 新增「当前在用」`stage=active` /「已到期 / 免费」）与已结束归档（「历史已删 · 已结束」`stage=archived` 琥珀徽章 + 顶部永久沉淀说明横幅 /「全部沉淀」`all`）；右上角新增「导出迁移数据」按钮与范围/平台选择弹窗（附零凭据安全提示）；
     - [zh/admin/accountLifecycle.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/accountLifecycle.ts)、[en/admin/accountLifecycle.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/accountLifecycle.ts) 与 [AccountLifecycleView.spec.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/__tests__/AccountLifecycleView.spec.ts)：补齐双语 i18n 与「当前在用」切换、归档横幅及迁移导出弹窗单测；
  3. **版本与文档**：[VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 递增为 `0.2.32-z.28`，同步更新 [PROJECT.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/PROJECT.md) 与 [TASKS.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/TASKS.md)。
- **验证方法与结果**：
  - 后端竞态单测：`go test -v -race -tags=unit -count=1 ./internal/service -run "TestAccountLifecycle"`（3/3 通过）、`go test -v -race -tags=unit -count=1 ./internal/handler/admin -run "TestAccountLifecycle"`（通过）；
  - 后端静态检查与嵌入式构建：`go vet ./internal/service ./internal/repository ./internal/handler/admin ./internal/server/routes` 与 `go build -tags embed -o /dev/null ./cmd/server`：**全部通过**；
  - 前端单测与全量构建：`pnpm exec vitest run src/views/admin/__tests__/AccountLifecycleView.spec.ts`（2/2 通过）、`pnpm run build`（含 `check:i18n` 3/3、`vue-tsc -b` 与 Vite 构建至 `backend/internal/web/dist`）：**全部通过**；
  - **未验证项**：未在真实线上 PostgreSQL 与实时浏览器中打开「账号生命周期」页走查导出 JSON 并导入 CPR Sentinel，待推送升级后在生产环境实测。
- **交付状态**：已在 `main-z` 提交并本地打 annotated tag `v0.2.32-z.28`（待用户确认推送后触发 GitHub Actions 发版）。

---

## 2026-12-28 · 深度调研咨询：防止 OpenAI 对话串与防降智机制跨仓对比（CPR / 官方 `sub2api v0.2.33` / `sub2api-z` / `codex` / `vm2api` / `ranxi2001` / `rust-g`）

- **需求**：删除误拉的 `Max-109/codex-proxy-rs` 目录，拉取最新 `zyycn/codex-proxy-rs`（`v3.70.1-rc.1` / `e11c7f26b`）与官方 `Wei-Shaw/sub2api`（`v0.2.33` / `9440458c1`），系统研究各大代理与 OpenAI 官方 Codex 客户端在「防止对话串（多用户/多会话串号、切号带旧密文/旧状态）→ 避免触发 OpenAI 风控降智」上的源码级实现与差异。
- **核心发现（仅静态源码分析，未改业务代码）**：
  1. **OpenAI 官方 Codex（`openai/codex`）暴露给服务端的 4 类可检测串号信号**：
     - 强加密/状态铁证：`input[]` 账号绑定密文（除 `reasoning` 外还包括 `compaction`/`compaction_summary`/`context_compaction` 及 `output.encrypted_content` 下的 `message`/`function_call`/`encrypted_function_args` 等）、`x-codex-turn-state`（只允许同 turn 回带且 WS 严禁放握手头、只能放帧内 `client_metadata`）、`previous_response_id`、耦合服务端 `item.id`；
     - 会话/设备拓扑冲突：`session-id`/`thread-id`/`x-client-request-id`/`x-codex-window-id`/`prompt_cache_key`/`x-codex-installation-id` 跨号重合或同号多设备并发；
     - 底层传输与路由状态串线：WS 连接跨用户复用、H2 连接池合并、Cookie（`__cf_bm`/`__cflb`/`__oailb`）串号；
     - 多人拼车并发/RPM 形态异常。
  2. **CPR（`refs/codex-proxy-rs-zyycn` `v3.70.1-rc.1`）**：防串最严密——新增 `correlationScope=client_account`（迁移 `0068`）+ UUIDv7 保真 + `Drop` 可逆投影；`AccountAffinity::Strict` + `follow_only` 子线程锁原号 + `RotateForClientReplay` 切号强制客户端重放；**13 维 WS 池键** + 3 条 HTTP Lane 最长公共前缀匹配 + 集群 Relay `generation` 校验；按 `oauth_identity_key` 严格隔离的 CF Cookie 与 Guardian 路由 Cookie（`__oailb`/`__cflb`）；账号级 60s 滑动窗口 RPM 与 29/17 精确 Wire 头序。
  3. **官方 `sub2api`（`v0.2.33`）进步与源码缺口**：
     - 进步：新增 PR #9618（按报错 `item_id` 精准失效密文谱系）、PR #9708（`openai_account_bound_history.go` 400 自包含剥离重试）、PR #9672（旁路模型保留主会话粘性）、PR #9658（WS bridge 剔除已消费 `compaction_trigger`）。
     - 源码缺口：① 默认 `ctx_pool` + `codex_fingerprint_mode=off` 下空闲 WS 连接会跨用户复用；② WS 握手未调 `guardOpenAICodexTurnStateEcho` 且 `stateStore.sessionToTurnState` 键不含 `accountID`；③ `GenerateSessionHash` 不含 `APIKeyID`/`UserID` 且 WS 入口缺 `previous_response_id` 跨用户归属校验；④ OAuth A→B 切号不事前剥离 `encrypted_content`（等 B 报 400 再重试，首跳已暴露密文）。
  4. **参考仓库亮点**：`vm2api` 拥有 **`encrypted_content` 铸造账号所有权 LRU 表**（事前零破绽剥离，覆盖粘性过期与外部历史）、`SessionGateTable` 同会话 FIFO 串行门禁、以及零探针被动降智识别（前沿模型缺 `x-codex-safety-buffering-enabled` + `top_p == 0.98` 连续 3 次）；`rust-g` 实现按 `(account, proxy)` 独立 `reqwest::Client` 杜绝 H2 复用；`ranxi2001` 含 Agent Message 归属追踪与 RPM/WindowCost 粘性缓冲黄区。
  5. **`sub2api-z`（`v0.2.32-z.27`）待补缺口**：
     - `StripOpenAIEncryptedReasoningForCrossAccount` 未整项删除 `compaction`/`compaction_summary`/`context_compaction`、未清理耦合服务端 `id`/`encrypted_function_args`/嵌套密文；
     - 缺少 `vm2api` 风格的 `encrypted_content` 铸造账号所有权表（粘性过期或外部历史会漏网）；
     - 尚未合入官方 `v0.2.33` 上述 4 项补丁，且继承了官方 `ctx_pool` 空闲跨用户复用风险、`GenerateSessionHash` 缺 `APIKeyID` 与 WS 入口缺 `previous_response_id` 跨用户归属校验；
     - 主网关 `codexwire` 转发链路尚未接入 per-account 隔离的 CF + `__oailb`/`__cflb` 基础设施 Cookie Jar（当前仅 `builtinmonitor` 探针有）。
- **验证方法与结果**：仅拉取参考仓库与只读静态源码核查；无业务代码改动、无版本变更与构建。

---

## 2026-12-25 · 问题排查咨询：`/v1/responses` 报错 `408 Timed out reading request body`

- **问题**：用户反馈线上 `sub2api-z` 运维日志中出现 `/v1/responses` 返回 `HTTP 408`、`invalid_request_error`、`Timed out reading request body`（模型、上游状态码与上游错误均为空）。
- **排查定位（源码静态核查，未改业务代码）**：
  - [http.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/server/http.go#L163) 为网关挂载了官方 `v0.2.32` 原生中间件 [WithBodyReadTimeout](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/pkg/httputil/read_timeout.go#L15-L38)，对每次请求体 socket 读取设置单次读超时（[config.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/config/config.go#L2718) 默认 `gateway.request_body_read_timeout_seconds: 120`）。
  - [openai_gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/openai_gateway_handler.go#L460-L468) 在读入请求体阶段捕获读超时后，经 [body_read_error.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/pkg/httputil/body_read_error.go#L93-L95) 归类为 `read_timeout` 并直接返回 `408`。
  - **结论**：属于客户端/链路侧上传请求体卡死或半开连接超时（发生在选号与请求上游之前，不触达 OpenAI、不扣费、不损伤账号）；偶发无需处理，若高频出现可结合 `journalctl -u sub2api` 中 `error_kind=read_timeout` 的 `bytes_read`/`content_length`/`read_ms` 排查弱网大包或前置反代 `proxy_request_buffering` / `client_body_timeout` 配置。
- **验证方法与结果**：仅静态核查源码、Git 历史与部署文档，无代码改动、无版本变更与打包。

---

## 2026-12-25 · `v0.2.32-z.27`（修复 SIWC 转发带工具请求报 `Missing required parameter: 'tools[4].description'`）

- **问题**：真实流量经 SIWC 通道发送带工具请求时，OpenAI 返回 `[ObjectParam] [tools[4].description] [missing_required_parameter] Missing required parameter: 'tools[4].description'.`。
- **根因与修复**：
  - [openai_siwc_gateway_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_gateway_z.go)：前期从 `sub2api-ranxi2001` 移植的工具归组逻辑把 `function`/`custom` 工具强行包进了 `{"type":"namespace","name":"functions","tools":local}`，而 OpenAI Responses API 对 `type="namespace"` 严格要求必填 `description` 字段，同时强行改写 namespace 也会破坏扁平工具匹配（`open-webui-chatgpt-siwc` 与 `sub2api-no2api` 均不包裹）。现改为：
    1. 原样保留扁平 `function` / `custom` 工具声明与顺序，不再合成 `namespace:functions`；
    2. 新增 `normalizeSIWCLocalTool` 拍平偶发 Chat Completions 嵌套 `function` 对象，并为缺失/空白 `description` 的 `function` / `custom` 与 `namespace` 工具自动补齐非空描述；
    3. 一并放行 `web_search_preview_2025_03_11` 与 `tool_search`。
  - [openai_siwc_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_z_test.go) 与 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION)：更新 `TestSIWCBodyNormalizationHTTPAndWS` 覆盖扁平工具保序与缺失 `description` 自动补齐；版本递增为 `0.2.32-z.27`。
- **验证方法与结果**：
  - `go test -v -race -tags=unit -count=1 ./internal/service -run "TestSIWC|TestOpenAIDualAuth|TestOpenAISIWC|TestVerifyOpenAISIWC"`、`go vet ./internal/service` 与 `go build -tags embed -o /dev/null ./cmd/server`：**全部通过**；
  - **未验证项**：待推送升级后在真实 SIWC 带工具流量下验证不再报 `tools[i].description` 缺失。
- **交付状态**：`main-z` 已提交 `0.2.32-z.27` 并打 annotated tag `v0.2.32-z.27` 推送至 `origin` 触发 GitHub Actions 发版。

---

## 2026-12-24 · `v0.2.32-z.26`（修复「验证 SIWC」硬编码 `gpt-5.4` 报 400 `model_not_found` + 改为 `GET /v1/models` 动态发现模型）

- **问题**：用户在 `v0.2.32-z.25` 点击「验证 SIWC」时，后端因写死 `model: "gpt-5.4"` 被 OpenAI 拒绝并返回 `HTTP 400 (model_not_found): The 'gpt-5.4' model is not supported when using Codex with a ChatGPT account.`；同时发现备用态下调用 `doOpenAIAccountTestUpstream` 存在经过 Codex OAuth 插件拦截的隐患。
- **具体改动与涉及文件**：
  1. [openai_siwc_dual_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_dual_z.go)：
     - 彻底移除写死的 `"gpt-5.4"`，新增 `discoverSIWCVerifyModels`：先拿 `siwc_access_token` 直连 `GET https://api.openai.com/v1/models` 动态发现该账号实时可用模型（过滤 image/audio/tts/whisper/embedding/moderation 等非 Responses 模型；若 `/v1/models` 直接返回 403 则立即标红 `ineligible`），并以账号 `openai_oauth_supported_models`、`model_mapping` 与 `gpt-6.3-astra`/`gpt-6.2-sol`/`gpt-6.1-sol` 作为兜底；
     - `VerifyOpenAISIWC` 改直连 `s.httpUpstream.Do`（彻底绕过 `pluginManager` 与 Codex TLS），按候选列表最多试 3 个模型，遇 `400 model_not_found` 自动顺延下一个，遇 `403` 立即停止并落库 `ineligible`，200 返回实际验证通过的 `model`；
  2. [account_siwc_dual_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/account_siwc_dual_z.go)、[standalone.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/standalone.js)、[app.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/app.js)：返回并展示验证通过的实际模型名（如 `SIWC 验证通过（gpt-6.3-astra · HTTP 200）`）；
  3. [openai_siwc_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_z_test.go) 与 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION)：新增 `TestVerifyOpenAISIWC_ModelDiscoveryFallbackAnd403` 覆盖 `/v1/models` 动态发现、400 回落下一模型、OpenClaw UA 与 403 即停；版本递增为 `0.2.32-z.26`。
- **验证方法与结果**：
  - `node --check`（`standalone.js`、`app.js`）：**通过**；
  - `go test -v -race -tags=unit -count=1 ./internal/service -run "TestVerifyOpenAISIWC|TestOpenAISIWC|TestOpenAIDualAuth|TestSIWC"`：**9/9 通过（0 数据竞态）**；
  - `go vet ./internal/service ./internal/handler/admin` 与 `go build -tags embed -o /dev/null ./cmd/server`：**通过**；
  - **未验证项**：待推送升级后在真实 Plus/Pro 账号上实测点击「验证SIWC」返回实际可用模型并 200 通过。
- **交付状态**：`main-z` 已提交 `0.2.32-z.26` 并打 annotated tag `v0.2.32-z.26` 推送至 `origin` 触发 GitHub Actions 发版。

---

## 2026-12-24 · `v0.2.32-z.25`（热修「验证 SIWC」路由 + 主页表格行内一键「验证SIWC / 启用SIWC」按钮）

- **问题与需求**：
  1. 用户升级 `v0.2.32-z.24` 后在「账号管理」详情页点击「验证 SIWC」，底部提示「验证 SIWC 失败：不支持的网页操作。」；
  2. 用户希望在主表页面就能直接看到按钮一键验证 SIWC（无需逐个点进账号设置弹窗）。
- **根因与具体改动**：
  1. [standalone.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/standalone.js#L1245)：`accountRequest` 顶层分发白名单数组补齐 `"account.siwc-verify"`，修复「不支持的网页操作」；
  2. [app.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/app.js) 与 [styles.css](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/styles.css)：主表「平台 / 类型」列在已绑定 SIWC 账号上按状态直接提供行内按钮——待验证/403 显示 **`验证SIWC`** / **`重验`**，验证通过且未启用时显示 **`启用SIWC`**，支持按账号独立并发验证（不锁整页）并实时刷新徽章与顶部提示；
  3. 更新 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 为 `0.2.32-z.25`。
- **验证方法与结果**：
  - `node --check`（`standalone.js`、`app.js`）：**全部通过**；
  - `go test -tags=unit ./internal/builtinmonitor/...` 与 `go build -tags embed -o /dev/null ./cmd/server`：**全部通过**；
  - **未验证项**：待发版升级后在线上主表与详情页实测点击「验证SIWC」与「启用SIWC」及宽窄屏排版。
- **交付状态**：`main-z` 已提交 `0.2.32-z.25` 并打 annotated tag `v0.2.32-z.25` 推送至 `origin` 触发 GitHub Actions 发版。

---

## 2026-12-24 · `v0.2.32-z.24`（SIWC 应用名默认改 `OpenClaw` + 授权后先手动验证再启用 + 403 无资格红标）

- **需求**：用户反馈三点：① 授权页应用名显示 `Sub2API` 太显眼，询问主流 SIWC 应用名；② 403 无资格账号必须有清晰醒目的标识；③ 授权完 SIWC 不要立刻接管线上流量，应先手动验证通过后再手动启用。
- **具体改动与涉及文件**：
  1. **默认应用名改为 `OpenClaw`（授权名与出站 UA 自洽）**：
     - [siwc_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/pkg/openai/siwc_z.go)：`SIWCAgentNameHint` 默认由 `"Sub2API"` 改为 `"OpenClaw"`（与 OpenAI 官方 SIWC Quickstart 示例及主流开源 Agent 一致）；
     - [openai_siwc_dual_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_dual_z.go) 与 [openai_siwc_gateway_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_gateway_z.go)：账号保存 `siwc_agent_name`（默认 `OpenClaw`），出站 `User-Agent` 按账号 `GetSIWCAgentName()` 生成（`OpenClaw (<os>; <arch>)`）。
  2. **授权后默认「待验证」+ 手动验证接口 + 403 永久打标与防误启用**：
     - [openai_siwc_dual_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_dual_z.go)、[openai_siwc_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_z.go)、[account_siwc_dual_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/account_siwc_dual_z.go)、[admin.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/server/routes/admin.go)：
       - 新增状态字段 `siwc_eligibility`（`unverified` / `verified` / `ineligible`）、`siwc_eligibility_error`、`siwc_checked_at`；
       - `bind_siwc` 在已有 OA 账号上默认 `activate=false`（保持 OA 正常服务，SIWC 处于「待验证」）；
       - `set_mode(siwc)` 强制要求 `siwc_eligibility == "verified"`，未验证或 403 无资格时返回明确 400 中文提示；
       - 新增 `POST /api/v1/admin/accounts/:id/siwc-verify`（`VerifySIWC` → `AccountTestService.VerifyOpenAISIWC`），支持在 OA 模式下按需调用 `RefreshSIWCAccountToken` 静默刷新 SIWC 令牌并拿 `siwc_access_token` 独立向 `https://api.openai.com/v1/responses` 发轻量探测（走绑定代理、绝不碰 OA），200 落库 `verified`，403 落库 `ineligible` 与错误摘要；
     - [openai_gateway_forward.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_forward.go)、[openai_gateway_passthrough.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_passthrough.go)、[openai_gateway_chat_completions.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_chat_completions.go)、[openai_gateway_messages.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_messages.go)：运行期网关命中 403 `subscription_sharing_user_not_eligible` 时同步触发 `recordSIWCIneligibleAsync` 异步落库红标；
     - [types.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/dto/types.go) 与 [mappers.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/dto/mappers.go)：`Account` 与 `AccountListItem` 透出 `siwc_eligibility`、`siwc_eligibility_error`、`siwc_checked_at`。
  3. **自有「账号管理」面板（`/account-monitor/`）与 Vue 后台同步**：
     - [standalone.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/standalone.js)、[index.html](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/index.html)、[app.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/app.js)、[styles.css](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/styles.css)：主表区分展示 `SIWC 403无资格`（红标）、`SIWC 待验证`（琥珀标）、`SIWC 已验证`（青绿标）与 `SIWC`+`OA额度`；单账号双授权卡片新增验证状态说明条与「验证 SIWC」按钮，未验证/403 时禁用「开启 SIWC」开关并提示先验证通过；
     - [index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/types/index.ts)、[accounts.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/api/admin/accounts.ts)、[ReAuthAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/admin/account/ReAuthAccountModal.vue)：新增 `verifySIWC` API 与字段类型，Vue 重授权绑定 SIWC 同步改为默认不自动启用。
  4. **测试与版本**：[openai_siwc_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_z_test.go) 更新 UA 断言为 `OpenClaw (` 并新增 `TestOpenAISIWCEligibilityLifecycleAndStandbyBind`；更新 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 为 `0.2.32-z.24`。
- **验证方法与结果**（本机自动化校验与构建）：
  - `node --check`（`standalone.js` / `add-account.js` / `app.js` / `suppliers.js`）：**全部通过**；
  - `pnpm run build`（含 `check:i18n` 3/3 + `vue-tsc -b` + `vite build`）：**通过（`29.20s`）**；
  - `go test -v -race -tags=unit -count=1 ./internal/pkg/openai -run "SIWC"`：**3/3 通过（`4.676s`）**；
  - `go test -v -race -tags=unit -count=1 ./internal/service -run "TestSIWC|TestOpenAIDualAuth|TestOpenAISIWC|TestMergePreservingSensitive|TestIsSensitiveCredentialKey"`：**14/14 通过（`3.664s`）**；
  - `go test -tags=unit ./internal/handler/dto ./internal/builtinmonitor/...`、`go test -tags=unit ./cmd/server -run TestProvide`、`go vet ./...` 与 `go build -tags embed -o /dev/null ./cmd/server`：**全部通过**；
  - **未验证项（如实说明）**：尚未在真实浏览器核验 `/account-monitor/` 双授权验证卡片宽窄屏排版，也尚未在线上用真实账号实测 `OpenClaw` 首次授权与 200/403 手动验证流程。
- **交付状态**：`main-z` 已提交 `0.2.32-z.24` 并打 annotated tag `v0.2.32-z.24` 推送至 `origin` 触发 GitHub Actions 发版。

---

## 2026-12-24 · `v0.2.32-z.23`（同账号双授权「OA 仅查额度 + SIWC 专职打请求」+ 自有「账号管理」面板补齐 SIWC + 更名为「账号管理」）

- **需求**：
  1. 在自有面板（`/account-monitor/`）补齐 SIWC 添加账号、重新授权与徽章，并将「账号检测」统一更名为「账号管理」；
  2. 支持**同一账号同时保留 OA 与 SIWC 双授权**：开启 SIWC 后停止 OA 打任何推理/探针/测试/Privacy 请求（100% 走 SIWC），OA 凭据**仅用于只读查询 5h/7d 额度、套餐类型与重置券**，且双方可独立绑定、重授权或一键切换。
- **具体改动与涉及文件**：
  1. **同账号双授权凭据模型、严格请求隔离与专用 OA 查额度通道（零 SQL 迁移）**：
     - [openai_siwc_dual_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_dual_z.go)（新增）：在同一 OpenAI OAuth 账号 `credentials` 中分离存储 OA（标准顶层键）与 SIWC（独立 `siwc_access_token`/`siwc_refresh_token`/`siwc_id_token`/`siwc_expires_at`/`siwc_client_id`/`siwc_device_id`/`siwc_scope`/`siwc_earliest_refresh_at`/`siwc_last_refresh`）；历史纯 SIWC 账号通过 `GetSIWC*()` 自动兼容，补绑 OA 时通过 `migrateLegacyPureSIWCInPlace` 无损迁移至 `siwc_*`；新增 `BuildSIWCDualCredentials` / `BuildSIWCDualCredentialsFromTokenInfo` / `BuildOADualCredentials`、`OpenAIOAQuotaTokenCacheKey`、`OpenAITokenProvider.GetOAAccessTokenForQuota` 与 `OpenAIOAuthService.RefreshOACredentialsForDualAccount`（写回 DB 前重读最新账号合并，防并发覆写）；
     - [account.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account.go)、[openai_siwc_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_z.go)、[openai_token_provider.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_token_provider.go)、[token_refresher.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/token_refresher.go)、[token_cache_key.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/token_cache_key.go)、[token_cache_invalidator.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/token_cache_invalidator.go)：`IsOpenAISIWC()` 时 `GetOpenAIAccessToken()`/`GetOpenAIRefreshToken()`/`GetOpenAIActiveExpiresAt()` 强制返回 SIWC 凭据；Token 缓存键三路隔离（`openai:account:<id>` / `:siwc` / `openai:account:oa:<id>`）并统一失效；`OpenAITokenRefresher.Refresh` 刷新双授权 SIWC 时仅更新 `siwc_*` 不碰 OA；
     - [openai_quota_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_quota_service.go)、[account_usage_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_usage_service.go)、[account_test_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_test_service.go)、[openai_codex_models_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_codex_models_service.go)：`OpenAIQuotaService.prepareUpstreamCall` 改调 `GetOAAccessTokenForQuota`，且 OA 查额度遇到 401 绝不把正在服务的 SIWC 账号置为 `error`；`AccountUsageService.getOpenAIUsage` 对 SIWC 账号只走只读 `/wham/usage`、显式短路 `probeOpenAICodexSnapshot`（杜绝 OA 发 `POST /codex/responses` 探针）；`testOpenAICompactProbe`、`isOfficialOpenAICodexAccount` 与 `EnsureOpenAIPrivacy` 均跳过 SIWC 账号；
     - [account_credentials_redact.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_credentials_redact.go)：将 `siwc_access_token`、`siwc_refresh_token`、`siwc_id_token` 加入 `SensitiveCredentialKeys`，确保前端与审计日志脱敏且 `MergePreservingSensitiveCreds` 完整保留；
     - [account_siwc_dual_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/account_siwc_dual_z.go)（新增）、[admin.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/server/routes/admin.go)、[account_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/account_handler.go)、[openai_oauth_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/openai_oauth_handler.go)、[types.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/dto/types.go)、[mappers.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/dto/mappers.go)：新增 `POST /api/v1/admin/accounts/:id/siwc-binding`（`bind_siwc` / `bind_oa` / `set_mode` / `unbind_siwc`）；手动刷新账号保留双授权并尽力刷新 OA 元数据；`dto.Account` 与 `dto.AccountListItem` 透出 `openai_auth_mode`、`has_openai_oa_auth`、`has_openai_siwc_auth` 及 `protection_global_enabled`。
  2. **自有面板（`/account-monitor/`）与 Vue 管理端双授权体验**：
     - [add-account.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/add-account.js)、[standalone.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/standalone.js)、[index.html](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/index.html)、[app.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/app.js)、[styles.css](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/styles.css)：支持「OpenAI OAuth（原生 Codex）」/「Sign in with ChatGPT（SIWC）」新建与重授权（重授权通过 `/siwc-binding` 保留双授权不互相覆盖）；单账号详情新增双授权卡片（显示 OA/SIWC 绑定状态、一键开启/关闭 SIWC 开关、`绑定 / 重授权 SIWC`、`绑定 / 重授权 OA（查额度）`）；账号表展示 `SIWC` + `OA额度` / `SIWC备用` 徽章；
     - [index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/types/index.ts)、[accounts.ts (api)](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/api/admin/accounts.ts)、[ReAuthAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/admin/account/ReAuthAccountModal.vue)、[AccountsView.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/AccountsView.vue)：Vue 重授权 OpenAI OAuth 时自动调用 `manageSIWCBinding` 保留双授权（不影响 Grok 等其他平台）；列表 `getOpenAIAuthMode` 优先读取 `openai_auth_mode` 以兼容 `lite=1`。
  3. **面板更名「账号检测」→「账号管理」**（保留 `/account-monitor/` 与 `/admin/account-monitor` 路由不变）：
     - [index.html](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/index.html)、[standalone.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/standalone.js)、[suppliers.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/suppliers.js)、[app.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/app.js)、[zh/common.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/common.ts)、[en/common.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/common.ts)、[zh/admin/accountMonitor.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/accountMonitor.ts)、[en/admin/accountMonitor.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/accountMonitor.ts)、[zh/admin/accounts.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/accounts.ts)、[router/index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/router/index.ts)。
  4. **测试与版本**：在 [openai_siwc_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_z_test.go) 新增 3 组双授权单测（凭据分离与历史纯 SIWC 自动迁移、专用 OA 查额度与零 Codex 探针、`Refresher` 隔离刷新与敏感字段脱敏保留）；更新 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 为 `0.2.32-z.23`。
- **验证方法与结果**（本机自动化单测、竞态检测、JS 语法检查、前端生产构建与嵌入式 Go 编译）：
  - `go test -v -tags=unit -count=1 ./internal/service -run "TestSIWC|TestOpenAIDualAuth|TestAuditLog|TestMergePreservingSensitive|TestIsSensitiveCredentialKey"`：**13/13 通过（`2.456s`）**；
  - `go test -race -tags=unit -count=1 ./internal/service -run "TestSIWC|TestOpenAIDualAuth|TestAudit|TestMergePreservingSensitive|TestIsSensitiveCredentialKey"`：**全部通过（`4.901s`，0 数据竞态）**；
  - `go test -tags=unit ./internal/handler/dto ./internal/builtinmonitor/... ./internal/managementmcp/...`：**全部通过**；
  - `go test -tags=unit ./cmd/server -run TestProvide`：**通过（`0.760s`）**；
  - `go vet ./...`：**通过（0 警告）**；
  - `node --check`（`standalone.js` / `add-account.js` / `app.js` / `suppliers.js`）：**全部通过**；
  - `pnpm run build`（含 `check:i18n` 3/3 + `vue-tsc -b` + `vite build`）：**通过（`35.46s`）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**通过**；
  - **未验证项（如实说明）**：尚未在真实浏览器中走完 `/account-monitor/` 双授权状态卡、一键开关 SIWC 与重授权流程的桌面/窄屏渲染检查，也尚未在线上用真实双授权 ChatGPT 账号实测 `/wham/usage` 查额度与 SIWC 并发推理隔离。
- **交付状态**：`main-z` 已提交 `0.2.32-z.23` 并打 annotated tag `v0.2.32-z.23` 推送至 `origin` 触发 GitHub Actions 发版。

---

## 2026-12-24 · `v0.2.32-z.22`（Z-09 增强：OpenAI OAuth 保号护栏全局总开关、四档全局预设、`Pro 500` 独立档位、Team 默认无上限与全账号含 API 实时观测）

- **需求**：针对用户两轮反馈——“Pro 一般 3-4 并发、Pro 500 一般 4-6 并发，活跃会话上限应高于并发，且面板里应能全局自定义并一键开关”以及“Team / Business 默认无上限，但包括 API Key 在内的每一个账号都要能实时看到并发、活跃会话与 RPM”——在 `sub2api-z` 后端、`/account-monitor/` 主控面板与原版 Vue 管理后台完整落地。
- **具体改动与涉及文件**：
  1. **后端全局配置、热加载、`Pro 500` 识别、Team 无上限与全账号观测**：
     - [openai_oauth_protection_global_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_global_z.go)（新增）：定义 `OpenAIOAuthProtectionGlobalConfig`（全局总开关 `enabled`、默认会话空闲窗口 `1-120m`、RPM 软水线比例 `50-95%`、速刷免限并发阈值 `0-1000` 及 `plus`/`team`/`pro`/`pro500` 四档预设，任意档位显式支持 `0` = 无上限），复用既有 `settings` 表（key `openai_oauth_protection_config`，零 SQL 迁移）并通过进程内 `atomic.Pointer` 无锁热读取；
     - [openai_oauth_protection_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z.go)：新增 `OpenAIOAuthProtectionSourceGlobalDisabled`（`global_disabled`）与 `GlobalEnabled` 字段；独立识别 `pro500`（兼容 `promax`/`pro_max`/`pro500`/`pro 500` 及账号名含 `pro`+`500`）；默认四档为 Plus `1/2/20`、Team/Business `0/0/0`（无上限）、Pro `4/5/40`、Pro 500 `6/8/60`；当全局 `enabled=false` 时所有账号立即放开（`MaxSessions=0`、`BaseRPM=0`、来源 `global_disabled`），保留原单账号/全局配置；`TryAcquireOpenAIOAuthRPMForSend` 与 `RegisterOpenAIOAuthSession` 对无上限 OAuth（Team/速刷/全局关闭）及 **OpenAI API Key** 账号统一做纯观测计数（永不拦截）；
     - [gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/gateway_handler.go) 与 [gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/gateway_scheduling.go)：通用/Anthropic 网关转发链同样对全账号（含 API Key 与未设上限账号）递增 RPM 并在 `checkAndRegisterSession` 轻量化 `TouchSession` 登记活跃会话观测；
     - [account_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/account_handler.go)、[setting_openai_protection_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/setting_openai_protection_z.go)（新增）、[admin.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/server/routes/admin.go)、[wire.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/wire.go)、[types.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/dto/types.go)、[mappers.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/dto/mappers.go)：启动自动加载全局配置；新增 `GET/PUT /api/v1/admin/settings/openai-oauth-protection`；`ListAccounts`（含 `lite=1`）与 `GetAccount` 对全页**所有账号（含 API Key 与无上限账号）**单次 Redis Pipeline 批量拉取并返回 `active_sessions` 与 `current_rpm`。
  2. **内置「账号检测」主控面板（`/account-monitor/`）**：
     - [index.html](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/index.html)、[styles.css](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/styles.css)、[standalone.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/standalone.js)、[plan-models.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/plan-models.js)、[app.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/app.js)：
       - 主表顶部状态栏新增「保号护栏：已开启/已关闭」状态 pill + 一键直拨开关，点击状态文字打开「全局保号护栏设置」弹窗（总开关、四档编辑支持 `0` = 无上限并实时预览软水线、公共参数、恢复默认/取消丢草稿/保存并完成）；
       - 主表**每一个账号（含 OAuth 限流 / Team 无上限 / 速刷 / 全局关 / 独立 OpenAI API Key）**均实时展示 `并发`、`会话` 与 `RPM`（无上限/API Key 账号以中性/浅蓝观测徽标实时显示当前活跃会话数与当前分钟 RPM，不再隐藏）；
       - 单账号与批量预设同步支持 `Pro 500` 与 `Team 无上限`，按钮与摘要实时读取持久化全局配置。
  3. **原版 Vue 管理后台与双语 i18n 同步**：
     - [index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/types/index.ts)、[settings.ts (api)](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/api/admin/settings.ts)、[SettingsView.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/SettingsView.vue)、[AccountCapacityCell.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/AccountCapacityCell.vue)、[EditAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/EditAccountModal.vue)、[BulkEditAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/BulkEditAccountModal.vue)、[zh/admin/accounts.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/accounts.ts)、[en/admin/accounts.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/accounts.ts)、[zh/admin/settings.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/settings.ts)、[en/admin/settings.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/settings.ts)：在「系统设置 → 网关」同步全局配置卡（四档支持 `0` = 无上限、Team 默认 `0/0/0`）；容量列对所有账号（含 API Key、Team 无上限、全局关闭）统一展示实时活跃会话与 RPM 观测徽章（`n/∞`），并同步 `Pro 500` 与 `护栏·全局关`。
  4. **测试与版本**：更新 [openai_oauth_protection_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z_test.go)、[AccountCapacityCell.openaiProtection.spec.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/__tests__/AccountCapacityCell.openaiProtection.spec.ts) 及 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION)（`0.2.32-z.22`）。
- **验证方法与结果**（本机自动化单测、竞态检测、JS 语法检查、i18n 校验、前端生产构建与后端嵌入式编译）：
  - `go test -v -race -tags=unit -count=1 ./internal/service -run "TestResolveOpenAIOAuthProtection|TestOpenAIOAuthProtection|TestOpenAIOAuthRPM|TestOpenAIOAuthSession|TestOpenAIOAuthScheduler|TestOpenAIOAuthLegacyScheduler|TestOpenAIOAuthPrefetch|TestOpenAIOAuthSticky|TestOpenAIOAuthGateway|TestOpenAIOAuthBridge|TestOpenAIOAuthPreviousResponse"`：**13/13 通过（`6.703s`，覆盖 Team 无上限默认值、全局开关切换与 API Key/无上限纯观测记录）**；
  - `go test -tags=unit ./internal/handler/dto ./internal/builtinmonitor/...`：**全部通过**；
  - `go test -tags=unit ./cmd/server -run TestProvide`：**通过（`0.820s`）**；
  - `go vet ./...`：**通过（0 警告）**；
  - `node --check`（`standalone.js` / `plan-models.js` / `app.js`）：**全部通过**；
  - `pnpm run check:i18n`：**3/3 通过**；
  - `pnpm exec vitest run src/components/account/__tests__/AccountCapacityCell.openaiProtection.spec.ts`：**5/5 通过（含 API Key 实时观测 `4/∞`、`19/∞` 与全局关闭实时观测断言）**；
  - `pnpm run build`（含 `check:i18n` + `vue-tsc -b` + `vite build`）：**通过（`40.75s`）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**通过**；
  - **未验证项（如实说明）**：尚未在真实浏览器中打开 `/account-monitor/` 与原版「系统设置 → 网关」核验桌面/窄屏渲染与弹窗保存重开，也尚未在实际部署环境验证 PostgreSQL `settings` 落库重启恢复及真实流量下 API Key 会话/RPM 计数曲线。
- **已知限制**：
  - 原版 Vue 单账号编辑弹窗 (`EditAccountModal.vue`) 的快捷按钮与预设预览使用更新后的四档默认值；实际后端执行与 `/account-monitor/` 面板均实时跟随持久化全局配置。
- **交付状态**：`main-z` 已提交 `0.2.32-z.22` 并打 annotated tag `v0.2.32-z.22` 推送至 `origin` 触发 GitHub Actions 发版。

---

## 2026-12-24 · `v0.2.32-z.21`（Z-11 缝合最强版 OpenAI Sign in with ChatGPT / SIWC 集成）

- **需求**：基于前期四方 SIWC 源码深度对比结论，在 `sub2api-z` 中以最小侵入方式落地「缝合最强版」OpenAI SIWC 集成——取 `sub2api-no2api` 的零新表 `auth_mode=siwc` 与原生 WS 骨架、吸收 `sub2api-ranxi2001` 的 JWKS 验签/原子会话消费/完整字段与工具清洗/白名单出站头/403 资格终态隔离，并补齐 `open-webui-chatgpt-siwc` 的 WS `previous_response_id` 缓存续链、内部 WS 事件剥离、`earliest_refresh_at` 节流与非流式 WS `output_item.done` 兜底恢复。
- **具体改动与涉及文件**：
  1. **协议层、JWKS 验签与 OAuth 客户端**：
     - [siwc_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/pkg/openai/siwc_z.go)（新增）与 [oauth.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/pkg/openai/oauth.go)：新增 SIWC 协议常量、`BuildSIWCAuthorizationURL`（支持首次 `dynamic_agent_client` 注册与重授权复用 `client_id`/`id_token_hint`）、`VerifySIWCIDToken`（RS256/PS256/ES256 JWKS 验签 + `iss`/`aud`/`exp`/`sub`/`nonce` 校验）、`IDTokenClaims.UnmarshalJSON`（兼容 OIDC `aud` string/array）、`ValidateSIWCTokenResponse`、`ParseSIWCEarliestRefreshAt` 及 `SessionStore.Take` 原子一次性消费；
     - [openai_siwc_oauth_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/openai_siwc_oauth_z.go)（新增）与 [openai_oauth_service.go (repo)](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/openai_oauth_service.go)：新增 `ExchangeSIWCCode` / `RefreshSIWCToken`（使用普通非 Codex HTTP 客户端，先通过同一代理拉取 OpenAI JWKS 再消费一次性授权码/Rotating RT，避免网络抖动白烧 RT）。
  2. **账号模型、OAuth 服务与刷新生命周期**：
     - [openai_siwc_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_z.go)（新增）、[account.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account.go)、[openai_codex_tls_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_codex_tls_z.go)、[openai_oauth_service.go (service)](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_service.go)、[token_refresher.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/token_refresher.go)、[openai_token_provider.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_token_provider.go)、[openai_oauth_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/openai_oauth_handler.go)：零新表复用 `credentials.auth_mode=siwc`；`UsesOpenAICodexProtocol` 与 `isCodexOAuthAccount` 排除 SIWC（自动绕过 Codex TLS/伪装头/合成/压缩/`accounts/check`），同时保留 OAuth 调度、并发、保号铁闸与跨号 `encrypted_content` 净化；管理端 `/admin/openai/{generate-auth-url,exchange-code,create-from-oauth}` 支持 `flow=siwc`、重授权 `account_id` 复用与完整回调 URL 解析；刷新路径尊重 `earliest_refresh_at` 并固定 `siwc_subject`。
  3. **网关 HTTP/SSE、WebSocket、403 终态隔离与连接测试/探针**：
     - [openai_siwc_gateway_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_gateway_z.go)（新增）、[openai_plugin_transport.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_plugin_transport.go)、[openai_gateway_forward.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_forward.go)、[openai_gateway_passthrough.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_passthrough.go)、[openai_gateway_chat_completions.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_chat_completions.go)、[openai_gateway_messages.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_messages.go)、[openai_ws_forwarder_payload.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_forwarder_payload.go)、[openai_ws_forwarder_v2.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_forwarder_v2.go)、[openai_ws_forwarder_ingress.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_forwarder_ingress.go)、[account_test_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_test_service.go)、[builtin_account_monitor_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/builtin_account_monitor_service_z.go)：直连 `https://api.openai.com/v1/responses` 与 `wss://api.openai.com/v1/responses`（拒绝 `/responses/compact`）；完整 19 字段清洗、`system→developer`、`configuration_update`/`reasoning_effort` 提升、工具归组 `namespace: "functions"`、白名单重建 HTTP/WS 出站头；WS 保留同连接 `previous_response_id` 吃缓存并强制 `store=false`、剔除 `stream`/`stream_id`、过滤 `response.metadata`/`codex.response.metadata`/`responsesapi.websocket_timing`、非流式 WS 用 `output_item.done` 兜底恢复空 `output`；结构化识别 `subscription_sharing_user_not_eligible` 终态拒登不切号不扣分。
  4. **前端创建/重授权弹窗、徽章与双语 i18n**：
     - [useAccountOAuth.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/composables/useAccountOAuth.ts)、[accounts.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/api/admin/accounts.ts)、[useOpenAIOAuth.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/composables/useOpenAIOAuth.ts)、[OAuthAuthorizationFlow.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/OAuthAuthorizationFlow.vue)、[CreateAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/CreateAccountModal.vue)、[ReAuthAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/admin/account/ReAuthAccountModal.vue)、[PlatformTypeBadge.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/common/PlatformTypeBadge.vue)、[zh/admin/accounts.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/accounts.ts)、[en/admin/accounts.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/accounts.ts)：新增「Sign in with ChatGPT (SIWC)」授权方式（保留完整回调 URL 不断链、实时校验 `code+state+client_id` 提示、重授权 SIWC 账号自动默认选中 SIWC 选项）、账号表 `SIWC` 徽章及完整中英双语文案与错误码翻译。
  5. **测试与版本文档**：新增 [siwc_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/pkg/openai/siwc_z_test.go)、[openai_siwc_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_siwc_z_test.go)、[useOpenAIOAuth.siwc.spec.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/composables/__tests__/useOpenAIOAuth.siwc.spec.ts)；更新 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 为 `0.2.32-z.21` 并同步 [PROJECT.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/PROJECT.md) 与 [TASKS.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/TASKS.md)。
- **验证方法与结果**（本机自动化单测、竞态检测、静态检查、前端构建与嵌入式编译）：
  - `go test -v -race -tags=unit -count=1 ./internal/pkg/openai -run "SIWC"`：**3/3 通过（`2.935s`）**；
  - `go test -v -race -tags=unit -count=1 ./internal/service -run "SIWC"`：**4/4 通过（`5.357s`）**；
  - `go test -tags=unit ./cmd/server -run TestProvide`：**通过（`0.823s`）**；
  - `go vet ./...`：**通过（0 警告）**；
  - `pnpm run check:i18n`：**3/3 通过**；
  - `pnpm exec vitest run src/composables/__tests__/useOpenAIOAuth.siwc.spec.ts src/composables/__tests__/useOpenAIOAuth.spec.ts src/components/common/__tests__/PlatformTypeBadge.grok.spec.ts`：**3 文件 / 12 用例全部通过**；
  - `pnpm run build`（含 `vue-tsc -b` + `vite build` 输出至 `backend/internal/web/dist`）：**通过（`55.31s`）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**通过**；
  - **未验证项（如实说明）**：尚未在真实浏览器中打开新建/重授权弹窗检查桌面与窄屏视觉渲染，也尚未使用真实具备 SIWC 资格的 ChatGPT 账号完成线上 OAuth 登录、HTTP/SSE 与 WebSocket 实机推理验证（待发版部署后实测）。
- **已知限制**：
  - 当前未实现无状态 HTTP → WS 自动指纹差分续链（客户端原生走 WS 或 `ctx_pool` 带 `previous_response_id` 时直接走同连接 WS 续链吃缓存；HTTP 客户端保持标准无状态清洗）；
  - SIWC 资格受 OpenAI 账号套餐、Workspace 策略与出口 IP 约束，返回 `subscription_sharing_user_not_eligible`（403）为服务端策略终态拒登，网关仅中性拦截不自动绕过。
- **版本与交付物**：`main-z` 已提交 `0.2.32-z.21` 并打 annotated tag `v0.2.32-z.21` 推送至 `origin` 触发 GitHub Actions 发版。

---

## 2026-12-24 · 拉取 `CLIProxyAPI`（CPA `v8.1.37`）并源码对比换号对话标识处理策略

- **问题与需求**：拉取 `router-for-me/CLIProxyAPI` 最新代码至参考目录，核查 CPA 最新版在换号（跨账号 failover）时是否会清理对话标识，并与 `sub2api-z`（`v0.2.32-z.19`）当前处理机制逐项对比。
- **操作与核查范围**（纯只读拉取与源码核查）：
  - 浅克隆（`--depth=50`）`https://github.com/router-for-me/CLIProxyAPI.git` 至 [refs/CLIProxyAPI](file:///Users/zlux/subPlugin/refs/CLIProxyAPI)（HEAD `8dbe34f` / `v8.1.37`，2026-12-23）；
  - 核查 CPA 调度与各 Executor：`sdk/cliproxy/auth/{selector,conductor_execution,conductor_home_execution,home_session_alias,conductor_claude_thread}.go`、`internal/runtime/executor/{antigravity_executor,antigravity_executor_request,claude_executor_cloaking,claude_executor_request,codex_executor_execute,codex_executor_request,codex_websockets_execute,codex_websockets_request,openai_responses_signature}.go`、`internal/runtime/executor/helps/{antigravity_agent_envelope,antigravity_signature_scrub,claude_credential_identity,derived_session}.go`、`sdk/api/handlers/openai/openai_responses_websocket.go`；
  - 核查 `sub2api-z` 对应实现：`backend/internal/service/{openai_codex_account_identity,openai_codex_fingerprint,openai_codex_turn_state,openai_ws_state_store,openai_oauth_protection_z,openai_gateway_forward,openai_gateway_passthrough,identity_service,gateway_upstream_request,antigravity_gateway_gemini}.go`、`backend/internal/handler/openai_gateway_handler.go`、`backend/internal/pkg/antigravity/request_transformer.go`。
- **核心核查结论**：
  1. **CPA `v8.1.37` 并非全平台统一清理，而是按上游分三套策略**：
     - **Antigravity（唯一消费 `CrossAccountFailoverMetadataKey` 的 Executor）**：换号时按 `authID` 重哈希 `request.sessionId`、重映射 Agent `cascade_id`/`trajectory_id`/`prompt_id`、轮换非 Agent `requestId`/`labels.request_id`，并主动清洗跨号 `thoughtSignature`；
     - **Claude**：非原生/伪装流量通过 `ClaudeAgentSessionUUIDForRequestWithCredential`（与 `de9cd27` 新增的 `deriveClaudeDeterministicPromptID`）按「凭据 + 会话」重派生 `session_id` 与 `cc_prompt_id`/`X-Claude-Code-Prompt-Id`，换号自然变化；原生 Claude Code 保留 `session_id` 仅重写 `device_id`/`account_uuid`；Claude Thread 强锁原号不可用即返 `404 thread_not_found`；
     - **Codex / OpenAI**：**未**消费 `CrossAccountFailoverMetadataKey`，`prompt_cache_key` / `Session-Id` / `Conversation_id` 不带账号维度，`X-Codex-Turn-State` / `X-Codex-Window-Id` / `Thread-Id` 原样透传，同属 GPT/Codex 换号也不预剥离 `encrypted_content`（仅 HTTP 路径及 WS 失配时删除 `previous_response_id`）。
  2. **`sub2api-z` 当前处理**：
     - **OpenAI / Codex（显著严于 CPA）**：默认 `codex_fingerprint_mode=full` + 账号命名空间对 `session-id`/`thread-id`/`x-codex-window-id`/`turn_id`/`prompt_cache_key`/`client_metadata` 等全量按「目标账号 + API Key」确定性重派生（换号即换全新自洽身份）；出站 3 处挂齐 `guardOpenAICodexTurnStateEcho`/`Payload` 按溯源表精准剥离旧号 `x-codex-turn-state` 且 WS `stateStore` 按 `accountID` 隔离；HTTP/WS 跨号发包前主动调用 `StripOpenAIEncryptedReasoningForCrossAccount` 净化旧号密文；
     - **Claude**：通过 `RewriteUserIDWithMasking` 按 `SHA256(accountID::sessionUUID)`（或 15m 账号随机伪装 ID）重写 `metadata.user_id` 并同步覆盖 `X-Claude-Code-Session-Id`；
     - **Antigravity（弱于 CPA）**：`SessionID` 未混入 `accountID`，无换号轮换 `requestId`/`cascade_id`，`thoughtSignature` 为上游报 400 后被动清理重试。
- **改动**：仅新增只读参考仓 `refs/CLIProxyAPI` 并登记本条调研日志；未修改任何自研业务代码、版本或构建产物。
- **验证方法与结果**：纯源码静态核查，未执行编译或运行时测试。
- **状态**：已完成拉取与对比交付。

---

## 2026-12-24 · `v0.2.32-z.20` 发版：Z-10「成本与产出」月度台账与数据总览（含调度 3 处边界收口）

- **需求**：在 `sub2api-z` 管理后台左侧新增独立「成本与产出」页面（`/admin/cost-yield`），支持顶部切换「全部汇总 / 指定账号 / 指定 API Key」，按自然月展示 1 号至月底每天的 Token 总数与标准金额（USD），支持记录一级总账（如一次性运营拨款）与可选二级拆分明细（未拆分余量自动默认归入「账号」，可随时拆出代理 IP / 服务器 / 外部渠道 / 其他并填写备注），同步记录人民币（CNY）与美刀（USD）且支持设置全局默认汇率，并自动联动核算折算成本（每产 $1 标准额度花费多少元与进货倍率），先本地启动带模拟数据展示供确认。
- **具体改动与涉及文件**：
  1. **数据库独立迁移（零改动官方表）**：
     - [259_cost_yield_ledger.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/259_cost_yield_ledger.sql) 与 [cost_yield_migration_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/cost_yield_migration_test.go)：新增 `cost_yield_settings`（全局默认汇率 `default_usd_to_cny`）、`cost_ledger_entries`（一级总账，同时存 `amount_cny` / `amount_usd` / `exchange_rate` / `default_category` / 可选 `scope_type`+`scope_id`）及 `cost_ledger_items`（二级拆分明细，外键级联删除，支持单条绑定账号或 API Key）。
  2. **后端仓储、服务、处理器与路由注入**：
     - [cost_yield_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/cost_yield_service_z.go) 与 [cost_yield_service_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/cost_yield_service_z_test.go)：实现自然月 1..N 日完整补零序列、双币种自动折算、未拆分余量自动归入默认分类（默认 `account`）、拆分超额拦截、范围联动成本归集与 `CNY/$1` 折算成本及进货倍率计算；
     - [cost_yield_repo_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/cost_yield_repo_z.go)：实现 PostgreSQL 事务 CRUD、`usage_logs` 按 `Asia/Shanghai` 自然日聚合（并在账号/全盘历史月份自动融合 `account_lifecycle_daily_stats` 归档数据），以及账号（含已归档）与 API Key 检索；
     - [cost_yield_handler_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/cost_yield_handler_z.go) 与 [cost_yield_handler_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/cost_yield_handler_z_test.go)：提供 `GET /overview`、`GET /targets`、`PUT /settings`、`POST /entries`、`PUT /entries/:id`、`DELETE /entries/:id`；
     - 挂载点：[repository/wire.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/wire.go)、[service/wire.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/wire.go)、[handler/handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/handler.go)、[handler/wire.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/wire.go)、[cmd/server/wire_gen.go](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/wire_gen.go)、[routes/admin.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/server/routes/admin.go)。
  3. **前端页面、弹窗、路由、侧边栏与中英双语 i18n**：
     - [costYield.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/api/admin/costYield.ts)、[CostLedgerEntryModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/admin/costYield/CostLedgerEntryModal.vue)、[CostYieldView.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/CostYieldView.vue) 及 [CostYieldView.spec.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/__tests__/CostYieldView.spec.ts)：完整实现顶部范围切换 + 搜索下拉 + 自然月切换 + 默认汇率设置弹窗 + 4 项 KPI 卡片 + Chart.js 双轴每日趋势图（双轴/USD/Token 切换）+ 一二级成本台账（占比色条、显式绿色「未拆分余量 · 默认归入账号」行、编辑/拆分弹窗与带影响提示的删除确认）+ 1..N 每日明细表（含仅看有产出天与 CSV 导出）；
     - 挂载与双语：[api/admin/index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/api/admin/index.ts)、[router/index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/router/index.ts)、[AppSidebar.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/layout/AppSidebar.vue)、[zh/admin/costYield.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/costYield.ts)、[en/admin/costYield.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/costYield.ts)、[zh/admin/index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/index.ts)、[en/admin/index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/index.ts)、[zh/common.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/common.ts)、[en/common.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/common.ts)。
  4. **本地单端口模拟预览服务**：
     - [cmd/cost-yield-preview/main.go](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/cost-yield-preview/main.go)：直接复用生产版 `CostYieldService` + `CostYieldHandler`，内置近 3 个月 6 个账号与 5 把 API Key 的模拟每日产出与示例一二级台账数据，单端口（`http://127.0.0.1:18080/preview`）同时托管已构建前端与 API。
- **验证方法与结果**（本机自动化单测、静态检查、完整构建与浏览器交互实测）：
  - 后端：`go test -v -tags=unit ./migrations -run TestCostYield`、`go test -v -race -tags=unit ./internal/service -run TestCostYield`、`go test -v -race -tags=unit ./internal/handler/admin -run TestCostYield`、`go vet ./internal/service/... ./internal/repository/... ./internal/handler/... ./cmd/server/...`、`go build -tags embed -o /dev/null ./cmd/server` **全部通过**；
  - 前端：`pnpm run check:i18n`（3/3）、`vue-tsc -b`、`pnpm run build`、`pnpm vitest run src/views/admin/__tests__/CostYieldView.spec.ts` **全部通过**；
  - 浏览器实测（单端口预览 `http://127.0.0.1:18080/preview`）：实测桌面端（`1440×900`）、平板（`768×1024`）与手机窄屏（`390×844`），走通「全部汇总 → 指定账号（`pro-us-01`）→ 指定 API Key（`生产主站 Key`）→ 新建一级+二级拆分记录保存 → 核对 KPI 与余量自动归账号 → 删除确认还原 → 默认汇率弹窗取消」全流程；并根据初轮实测修复了 390px 窄屏台账卡片标题换行挤压、~1280px 顶栏副标题过长以及预览壳层杂项 404 日志问题，已重编前端与预览服务。
- **2026-12-24 交互调整（顶部分拆「成本录入」与「Token 产出」双标签）**：
  - 按用户预览反馈，将 [CostYieldView.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/CostYieldView.vue) 顶部拆分为两个独立主标签：
    1. **「成本录入」**：顶部展示当月总投入成本、账号成本（含未拆分）、非账号拆分（IP/服务器等）与全盘进货倍率 4 张成本卡，下方专注展示一二级成本台账与分类占比色条；
    2. **「Token 产出」**：在标签内顶部放置「全部汇总 / 指定账号 / 指定 API Key」切换与搜索下拉，下方展示月度 Token/标准金额/联动成本/折算倍率 4 卡、每日双轴趋势图与 1..N 每日明细表（支持导出 CSV）；
  - 同步更新双语 [zh/admin/costYield.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/costYield.ts)、[en/admin/costYield.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/costYield.ts) 与单测 [CostYieldView.spec.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/__tests__/CostYieldView.spec.ts)；
  - **本次验证**：`pnpm run check:i18n`、`vue-tsc -b`、`pnpm run build` 与 `CostYieldView.spec.ts` 全部通过；本轮浏览器二次自动巡检因内置浏览器子代理返回地域前置条件错误未能完成，已由本地单端口服务 `http://127.0.0.1:18080/admin/cost-yield` 实时托管最新构建产物待用户直接刷新查看。
- **2026-12-24 交互二轮调整（「指定用户」替换「指定账号」+ 自定义日期筛选 + 汇率归位「成本录入」）**：
  - 按用户截图反馈完成 3 项调整：① `Token 产出` 范围筛选与成本录入弹窗绑定对象改为「全部汇总 / **指定用户（`user_id`）** / 指定 API Key」，后端 `cost_yield_service_z.go`、`cost_yield_repo_z.go`、`cost_yield_handler_z.go` 与预览服务同步补齐 `users` 表检索、`usage_logs.user_id` 聚合与用户模拟数据；② 顶部日期筛选新增「按月 / **自定义日期**」切换，后端 `GET /overview` 支持 `start_date` + `end_date`（最长 366 天，自动按 `entry_date` 过滤区间成本并补齐逐日序列，图表自定义区间 X 轴改显 `MM-DD`）；③ 「默认汇率 `1 USD = ¥7.25`」按钮仅在「成本录入」标签内显示，「Token 产出」标签不再重复透出。
  - **本次验证**：`go test -v -race -tags=unit ./internal/service -run TestCostYield`（含自定义日期区间用例）、`go test -v -race -tags=unit ./internal/handler/admin -run TestCostYield`、`go vet`、`go build -tags embed ./cmd/server`、`pnpm run check:i18n`、`vue-tsc -b`、`pnpm run build` 与 `CostYieldView.spec.ts` 全部通过；已重启本地预览服务 `http://127.0.0.1:18080`。
- **2026-12-24 交互三轮精简（产出页去记账入口 + 二级台账默认收起点击展开）**：
  - 按用户截图反馈进一步精简页面：① 「Token 产出」页彻底移除「为当前对象记一笔」等记账入口及每日明细表中的「当日入账成本」列，KPI 聚焦「Token 总数 / 标准金额(USD) / Token 结构拆分 / 折算参考」；② 「成本录入」页的成本台账改为紧凑一行式一级列表，去掉卡片内重复的「记录成本」按钮与「全盘」冗余标签，无二级拆分的条目不再渲染重复的绿色余量行，有二级拆分的条目**默认收起**，点击行或 `N 项拆分` 箭头后才展开二级明细与剩余归属行。
  - **本次验证**：`pnpm run check:i18n`、`vue-tsc -b`、`pnpm run build` 与 `CostYieldView.spec.ts`（新增默认折叠与点击展开断言 + 产出页无记账按钮断言）全部通过。
- **2026-12-24 交互四轮精简（成本录入弹窗移除「归属范围 / 绑定对象」）**：
  - 按用户截图反馈，移除 [CostLedgerEntryModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/admin/costYield/CostLedgerEntryModal.vue) 一级总账的「归属范围（可选联动）」下拉与二级拆分的「绑定对象」列，二级拆分收紧为单行录入（分类 / 明细说明 / 币种与金额 / 备注 / 移除），成本记录统一记为全局运营成本；同步清理预览默认种子数据的单对象绑定示例。
- **2026-12-24 新增顶部首位「数据总览」标签（按周/按月/自定义/累计全部 + 美元/人民币切换 + 产出收益预估）**：
  - 后端（[259_cost_yield_ledger.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/259_cost_yield_ledger.sql)、[cost_yield_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/cost_yield_service_z.go)、[cost_yield_repo_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/cost_yield_repo_z.go)、[cost_yield_handler_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/cost_yield_handler_z.go)）：`cost_yield_settings` 补齐 `default_discount_zhe`（默认 `3.00` 折 = `30%`，`PUT /settings` 支持局部更新汇率或折扣）；`GET /overview` 新增 `all_time=true` 全历史累计模式、全历史累计账目数与成本、每百万 Token 美元/人民币成本、`queried_at` 与 `latest_data_at`。
  - 前端（新增 [CostYieldOverviewPanel.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/admin/costYield/CostYieldOverviewPanel.vue)，挂载为 [CostYieldView.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/CostYieldView.vue) 顶部首位「数据总览」标签）：支持「按周 / 按月 / 自定义日期 / 累计全部」周期切换、「美元 \$ / 人民币 ¥」口径切换、6 张 3×2 核心产出成本卡（高亮「每 \$1 标准产出成本」）、Token 拆分与查询时间戳注脚、「产出收益预估」折扣输入与持久化保存（实时计算预估收入 / 同期净成本 / 预估利润 / 预估 ROI）及总表/计算结果 CSV 导出；同步调优预览模拟用量量级使单价与 ROI 贴近线上实景。
  - **本次验证**：`go test -tags=unit ./migrations -run TestCostYield`、`go test -race -tags=unit ./internal/service -run TestCostYield`（含 `all_time=true` 与折扣保存用例）、`go test -race -tags=unit ./internal/handler/admin -run TestCostYield`、`go vet`、`go build -tags embed ./cmd/server`、`pnpm run check:i18n`、`vue-tsc -b`、`pnpm run build` 与 `CostYieldView.spec.ts` 全部通过；已重启本地预览服务 `http://127.0.0.1:18080`。
- **已知限制 / 未验证项**：
  - 本次本地交叉编译产物为 [sub2api_0.2.32-z.20_linux_amd64](file:///Users/zlux/subPlugin/sub2api-z/dist/sub2api_0.2.32-z.20_linux_amd64)（`131M`，SHA-256：`4c7df5b4110e36b5eb9f89f9bb896f0d86f4c60d3f8e291a7db0d1fed654d166`），线上正式 Release 包同步由 GitHub Actions `v0.2.32-z.20` 标签自动构建发布；
  - 预览阶段基于内存模拟仓储完成交互与计算验证，尚未在真实 PostgreSQL 实例执行 `259_cost_yield_ledger.sql` 迁移与生产 `usage_logs` 实查，待升级至线上后验收。
- **版本与交付状态**：`backend/cmd/server/VERSION` 已更新为 `0.2.32-z.20`，在 `main-z` 提交并打 annotated tag `v0.2.32-z.20` 推送至 `origin` 触发 GitHub Release 构建。

---

## 2026-12-24 · 咨询：输出 `public` 模式下 5 张核心表完整数据字典

- **用户需求**：整理 `sub2api` 数据库 `public` 模式下 `usage_logs`、`account_lifecycle_daily_stats`、`account_lifecycle_events`、`account_lifecycle_profiles`、`account_monitor_account_state` 五张表的完整字段解析数据字典。
- **核查范围**（纯只读代码与迁移核查）：
  - SQL 迁移：`backend/migrations/001_init.sql` 至 `250_openai_cache_write_ttl.sql`（逐条核对 `usage_logs` 全部 `ADD/DROP COLUMN`、`CHECK` 约束与索引）、[255_account_lifecycle.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/255_account_lifecycle.sql)、[256_account_monitor.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/256_account_monitor.sql)；
  - Schema 与业务源码：[usage_log.go](file:///Users/zlux/subPlugin/sub2api-z/backend/ent/schema/usage_log.go)、[usage_log.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/usage_log.go)、[usage_log_repo_insert.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/usage_log_repo_insert.go)、[account_lifecycle_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_service_z.go)、[account_lifecycle_repo_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/account_lifecycle_repo_z.go)、[account_monitor_types_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_monitor_types_z.go)、[account_monitor_repo_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/account_monitor_repo_z.go)、[account_monitor_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_monitor_service_z.go)、[builtin_account_monitor_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/builtin_account_monitor_service_z.go)。
- **改动**：仅生成本次会话数据字典交付文档并记录本条咨询日志，未改动任何业务代码、数据库迁移、版本号或构建产物。
- **验证方法与结果**：使用脚本交叉比对全部 258 个迁移文件与 `usageLogInsertArgTypes`（确认 `usage_logs` 有效列 65 列 + 3 个已删历史列，`account_lifecycle_profiles` 25 列、`account_lifecycle_daily_stats` 24 列、`account_lifecycle_events` 10 列、`account_monitor_account_state` 20 列）；未连接线上 PostgreSQL 实例做实库 `\d+` 核对。
- **状态**：已完成交付。

---

## 2026-12-24 · `v0.2.32-z.19` 调度深度体检 3 处边界遗漏修复（RPM 429 统一收口、`previous_response_id` 100% RPM 前置跳过、Legacy Layer 3 溢出兜底）

- **需求**：按本轮多方调度对比体检结果，在推送 `v0.2.32-z.19` 前修复 3 处边界遗漏（非 Responses 路径撞 100% RPM 误报 502、`previous_response_id` 归属层漏拦 100% RPM、Legacy Layer 3 兜底未回退 `softSpillover`）。
- **具体改动与涉及文件**：
  1. **非 Responses 路径与 WS-HTTP Bridge 严格 RPM 统一转 429，`/v1/messages` 补齐会话/RPM 登记，WS 严格续链防误报 `previous_response_not_found`**：
     - [openai_upstream_transport_error.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_upstream_transport_error.go)：`handleOpenAIUpstreamTransportError` 顶部优先识别 `errors.Is(err, ErrOpenAIOAuthRPMExhausted)` 返回 `NewOpenAIOAuthRPMFailoverError()`（429 可切号），不再误报 `502` 或记录 `OpsUpstreamErrorEvent` / 触发传输冷却；
     - [openai_ws_http_bridge.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_http_bridge.go)：`ErrOpenAIOAuthRPMExhausted` 在 `turn == 1` 返回 429 failover，在 `turn > 1` 写出 `429` 客户端错误事件并以 `1013`（`StatusTryAgainLater`）引导重连（取代原 `502`）；
     - [openai_gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/openai_gateway_handler.go)：`/v1/messages` 入口补齐 `RegisterOpenAIOAuthSession`、`TryAcquireOpenAIOAuthRPMForSend`、`WithOpenAIOAuthRPMReservation` 及写首字节前失败自动 `UnregisterOpenAIOAuthSession`；WS Ingress 命中会话/RPM 限流时增加 `!strictPreviousResponseAffinity` 守卫，防止严格 `previous_response_id` 续链重入循环误报 `1008 previous_response_not_found`。
  2. **`previous_response_id` 归属层前置跳过 100% 严格 RPM 硬顶**：
     - [openai_ws_forwarder_support.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_forwarder_support.go)：在公共解析函数 `resolveAccountByPreviousResponseIDForCapability`（同时覆盖高级调度、Legacy 调度与粘性加权）中新增 `!s.isOpenAIOAuthRPMHardAllowed(ctx, account)` 瞬态跳过，不删除 `previous_response_id` 绑定，待下一分钟窗口恢复后可继续复用。
  3. **Legacy Layer 3 排队兜底回退 `softSpillover`**：
     - [openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go)：抽离 `tryBuildLayer3WaitPlan`，当清爽池 `candidates` 在 Layer 3 经 DB 复检全部失效时，自动回退到 `softSpillover` 构建排队等待计划。
  4. **新增回归单元测试**：
     - [openai_oauth_protection_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z_test.go)：新增 `TestOpenAIOAuthRPMExhausted_TransportErrorReturns429FailoverWithoutOpsError`、`TestOpenAIOAuthRPMHardLimit_PreviousResponseLayerSkipsWithoutDeletingBinding`、`TestOpenAIOAuthLegacyScheduler_Layer3FallsBackToSoftSpilloverWhenCleanPoolInvalidated`、`TestOpenAIOAuthRPMExhausted_WSHTTPBridgeReturns429And1013InsteadOf502`。
- **验证方法与结果**（本机自动化测试、竞态检测、静态检查与嵌入编译）：
  - `go test -v -race -tags=unit -count=1 ./internal/service -run "TestResolveOpenAIOAuthProtection|TestOpenAIOAuthRPM|TestOpenAIOAuthSession|TestOpenAIOAuthScheduler|TestOpenAIOAuthLegacyScheduler|TestOpenAIOAuthSticky|TestIsCodexSubagent|TestStripOpenAIEncrypted|TestOpenAICodexTurnStateSeed|TestOpenAIWSStateStore|TestOpenAIWSHTTPBridgeGrok429PersistsRateLimit"`：**全部通过（`7.308s`）**；
  - `go test -race -tags=unit -count=1 ./internal/handler -run "TestClassifySelectionFailureError|TestAcquireAccountSlotForWSWithWait"`：**全部通过（`3.135s`）**；
  - `go vet ./...`：**通过（0 警告）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**编译通过**；
  - **未验证项**：依赖本机回环监听端口的既有 `httptest.Server` 测试（如 `TestOpenAIOAuthService_ValidateCodexPersonalAccessToken`、端到端 WS Bridge socket 用例）因沙盒禁止连接 `127.0.0.1` 未运行；亦未在真实 Redis/PostgreSQL 实机压测。
- **状态**：已修复并随本地 `v0.2.32-z.19` 工作区通过后端全量编译与单测，待提交并推送发版。

---

## 2026-12-24 · 源码级深度对比：`sub2api-no2api` / `open-webui-chatgpt-siwc` / `sub2api-ranxi2001` / `sub2api-zuchengchen` 四方 SIWC 模块

- **问题与需求**：将 `lutzkind/open-webui-chatgpt-siwc` 与 `DR-lin-eng/sub2api-no2api` 拉取到本地统一参考目录 `refs/`，评估根目录现有参考仓归拢可行性，并对四方 SIWC 实现做源码级深度对比。
- **操作与核查范围**：
  - 浅克隆外部仓至工作区 [refs/open-webui-chatgpt-siwc](file:///Users/zlux/subPlugin/refs/open-webui-chatgpt-siwc) 与 [refs/sub2api-no2api](file:///Users/zlux/subPlugin/refs/sub2api-no2api)；
  - 扫描 `sub2api-z`、`audit-gateway`、`sub2api/plugins/account-monitor` 确认对根目录 7 个外部参考仓（`sub2api-ranxi2001`、`sub2api-zuchengchen`、`codex`、`codex-proxy-rs`、`rust-g`、`vm2`、`vm2api`）无代码或构建硬编码依赖，可安全归拢进 `refs/`（待用户确认后执行移动）；
  - 源码通读对比：`refs/sub2api-no2api`（`shared/openai/{oauth,siwc}.go`、`domain/openai_siwc.go`、`repository/openai_siwc.go`、`upstream/openai/openai_siwc.go`、`gateway/openai_siwc_{gateway,probe}.go`、`openai_ws_forwarder_payload.go`、`openai_quota_siwc_test.go`）、`refs/open-webui-chatgpt-siwc`（`app/{main,ws_transport,continuation,caching,store,connect}.py`、`tools/oauth_flow.mjs`）、`sub2api-ranxi2001`（`pkg/openai/siwc.go`、`service/openai_siwc*.go`、`repository/openai_siwc_oauth.go`）及 `sub2api-zuchengchen`（`internal/siwc/*`、`openai_siwc_gateway_credentials.go`）。
- **核心发现**：
  - `sub2api-no2api` 账号模型最轻（`credentials.auth_mode=siwc` 零新表）且原生支持 `wss://api.openai.com/v1/responses` 与 WHAM 额度查询，但缺少 JWKS 验签、兑换前原子消费 session、完整请求体字段清洗与 `subscription_sharing_user_not_eligible` 专判；
  - `open-webui-chatgpt-siwc` 协议实战细节最深：实测指出 SIWC 仅同连接 WS 续链命中 `cached_tokens`（HTTP 不命中）、WS 拒绝 `stream_id`、需过滤 `response.metadata`/`codex.response.metadata`/`responsesapi.websocket_timing` 内部事件、需从 `response.output_item.done` 兜底恢复偶发空的 `response.completed.output`，并尊重 `earliest_refresh_at`；
  - `sub2api-ranxi2001` / `zuchengchen` 在多实例安全与隔离上最严谨（JWKS 验签、先消费一次性加密会话、进程锁 + Redis 租约 + SQL CAS、白名单重构 Header、工具 namespace 分组、`subscription_sharing_user_not_eligible` 终态隔离、发包前二次复检），但禁用了 WS 且表结构/迁移最重。
- **改动**：仅新增 `refs/` 下两个外部只读参考仓并更新本条调研日志；未修改任何自研项目代码、版本或构建产物，亦未移动既有根目录文件夹。
- **验证方法与结果**：纯源码静态阅读与依赖扫描；未对参考仓执行编译或线上实测。
- **状态**：已完成拉取与源码级对比；待用户确认是否将根目录其余 7 个外部参考仓统一移入 `refs/`，以及是否基于「黄金组合」为 `sub2api-z` 设计 SIWC 方案。

---

## 2026-12-24 · 横向调研：开源生态中带 SIWC（Sign in with ChatGPT）模块的项目与架构对比

- **问题与需求**：调研除本地已有参考仓库（`sub2api-ranxi2001`、`sub2api-zuchengchen`）之外，开源社区中实现 SIWC（Sign in with ChatGPT）模块的其他项目，对比其账号模型、授权流程、传输协议、刷新并发控制与对 `sub2api-z` 的参考价值。
- **调研范围（只读本地核查 + Web 检索）**：
  - 本地基线核查：`sub2api-ranxi2001`（[docs/openai-siwc.md](file:///Users/zlux/subPlugin/sub2api-ranxi2001/docs/openai-siwc.md)、[docs/openai-auth-connections.md](file:///Users/zlux/subPlugin/sub2api-ranxi2001/docs/openai-auth-connections.md)、`backend/internal/pkg/openai/siwc.go`、`openai_siwc_gateway.go`）、`sub2api-zuchengchen`（[docs/openai-siwc.md](file:///Users/zlux/subPlugin/sub2api-zuchengchen/docs/openai-siwc.md)、`backend/internal/siwc/*`），以及确认 `sub2api-z` / 官方 `sub2api` / `vm2api` / `codex-proxy-rs` / `rust-g` 本地暂无 SIWC 实现；
  - 外部开源生态：`DR-lin-eng/sub2api-no2api`、`router-for-me/CLIProxyAPI`（含 `CLIProxyAPIPlus`）、`openai/sign-in-with-chatgpt-devkit`、`d-nyamkhuu/siwc-proxy`、`lutzkind/open-webui-chatgpt-siwc`、`EvanZhouDev/openai-oauth`、`opencoredev/login-with-chatgpt`、`openclaw/openclaw`、`opencode-ai/opencode`、`web-infra-dev/midscene-action` 与 `QuantumNous/new-api`（Issue #8700）。
- **核心结论**：
  - 与 `sub2api-z` 架构最接近、最值得重点参考的两条外部路线为 **`DR-lin-eng/sub2api-no2api`**（轻量级 `credentials.auth_mode=siwc` 账号模式 + 支持 HTTP/WS 上游与 WHAM 额度查询）和 **`router-for-me/CLIProxyAPI`**（`internal/auth/codex/siwc_auth.go` 侧挂 `use_siwc` 分区 + 休眠/抖动刷新保护）；
  - 协议规范与最小实现对照建议参考 **`openai/sign-in-with-chatgpt-devkit`**、**`d-nyamkhuu/siwc-proxy`**（文件锁防 RT 并发损坏、错误映射）与 **`lutzkind/open-webui-chatgpt-siwc`**（Responses HTTP/WS 双传输）；
  - 如未来在 `sub2api-z` 落地 SIWC，可优先采用 `sub2api-no2api` 的低侵入账号模型，同时吸收 `ranxi2001` 的 OIDC JWKS/nonce 强校验、Redis 一次性加密会话、Rotating RT 并发租约/CAS 与 `subscription_sharing_user_not_eligible` 终态隔离设计。
- **改动**：仅补充本条调研记录，未修改任何代码、版本或构建产物。
- **验证方法与结果**：本地文件只读核查 + 公开仓库与官方文档检索（未拉取外部仓库源码做本地编译验证）。
- **状态**：调研完成；如需进一步拉取指定外部仓库（如 `sub2api-no2api` 或 `CLIProxyAPI`）做源码级拆解或规划 `sub2api-z` 落地方案，待用户指定。

---

## 2026-12-24 · 调度代码复核与多方全维度对比咨询（`sub2api-z` 本地 `v0.2.32-z.19` vs 官方 `sub2api` / `zuchengchen` / `ranxi2001` / `vm2api`）

- **问题与需求**：复核当前 `sub2api-z` 工作区（未提交的 `v0.2.32-z.19`）调度实现是否有遗漏或隐藏缺陷，并与官方 `sub2api`（`main`）、`sub2api-zuchengchen`（`czc-v2026.12.19.3`）、`sub2api-ranxi2001`（`production`）、`vm2api`（`dev`）及 `codex-proxy-rs`/`rust-g` 进行源码级横向对比。
- **核对范围**（纯只读源码核查）：
  - `sub2api-z`：[openai_oauth_protection_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z.go)、[openai_account_scheduler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_account_scheduler.go)、[openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go)、[openai_sticky_compat.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_sticky_compat.go)、[openai_plugin_transport.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_plugin_transport.go)、[openai_upstream_transport_error.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_upstream_transport_error.go)、[openai_gateway_forward.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_forward.go)、[openai_gateway_messages.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_messages.go)、[openai_gateway_passthrough.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_passthrough.go)、[openai_gateway_chat_completions.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_chat_completions.go)、[openai_ws_http_bridge.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_http_bridge.go)、[openai_account_runtime_block_fastpath.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_account_runtime_block_fastpath.go)、[gateway_helper.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/gateway_helper.go)、[openai_gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/openai_gateway_handler.go)、[rpm_cache.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/rpm_cache.go)、[session_limit_cache.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/session_limit_cache.go)；
  - 其余仓库：官方 `sub2api`、`sub2api-zuchengchen`、`sub2api-ranxi2001`、`vm2api`（`crates/scheduler` + `attempt_prep.rs` + `ws_session.rs`）及 `codex-proxy-rs`/`rust-g` 范围核对。
- **关键核查结论**：
  1. **确认此前 4 项体检问题已在当前 `v0.2.32-z.19` 工作区落地**（Legacy 满并发立即平滑溢出 `softSpillover`、`shuffleOpenAIAccountsWithinSortGroups` 保留会话/RPM 偏序、`concurrency_full` 粘性逃逸补 `encrypted_content` 保护与 `tryFallbackToWeightedSticky` 100% RPM 拦截、Layer 1 粘性不再因 5m 会话窗过期踢老会话），已同步更新 `TASKS.md` 勾选状态。
  2. **新发现 3 处边界遗漏（建议在推送 `v0.2.32-z.19` 前顺手收口）**：
     - **高优 · 非 Responses 转发路径撞 100% RPM 被当成 502 传输错**：`doOpenAIUpstreamOnce` 返回的 `ErrOpenAIOAuthRPMExhausted` 仅在 `openai_gateway_forward.go:1326` 转 429 failover；`/v1/messages`（`openai_gateway_messages.go:513`）、透传（`openai_gateway_passthrough.go:391`）、ChatCompletions（`openai_gateway_chat_completions.go:497`）与 WS-HTTP Bridge（`openai_ws_http_bridge.go:634-643`）全部落入 `handleOpenAIUpstreamTransportError` 返 502 并记录 `request_error`（且 `/v1/messages` 入口漏接 `RegisterOpenAIOAuthSession`）；
     - **中优 · `previous_response_id` 归属层未前置拦截 100% RPM 硬顶**：`attemptPreviousResponseLayer`（`openai_account_scheduler.go:388-436`）与 `selectLegacyAccountByPreviousResponse`（`openai_account_scheduler.go:2452-2500`）未查 `isOpenAIOAuthRPMHardAllowed`，会先选中抢槽再被发包前 RPM 闸门打回；
     - **中低优 · Legacy Layer 3 兜底与 `LoadBatchEnabled=false` 路径**：Legacy Layer 3 在 `candidates` 全部 DB recheck 失效时未回退 `softSpillover`；另 `openai_sticky_compat.go` 仍为无 CAS 覆写。
  3. **多方对比要点**：`sub2api-z` 是三家 `sub2api` 分支中唯一同时具备「OpenAI OAuth 软隔离 `max_sessions` + 80%/100% 严格 RPM + 速刷自动免限 + WS Ingress 短等槽（8s）+ 跨号发包前主动净化 `encrypted_content`」的版本；`zuchengchen` 强在 7d reset 权重(3.0)、临限排干（95%-100%）、排队探替补号、过载公平闸、WS 边缘 403 退避/Delta 链与后台健康自愈；`ranxi2001` 强在 Redis Lua CAS 粘性、严格会话亲和、Priority Scheduling 多目标评分、effort 维度反馈、成本优先与跨区同步；`vm2api`（Rust）则是架构级代差（无锁热路径、`SessionGate` 单会话严格 FIFO、`pinned+stand_in+held_seat`、`sticky_generation` 世代净化、反雪崩+毒请求回滚、O(1) oneshot 队列交接与逐 turn WS 解耦）。
- **改动**：纯只读核查与对比分析，仅同步更新 [TASKS.md](TASKS.md) 与本条日志，未修改任何业务代码、版本或构建产物。
- **验证方法与结果**：纯源码静态核查，未运行测试或编译。
- **状态**：核查与对比完成，待用户确认是否顺手修复上述 3 处遗漏后再推送 `v0.2.32-z.19`。

---

## 2026-12-24 · 问题排查：`v0.2.32-z.17` 号池仍有并发但 WebSocket `/v1/responses` 返回 `429`（`upstream_ws_failover_exhausted`）

- **用户问题**：线上当前运行 `v0.2.32-z.17`，监控面板显示对应模型仍有剩余并发，但单条 WebSocket `/v1/responses` 请求返回 `429`（`code: upstream_ws_failover_exhausted`、`message: upstream rate limit exceeded, please retry later`，详情页「上游状态码」显示 `—`）。
- **根因核对**（只读核查 `v0.2.32-z.17` 源码，未改业务代码）：
  1. **不是本地并发不足，而是上游 OpenAI 返回了 429 后 WS failover 终止**：`upstream_ws_failover_exhausted` 唯一出口为 [openai_gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/openai_gateway_handler.go) 的 `closeOpenAIWSFailoverExhausted`，仅在 WS 握手拨号 HTTP 429 或帧内语义事件匹配 `isOpenAIWSRateLimitError`（`rate_limit_exceeded` / `usage_limit_reached` / `insufficient_quota`）构造 `UpstreamFailoverError{StatusCode: 429}` 后触发；该路径调用 `MarkOpsStreamFailure` 而未写 `SetOpsUpstreamError`，因此详情页「上游状态码」显示 `—`。
  2. **仍有并发却未切到其他账号的三条触发路径**：
     - ① **WS 长连接第 2 轮及以后（`turn > 1`）撞上游 429**：[openai_ws_forwarder_ingress.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_forwarder_ingress.go) 在 `turn > 1` 的 `defer` 中强制将 `failoverErr` 包装为 `retryPayload = nil`（原生 WS 不在网关缓存完整对话用于跨号迁移），外层 `retrySafe == false` 直接调用 `closeOpenAIWSFailoverExhausted` 报 429 断开（`1013`）让客户端重连，**不尝试切号也不做同号重试**；
     - ② **连续 3 个 OpenAI OAuth 账号撞上游 429 触发熔断**：[openai_account_runtime_block_fastpath.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_account_runtime_block_fastpath.go) 中 `ShouldStopOpenAIOAuth429Failover` 在 `failedSwitches >= openAIOAuth429MaxAccountAttempts`（`3`）时主动停止继续换号并报 `upstream_ws_failover_exhausted`（截图同时显示冷却号数量偏高，连续抽中 3 个限流号概率较大）；
     - ③ **切号重选时无可用候选**：故障瞬间剩余可用号刚好被占满/冷却，或首包带 `previous_response_id` 触发严格续链亲和导致原号排除后 `SelectAccount` 无可切候选。
- **改动**：仅补充本条排查记录，未修改任何代码、版本或构建产物。
- **验证方法与结果**：结合 `v0.2.32-z.17` 源码核对与线上 `journalctl` 实测日志确认：**100% 命中路径 ①**——该连接为持续 `330s` 的多轮 WS 长连接（连续多轮 `stage: subsequent_turn`），在最后一轮发出后 `0.46s` 撞上游 429，无 `websocket_upstream_failover_switching` / `websocket_account_select_failed`，因 `turn > 1` 原生 WS 不允许中途跨号迁移而直接 `1013` 断连并记一条 `429 upstream_ws_failover_exhausted`。
- **状态**：根因已通过线上日志 100% 实锤确认。

---

## 2026-12-24 · `v0.2.32-z.19` 发版前补丁：修复调度体检检出的 3 处 Bug 与 2 处粘性边界细节

- **需求**：按调度体检结论，在 `v0.2.32-z.19` 推送发版前补齐默认 Legacy 调度器漏溢出、洗牌打乱排序、Redis `NOSCRIPT` 回退 N+1 及 2 处粘性边界细节。
- **具体改动与涉及文件**：
  1. **默认 Legacy 调度器清爽池满并发立即平滑溢出 + 保序洗牌**：[openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go) 抽离 `tryAcquireImmediatePool`，当清爽池并发全满时立即尝试 `softSpillover` 空闲号（与高级调度器 `trySoftSpilloverImmediate` 对齐，避免有空闲号却落入 Layer 3 排队最多 30s）；新增 `shuffleOpenAIAccountsWithinSortGroups` 仅在 `(Priority, LoadRate, ActiveSessions, RPMUtil, LastUsedAt)` 全部相等时打乱，不再洗乱最少会话/最低 RPM 排序。
  2. **Redis Pipeline `NOSCRIPT` 自动重载 + 预取失败零 N+1 兜底**：[session_limit_cache.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/session_limit_cache.go) 的 `GetActiveSessionCountBatch` 与 `GetActiveSessionStatusBatch` 遇 `NOSCRIPT` 时自动 `Load` Lua 脚本并重试一次，彻底失败时返回错误；[openai_oauth_protection_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z.go) 在 `GetRPMBatch` / `GetActiveSessionStatusBatch` 失败时写入失败哨兵并在本次选号中直接 fail-open（0 额外逐号 Redis 调用），防止 Redis 重启或抖动诱发 N+1 串行风暴。
  3. **粘性边界细节硬化**：[openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go) 与 [openai_account_scheduler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_account_scheduler.go) Layer 1 粘性命中仅保留 100% RPM 硬停溢出，不再因 5m 会话窗过期后被软溢出占坑而误踢回流老会话；高级调度器 `concurrency_full` 粘性逃逸补充 `!openAIContextHasEncryptedReasoning(ctx)` 抑制（携带密文时走粘性短等而非立刻切号）；`tryFallbackToWeightedSticky` 补充 `isOpenAIOAuthRPMHardAllowed` 校验。
  4. **新增回归测试**：[openai_oauth_protection_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z_test.go) 新增 `TestOpenAIOAuthLegacyScheduler_ImmediateSoftSpilloverWhenCleanPoolBusyAndDeterministicOrder`（25 轮确定性校验）、`TestOpenAIOAuthPrefetchFailure_FailOpenWithoutSerialRedisStorm` 与 `TestOpenAIOAuthSticky_ReturningSessionPreservedAndEncryptedReasoningSuppressesConcurrencyEscape`。
- **验证方法与结果**（本机自动化测试、竞态检测、静态检查与嵌入编译）：
  - `go test -v -race -tags=unit -count=1 ./internal/service -run "TestResolveOpenAIOAuthProtection|TestOpenAIOAuthRPM|TestOpenAIOAuthSession|TestOpenAIOAuthScheduler|TestOpenAIOAuthLegacyScheduler|TestOpenAIOAuthPrefetchFailure|TestOpenAIOAuthSticky|TestIsCodexSubagent|TestStripOpenAIEncrypted|TestOpenAICodexTurnStateSeed|TestOpenAIWSStateStore|TestOpenAIAccountScheduler"`：**全部通过（`7.244s`）**；
  - `go test -race -tags=unit -count=1 ./internal/handler -run "TestClassifySelectionFailureError|TestAcquireAccountSlotForWSWithWait"`：**全部通过（`3.165s`）**；
  - `go vet ./...`：**通过（0 警告）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**通过**；
  - **未验证项（如实记录）**：未在真实 Redis 实例上人工执行 `SCRIPT FLUSH` 实机压测，也未实机部署上线，待推送发版 `v0.2.32-z.19` 后在线上观察确认。
- **状态**：已提交并推送发版 `v0.2.32-z.19`。

---

## 2026-12-24 · 调度源码体检与六方横向对比咨询（`sub2api-z v0.2.32-z.19` vs 官方 / `zuchengchen` / `ranxi2001` / `vm2api` / `rust-g` & `codex-proxy-rs`）

- **问题与需求**：全面检查当前 `sub2api-z`（`v0.2.32-z.19`）OpenAI/Codex 调度实现是否存在逻辑漏洞，并与官方 `sub2api`（`v0.2.32`）、`sub2api-zuchengchen`（`41863ade5`）、`sub2api-ranxi2001`、`vm2api`（及 `rust-g` / `codex-proxy-rs`）进行全维度对比。
- **核对范围**（纯只读源码静态核查）：
  - `sub2api-z`：[openai_account_scheduler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_account_scheduler.go)、[openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go)、[openai_oauth_protection_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z.go)、[openai_sticky_compat.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_sticky_compat.go)、[gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/gateway_scheduling.go)、[openai_gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/openai_gateway_handler.go)、[gateway_helper.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/gateway_helper.go)、[rpm_cache.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/rpm_cache.go)、[session_limit_cache.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/session_limit_cache.go)；
  - `sub2api-zuchengchen`：`openai_account_scheduler.go`、`openai_near_limit_{runtime,select}.go`、`openai_gateway_scheduling.go`、`gateway_helper.go`、`openai_overload_fairness.go`、`openai_recovery_budget.go`、`ratelimit_openai_429.go`、`openai_429_recovery_probe.go`、`openai_ws_edge_backoff.go`、`openai_ws_delta_chain.go`、`account_health.go`；
  - `sub2api-ranxi2001`：`openai_account_scheduler.go`、`priority_scheduling*.go`、`openai_rpm.go`、`openai_sticky_compat.go`（Redis CAS）、`openai_strict_session_affinity.go`、`scheduler_effort_feedback.go`、`upstream_cost_scheduling.go`、`group_subagent_policy.go`、`openai_disable_scheduling_429.go`、`regional_scheduler_*.go`、`openai_ws_forwarder_ingress.go`；
  - `vm2api`：`session_gate.rs`、`engine/{acquire,reserve,sticky,queue_handoff,lease_lifecycle}.rs`、`tier_rank.rs`、`pool_queue.rs`、`health.rs`、`transient_ban.rs`、`attempt_prep.rs`、`ws_session.rs`；
  - `codex-proxy-rs`（单号直连无多号调度）与 `rust-g`（`v0.2.30` TLS 桥接包 + 403/代理补丁，无独立调度引擎）。
- **体检发现（`v0.2.32-z.19` 待修 4 处细节，建议发版前优先补齐第 1~2 项）**：
  1. **高优 · 默认 Legacy 调度器漏掉「清爽池满并发 → 平滑溢出 `softSpillover`」**：[openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go#L1454-L1626) 仅在 `len(candidates) == 0` 时启用 `softSpillover`；当清爽池有 1+ 个账号但并发均满、而 `softSpillover` 池有大量空闲账号时，默认调度器（`openai_advanced_scheduler_enabled=false`）不会像高级调度器 `trySoftSpilloverImmediate()` 那样立即溢出，而是直接进入 Layer 3 排队最多 30s；
  2. **中优 · Legacy 调度器 `shuffleWithinSortGroups` 未包含活跃会话/RPM 维度**：[openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go#L1523) 调用的 `sameAccountWithLoadGroup` 仅比较 `Priority` / `LoadRate` / `LastUsedAt`，在多号 `LastUsedAt == nil` 或同秒更新时会打乱 `sessA < sessB` 与 `rpmA < rpmB` 排序；
  3. **中优 · 高级调度器 `concurrency_full` 粘性逃逸未受 `encrypted_content` 抑制**：[openai_account_scheduler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_account_scheduler.go#L630-L639) 仅在质量/TTFT 逃逸检查了 `!openAIContextHasEncryptedReasoning(ctx)`，并发满槽仍会立刻触发无等待逃逸；另 `attemptPreviousResponseLayer` / `tryFallbackToWeightedSticky` 未前置拦截 100% RPM 硬顶；
  4. **中低优 · Layer 1 粘性 5m 会话窗过期 + 软溢出占坑可能误踢回流老会话**：粘性 TTL 1h 而活跃会话窗 5m，老会话停顿 >5m 后回流若被软溢出占坑，即使原粘性账号空闲也可能被挤走触发无谓跨号。
- **改动**：仅补充本条咨询体检日志并同步登记至 [TASKS.md](TASKS.md)，未改动任何业务代码、版本或构建产物。
- **验证方法与结果**：纯源码静态核查，未运行测试或编译。
- **状态**：咨询完成，待用户确认是否在 `v0.2.32-z.19` 推送前顺手修复上述调度细节。

---

## 2026-12-24 · `v0.2.32-z.19` 紧急修复 `z.18` 全池 503 与选号 N+1 Redis 风暴 + 保号控制同步进「账号检测」主控面板

- **问题与需求**：
  1. **生产事故排查（`v0.2.32-z.18`）**：升级后 2 分钟内全池 OpenAI 请求连续报错 `503`（`账号 = -`、`耗时 = -`），同时「账号检测」并发不显示/掉零。源码定位 3 个叠加根因：
     - ① 默认按 `max_sessions = 1`（Plus）/ `2`（Pro/Team）+ **15 分钟**空闲窗在选号阶段做**硬过滤**，短请求结束后虽并发归 `0/1` 却占坑 15 分钟，全池满坑后被 `oauth_session_limited` 100% 剔除，且 `classifySelectionFailureError` 未识别该 reason，全部对外报 `503`；
     - ② [session_limit_cache.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/session_limit_cache.go) 的 `IsSessionActive` 写死默认 5 分钟，与 `GetActiveSessionCountBatch` 的 15 分钟错位，导致老会话在 5~15 分钟内自锁；
     - ③ [openai_oauth_protection_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z.go) 的 `isOpenAIOAuthSessionLimitAllowed` 在选号循环中未先看预取计数就直接逐号串行调用 Redis `IsSessionActive`（108 个账号每次选号串行打 100+ 次 Redis Lua，拖垮选号与「账号检测」并发轮询）。
  2. **主控面板需求**：用户日常以内置「账号检测」（`/account-monitor/`）为主控面板，要求将 OpenAI OAuth 保号/速刷实时徽章、单账号三态保号护栏与批量保号/速刷预设完整同步进「账号检测」控制面板。
- **具体改动与涉及文件**：
  1. **消除 N+1 串行 Redis 与 5m/15m 窗口错位**：
     - [session_limit_cache.go (service)](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/session_limit_cache.go) & [session_limit_cache.go (repository)](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/session_limit_cache.go)：新增可选扩展接口 `OpenAISessionActivityCache`（`IsSessionActiveWithTimeout`、`GetActiveSessionStatusBatch`、`TouchSession`），用单次 Redis Pipeline（`getActiveSessionStatusScript`）一次返回全部候选账号的活跃会话数与当前 `sessionHash` 归属状态，并严格按各账号真实 `idleTimeout` 判断，彻底消除 N+1 串行 RTT 与窗口错位。
  2. **会话上限与 80% RPM 软水线改为「软隔离优先 + 自动平滑溢出」，绝不触发 503**：
     - [openai_oauth_protection_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z.go)：默认空闲窗口由 `15m` 调为 `5m`；`withOpenAIOAuthProtectionPrefetch` 单次 Pipeline 同时预取计数与当前会话归属；`isOpenAIOAuthSessionLimitAllowed` 优先消费预取结果（0 额外 Redis 调用）；`RegisterOpenAIOAuthSession` 改走 `TouchSession` 原子登记/续期，不再因软溢出拒绝已选账号；新增 `isOpenAIOAuthRPMHardAllowed` 与 `openAIOAuthActiveSessionCount`。
     - [openai_account_scheduler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_account_scheduler.go) & [openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go)：选号拆分为「清爽主候选池（未达 `max_sessions` 且 `< 80%` RPM）」与「软溢出候选池（仍低于 `100%` RPM 硬顶）」；平时严格隔离，当清爽池为空或全部占满并发时自动平滑溢出到活跃会话最少、RPM 最低的空闲账号，仅 `100%` BaseRPM 硬顶执行硬拦截。
     - [no_account_error.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/no_account_error.go)：`classifySelectionFailureError` 补充识别 `oauth_rpm_limited` / `oauth_session_limited`，全池真触达 100% RPM 硬顶时明确返回 `429 rate_limit_error` 而非误导性 `503`。
  3. **内置「账号检测」(`/account-monitor/`) 主控面板与原版前端对齐**：
     - [standalone.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/standalone.js)、[index.html](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/index.html)、[styles.css](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/styles.css)、[app.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/app.js)、[plan-models.js](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/ui/assets/plan-models.js)：主表「账号状态」列实时渲染 `并发`（超推荐提醒）、`会话 [A|M]`、`RPM [A|M]`、`⚡ 速刷·不限` 徽章（复用 5s 轮询零额外请求），并在并发同步失败时在提示中透出具体错误原因；单账号设置弹窗新增 `#account-protection-section` 三态保号护栏与 5 枚一键预设；「检测设置 → 批量设置」新增批量保号/速刷弹窗；默认空闲窗文案与值同步为 `5m` 并注明软隔离平滑溢出语义。
     - [AccountCapacityCell.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/AccountCapacityCell.vue)、[EditAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/EditAccountModal.vue)、[BulkEditAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/BulkEditAccountModal.vue)、[AccountCapacityCell.openaiProtection.spec.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/__tests__/AccountCapacityCell.openaiProtection.spec.ts)：同步默认空闲窗 `5m` 并重编 `backend/internal/web/dist`。
  4. **回归测试与版本**：
     - [openai_oauth_protection_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z_test.go)：新增 `TestOpenAIOAuthSession_CustomIdleTimeoutAndZeroSerialRedisCallsAfterPrefetch`（验证 15m 自定义窗口不自锁 + 预取后零逐号 Redis 调用）与 `TestOpenAIOAuthScheduler_SoftSpilloverPrevents503WhenAllSessionsFullOrSoftRPM`（验证清爽隔离、全池满会话平滑溢出最少会话号、全池 80% 软 RPM 平滑溢出、100% 硬 RPM 拦截）。
     - [no_account_error_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/no_account_error_test.go)：新增 `TestClassifySelectionFailureError_OpenAIOAuthProtectionLimitsUpgradeTo429`。
     - 同步更新 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 为 `0.2.32-z.19` 及 [PROJECT.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/PROJECT.md)、[TASKS.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/TASKS.md)。
- **验证方法与结果**：
  - `node --check` 校验 `standalone.js`、`app.js`、`plan-models.js`：**全部 0 语法错误**；
  - `go test -v -race -tags=unit -count=1 ./internal/service -run "TestResolveOpenAIOAuthProtection|TestOpenAIOAuthRPM|TestOpenAIOAuthSession|TestOpenAIOAuthScheduler|TestIsCodexSubagent|TestStripOpenAIEncrypted|TestOpenAICodexTurnStateSeed|TestOpenAIWSStateStore"`：**全部通过（`7.128s`）**；
  - `go test -v -race -tags=unit -count=1 ./internal/handler -run "TestClassifySelectionFailureError|TestAcquireAccountSlotForWSWithWait"`：**全部通过**；
  - `go test -race -tags=unit -count=1 ./internal/handler/dto ./internal/builtinmonitor/...`：**全部通过（`builtinmonitor 1.537s`）**；
  - `pnpm run check:i18n && pnpm run build && pnpm exec vitest run src/components/account/__tests__/AccountCapacityCell.openaiProtection.spec.ts`：**通过（`3/3` i18n，`vue-tsc -b` + `vite build` 成功，`3/3` Vitest 通过）**；
  - `go vet ./...`：**通过（0 警告）**；`go test -tags=unit ./cmd/server -run TestProvide`：**通过（`0.855s`）**；`go build -tags embed -o /dev/null ./cmd/server`：**通过**；
  - **未验证项（如实说明）**：本次未在本地启动真实 Redis/PostgreSQL 实机压测，也未在本机浏览器打开 `/account-monitor/` 点击弹窗验证宽窄屏排版，待升级 `v0.2.32-z.19` 后在线上观察确认。
- **状态**：已完成修复与全量本地验证，待提交并推送 `v0.2.32-z.19`。

---

## 2026-12-24 · 文档补记：登记线上安装与升级方式（`/opt/sub2api` + `systemd` + 1Panel OpenResty）

- **需求**：用户要求找回并持久化记录其线上 `sub2api-z` 部署与升级方式，方便后续直接给出精准升级命令。
- **改动**：查验历史记录（`2026-12-23` 迁移日志、[sub2api.service](file:///Users/zlux/subPlugin/sub2api-z/deploy/sub2api.service) 与 [.goreleaser.yaml](file:///Users/zlux/subPlugin/sub2api-z/.goreleaser.yaml)）后，在 [PROJECT.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/PROJECT.md) 新增第 5 节「线上部署与常规升级方式」，登记 `/opt/sub2api/sub2api`（`sub2api:sub2api`）+ `systemd` + 1Panel OpenResty 标准带备份/校验升级与一键回滚命令。
- **验证方法与结果**：纯文档更新，已核对 Release 归档命名模板与 `sub2api.service` 路径/属主；未改版本与构建产物。
- **状态**：已完成（本地文档待随下次提交或在需要时同步）。

---

## 2026-12-24 · `v0.2.32-z.18`（Z-09）OpenAI OAuth 保号铁闸、WS 韧性、跨号净化与管理端可视化参数对比

- **需求**：针对高并发/高频工具循环导致 OpenAI OAuth 订阅号（Plus/Team/Pro）被封禁或降智的风险，落地开箱即用的套餐保号阈值铁闸，同时补齐 WS 短等槽、跨号协议净化、分组禁子代理开关，并将关键保号参数透明展示在管理端列表与编辑弹窗中便于横向比对与一键套用。
- **具体改动与涉及文件**：
  1. **套餐自动保号预设与严格 RPM / 活跃会话缓存基础设施**：
     - [openai_oauth_protection_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z.go)（新增）：实现 `ResolveOpenAIOAuthPlanTier` / `ResolveOpenAIOAuthProtection`（Pro 推荐并发 `3` / 活跃会话 `2` / RPM `35` 软水线 `28`；Team/Business/Enterprise `2/2/25` 软水线 `20`；Plus/Go/Free/默认 `1/1/20` 软水线 `16`；空闲窗口默认 `15m`；**账号并发 ≥ 20 且未手动配置会话/RPM 时自动识别为 `burst` 速刷免限模式**，避免误限 50 并发 Team 速刷号的 30 分钟窗口；支持 `preset` / `burst` / `manual` / 显式 `0` `disabled` 四态）、批量预取、80% 软水线与 100% 硬停判据、活跃会话登记与失败回滚、`IsCodexSubagentRequest`、`HasOpenAIEncryptedReasoningInput` 与 `StripOpenAIEncryptedReasoningForCrossAccount`。
     - [rpm_cache.go (service)](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/rpm_cache.go) & [rpm_cache.go (repository)](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/rpm_cache.go)：新增 `StrictRPMCache` 接口及单键原子 Redis Lua `TryAcquireRPM`。
     - [openai_gateway_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_service.go)、[wire.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/wire.go)、[wire_gen.go](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/wire_gen.go)：新增 `ProvideOpenAIGatewayService` 将 `sessionLimitCache` 与 `rpmCache` 注入 `OpenAIGatewayService`（保持原 `NewOpenAIGatewayService` 签名兼容存量单测）。
  2. **调度、发包拦截、WS 短等槽与跨号协议硬化**：
     - [openai_account_scheduler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_account_scheduler.go) & [openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go)：批量预取 OpenAI OAuth RPM 与活跃会话；粘性命中在达 100% RPM 硬停或活跃会话满员时临时溢出（保留绑定）；非粘性候选按 80% RPM 软水线与 `max_sessions` 过滤并将 RPM 占用率并入综合负载排序；携带 `encrypted_content` 时抑制质量/TTFT 主动 `sticky_escape`。
     - [openai_plugin_transport.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_plugin_transport.go)、[openai_gateway_forward.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_forward.go)、[openai_ws_forwarder_v2.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_forwarder_v2.go)、[openai_ws_forwarder_ingress.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_forwarder_ingress.go)：HTTP 与 WS 逐轮发包前原子执行 `TryAcquireOpenAIOAuthRPMForSend`（通过 `WithOpenAIOAuthRPMReservation` 避免首跳双扣），超限时转为可切号 429 failover（或 WS 非首轮返回 `1013` 引导重连）。
     - [gateway_helper.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/gateway_helper.go) & [openai_gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/openai_gateway_handler.go)：新增 `AcquireAccountSlotForWSWithWait` 替换 WS Ingress 3 处瞬时 `TryAcquireAccountSlot`（上限 8s 短等 + 首轮队满/超时自动重选空闲号）；接入 HTTP/WS 分组 `block_subagents` 门禁、活跃会话原子登记/失败回滚、严格 RPM 预扣及跨号切换发包前主动净化旧号 `encrypted_content`。
     - [openai_codex_turn_state.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_codex_turn_state.go) & [openai_ws_state_store.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_state_store.go)：升级 `openAICodexTurnStateSeed` 支持中转剥离 `session-id` 头后回落 `codex_http_session_scope` 与 `client_metadata`；为 WS `stateStore` 的 `sessionTurnState` 增加 `accountID` 归属隔离（兼容既有无参读取接口与单测）。
  3. **分组级 `block_subagents` 开关（DB + Ent + API + 分组管理 UI）**：
     - [258_group_block_subagents.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/258_group_block_subagents.sql)（新增）、[group.go (ent)](file:///Users/zlux/subPlugin/sub2api-z/backend/ent/schema/group.go) 及 Ent 生成代码、[group_repo.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/group_repo.go)、[api_key_repo.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/api_key_repo.go)（同步 `GetByKeyForAuth` 投影与实体转换）、[api_key_auth_cache.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/api_key_auth_cache.go) / [api_key_auth_cache_impl.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/api_key_auth_cache_impl.go)、[group.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/group.go)、[admin_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/admin_service.go)、[admin_group.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/admin_group.go)、[admin_group_duplicate.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/admin_group_duplicate.go)、[group_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/group_handler.go)、[GroupsView.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/views/admin/GroupsView.vue)。
  4. **管理端保号参数透出与横向可视化比对**：
     - [types.go (dto)](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/dto/types.go)、[mappers.go (dto)](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/dto/mappers.go)、[account_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/account_handler.go)、[group_capacity_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/group_capacity_service.go)：为 OpenAI OAuth/SetupToken 在账号列表/详情透出实际生效的 `max_sessions`、`session_idle_timeout_minutes`、`base_rpm`、`active_sessions`、`current_rpm` 与 `protection_plan_tier`、`recommended_concurrency`、`max_sessions_source`、`base_rpm_source`、`rpm_soft_limit`。
     - [AccountCapacityCell.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/AccountCapacityCell.vue)、[EditAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/EditAccountModal.vue)、[BulkEditAccountModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/BulkEditAccountModal.vue)、[types/index.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/types/index.ts)、[zh/en i18n](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/accounts.ts)：账号列表容量列直接展示并发（超推荐并发带 `>N` 提醒）、活跃会话（带 `[A]` 预设 / `[M]` 手动标记）、严格 RPM（按 80% 软水线/100% 硬停着色）；编辑弹窗新增三态保号护栏与一键 Plus/Team/Pro/恢复自动预设按钮；批量编辑新增一键批量套用预设。
  5. **测试与版本文档**：
     - 新增 [openai_oauth_protection_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_oauth_protection_z_test.go)、[gateway_helper_ws_wait_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/gateway_helper_ws_wait_z_test.go)、[AccountCapacityCell.openaiProtection.spec.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/__tests__/AccountCapacityCell.openaiProtection.spec.ts)；更新 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 为 `0.2.32-z.18` 并同步更新 `PROJECT.md`、`TASKS.md`。
- **验证方法与结果**（本机自动化测试、静态检查与一体编译）：
  - `go test -race -tags=unit -count=1 -run "TestResolveOpenAIOAuthProtection|TestOpenAIOAuthRPM|TestOpenAIOAuthSessionLimit|TestIsCodexSubagentRequest|TestStripOpenAIEncryptedReasoning|TestOpenAICodexTurnState|TestOpenAIWSStateStore|TestOpenAIWSForwarder|TestOpenAIAccountScheduler" ./internal/service/...`：**通过（`6.703s`）**；
  - `go test -race -tags=unit -count=1 -run "TestAcquireAccountSlotForWSWithWait" ./internal/handler`：**通过（`3.190s`）**；
  - `go test -tags=unit -count=1 -v -run "TestProvide" ./cmd/server` & `go test -tags=unit -count=1 ./internal/handler/dto`：**通过（`3.666s` / `0.300s`）**；
  - `go vet ./...`：**通过（0 警告）**；
  - `pnpm run check:i18n && pnpm run build`（含 `vue-tsc -b` 与 `vite build` 写入 `backend/internal/web/dist`）：**通过（`3/3` i18n 校验通过，`45.18s` 构建完成）**；
  - `pnpm exec vitest run src/components/account/ src/views/admin/__tests__/GroupsView.openaiForcedTier.spec.ts`：**41 个测试文件 / 830 个用例全部通过**（含新增 `AccountCapacityCell.openaiProtection.spec.ts` 3/3 零警告通过）；
  - `go build -tags embed -o /dev/null ./cmd/server`：**通过**；
  - **未验证项（如实记录）**：本次未在本地启动真实 PostgreSQL/Redis 与浏览器实机渲染验收（`shutdown_test.go` 因沙盒禁止绑定本地监听端口未运行），亦未在生产号池做实网压测；部署后建议在管理端浏览器实测账号列表容量列宽窄屏排版、编辑/批量编辑弹窗保存重开，以及真实 Postgres 上验证 `258_group_block_subagents.sql` 迁移。
  - **版本与交付物**：提交 `main-z` 并推送 annotated tag `v0.2.32-z.18` 触发 GitHub Actions Release 构建。
- **状态**：已推送发版 `v0.2.32-z.18`。

---

## 2026-12-24 · 架构咨询：跨号会话/并发优化空间与四方实现对比（`sub2api-z` / `zuchengchen` / `ranxi2001` / `vm2api`）

- **用户问题**：追问上述会话跨窗/跨号与并发打满问题有哪些优化空间，并对比其他 `sub2api` 分支（`sub2api-zuchengchen`、`sub2api-ranxi2001`）与 `vm2api`（注：`vm2/` 为独立内容分类/风控器，完整网关在 `vm2api/`）的做法。
- **核对范围**（只读源码核查）：
  - `sub2api-zuchengchen`：[openai_gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-zuchengchen/backend/internal/handler/openai_gateway_handler.go)、[gateway_helper.go](file:///Users/zlux/subPlugin/sub2api-zuchengchen/backend/internal/handler/gateway_helper.go)（`waitForSlotWithAlternative` / `TryAcquireAlternative`）、[openai_overload_fairness.go](file:///Users/zlux/subPlugin/sub2api-zuchengchen/backend/internal/handler/openai_overload_fairness.go)、[openai_ws_delta_chain.go](file:///Users/zlux/subPlugin/sub2api-zuchengchen/backend/internal/service/openai_ws_delta_chain.go)、[openai_same_account_retry.go](file:///Users/zlux/subPlugin/sub2api-zuchengchen/backend/internal/service/openai_same_account_retry.go)、[ratelimit_openai_429.go](file:///Users/zlux/subPlugin/sub2api-zuchengchen/backend/internal/service/ratelimit_openai_429.go)；
  - `sub2api-ranxi2001`：[openai_gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-ranxi2001/backend/internal/handler/openai_gateway_handler.go)、[openai_account_scheduler.go](file:///Users/zlux/subPlugin/sub2api-ranxi2001/backend/internal/service/openai_account_scheduler.go)（`EncryptedReasoning` 抑制质量逃逸、`StrictSessionAffinity`）、[openai_sticky_compat.go](file:///Users/zlux/subPlugin/sub2api-ranxi2001/backend/internal/service/openai_sticky_compat.go)（`CompareAndSwapSessionAccountID` Redis CAS）、[openai_codex_turn_state.go](file:///Users/zlux/subPlugin/sub2api-ranxi2001/backend/internal/service/openai_codex_turn_state.go)；
  - `vm2api`：[session_gate.rs](file:///Users/zlux/subPlugin/vm2api/crates/scheduler/scheduler-core/src/session_gate.rs)、[pool_queue.rs](file:///Users/zlux/subPlugin/vm2api/crates/scheduler/scheduler-core/src/pool_queue.rs)、[sticky.rs](file:///Users/zlux/subPlugin/vm2api/crates/scheduler/scheduler-core/src/engine/sticky.rs)、[acquire.rs](file:///Users/zlux/subPlugin/vm2api/crates/scheduler/scheduler-core/src/engine/acquire.rs)、[queue_handoff.rs](file:///Users/zlux/subPlugin/vm2api/crates/scheduler/scheduler-core/src/engine/queue_handoff.rs)、[attempt_prep.rs](file:///Users/zlux/subPlugin/vm2api/crates/gateway/gateway-upstream/src/unified/attempt_prep.rs)（`session_purified` / `sticky_generation`）、[ws_session.rs](file:///Users/zlux/subPlugin/vm2api/crates/gateway/gateway-bin/src/proxy/ws_session.rs)（`WsConnectionReplay` + `PreviousResponseStore` 逐 turn 调度与本地展开）。
- **核心结论**：
  1. 三家 `sub2api` 分支在 **WS Ingress 账号槽位** 上其实都还没改掉 `TryAcquireAccountSlot` 满额直接踢 `1013` 的上游通病，但在 HTTP 侧各自补了关键能力：`zuchengchen` 补了排队期间边等原号边探测空闲替补号（`TryAcquireAlternative`）、多凭证过载公平排队闸（`openAIOverloadGate`）、WS 增量链快照（`openai_ws_delta_chain`）与 429 软缓冲（30 次阈值）+ 同号重试；`ranxi2001` 补了 Redis CAS 防粘性覆写（`CompareAndSwapSessionAccountID`）以及带 `EncryptedReasoning` 抑制质量型 `sticky_escape`。
  2. `vm2api` 是架构级碾压：引入单会话严格 FIFO 闸门（`SessionGateTable`）、`pinned_node + stand_in_node + held_seat` 预留座位、O(1) `oneshot` 精准交接 + `Continuing > Normal` 优先级队列（5s 防饥饿老化）、跨号自动 `session_purified` 净化与 `sticky_generation` 世代隔离，以及把客户端 WS 解耦为逐 turn 调度 + 本地 `PreviousResponseStore` 展开续链。
  3. **高并发保号防死号专项核查（补充追问）**：核对确认当前 `sub2api-z` 虽在 `account.go` 与 `session_limit_cache.go` 中存在 `max_sessions`、`base_rpm`、`user_message_queue` 等字段/组件，但**全部未接入 OpenAI 调度与转发路径**（`openai_*.go` 零引用），目前 OpenAI OAuth 账号仅靠 `account.Concurrency` 与 5h/7d 额度自动暂停阈值两道防线；对比 `ranxi2001`（[openai_rpm.go](file:///Users/zlux/subPlugin/sub2api-ranxi2001/backend/internal/service/openai_rpm.go) 80% 软水线 + 100% 严格 RPM 预检、[group_subagent_policy.go](file:///Users/zlux/subPlugin/sub2api-ranxi2001/backend/internal/service/group_subagent_policy.go) 分组禁子代理）与 `vm2api`（单号四重上限 `max_concurrency` + `max_sessions` + `max_rpm` + `daily_session_limit` + `SessionGate` 单会话串行），给出面向保号的现网参数压低建议与三项优先落地改造（OpenAI OAuth 严格 RPM + 接入 `max_sessions` + 分组禁子代理）。
  4. 给出面向 `sub2api-z` 的分阶段（低/中/高投入）优化落地路线图。
- **改动**：仅补充本条咨询日志，未修改任何业务代码、版本或构建产物。
- **验证方法与结果**：纯源码静态核查，未运行测试或编译。
- **状态**：咨询完成。

---

## 2026-12-24 · 架构咨询：对话跨窗口/跨账号是否串会话、指纹破绽及并发打满行为分析

- **用户问题**：分析当前 `sub2api-z`（`v0.2.32-z.17`）在对话被迫切往另一窗口/账号时是否会串话、有哪些协议与风控破绽，以及并发打满后的完整表现。
- **核对范围**（只读源码核查）：
  - 会话隔离、指纹收敛与跨号守卫：[openai_codex_account_identity.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_codex_account_identity.go)、[openai_codex_fingerprint_convergence.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_codex_fingerprint_convergence.go)、[openai_codex_turn_state.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_codex_turn_state.go)、[openai_ws_execution_scope.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_execution_scope.go)、[openai_ws_session_preemption.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_session_preemption.go)、[openai_ws_state_store.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_state_store.go)、[openai_ws_pool.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_pool.go)；
  - 调度、粘性溢出、并发队列与 HTTP/WS 退避：[openai_gateway_scheduling.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_gateway_scheduling.go)、[openai_account_scheduler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_account_scheduler.go)、[openai_sticky_compat.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_sticky_compat.go)、[concurrency_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/concurrency_service.go)、[gateway_helper.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/gateway_helper.go)、[concurrency_error_response.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/concurrency_error_response.go)、[openai_gateway_handler.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/openai_gateway_handler.go)、[openai_ws_forwarder_v2.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_forwarder_v2.go)、[openai_ws_forwarder_ingress.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/openai_ws_forwarder_ingress.go)、[config.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/config/config.go)。
- **核心结论**：
  1. **是否会串话**：不同用户/不同窗口之间不会串话（OAuth `store=false` + 按 `apiKeyID` 与账号命名空间隔离 ID/缓存键 + `full` 模式下 `ctx_pool` 按会话/线程/窗口握手键隔离并独占借用 + 脏连接丢弃）；同一对话被迫切号时，全量 `input` 不会丢历史但 Prompt Cache 失效，带 `previous_response_id` 会触发 `previous_response_not_found`/回退全量，带旧号 `encrypted_content` 会自动剥离坏密文并重试一次。
  2. **现有 5 个主要破绽**：① 长对话中途切号天然出现“新账号首次见新线程却携带多轮历史与高窗口序号 + 缓存归零 + 密文剥离重试”的行为痕迹；② `openAICodexTurnStateSeed` 仅读请求头 `session-id`，若中继剥头会导致跨号 `turn-state` 守卫静默跳过；③ `stateStore` 的 `sessionTurnState` 未带 `accountID`，依赖上条守卫兜底；④ 高级调度器开启时 `sticky_escape_enabled` 默认开启且并发刚满即刻逃逸，放大无谓切号；⑤ UUIDv7 保留旧时间戳在全新账号上突现，以及粘性 Redis 写入缺 CAS。
  3. **并发打满行为**：用户层先排 20 位等待（HTTP 30s / WS 60s，超限或超时 HTTP 返 `429`、WS 返 `1013`）；账号层与全池打满时，HTTP 依次走粘性等待（默认 3 位/120s）→ 临时溢出（不改粘性）→ 全池 Fallback 等待（100 位/30s，流式每 10s 发 `:\n\n` 心跳，超时/队满返 `429`）；**但 WS Ingress 路径在首轮、后续 `BeforeTurn` 及同号重试均仅做单次非阻塞 `TryAcquireAccountSlot`，满槽立刻回 `1013` 踢断连接**，容易迫使 Codex CLI 降级 HTTP 或打断并发子代理（与 `TASKS.md` 既有 P0 待办一致）。
- **改动**：仅补充本条咨询日志，未修改任何业务代码、版本或构建产物。
- **验证方法与结果**：纯源码静态核对，未运行测试、编译或线上压测。
- **状态**：咨询完成。

---

## 2026-12-23 · `v0.2.32-z.17` 彻底修复独立 OpenAI API Key 账号智商检测发 `"hi"` 且丢失 `reasoning.effort`

- **需求**：用户确认彻底修复独立 OpenAI API Key 账号智商检测始终收到 `"hi"` 回复（`Hey! What are we working on today?`）的缺陷并直接发版。
- **具体改动与涉及文件**：
  1. **内置监控补齐独立 OpenAI API Key 进程内原生探针**：
     - [builtin_runtime_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/builtin_runtime_z.go)：新增 `ErrFallbackAdminAccountTest` 与 `BuiltinOptions.DoNativeAPIKeyProbe`；
     - [probe.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/probe.go)：内置模式下独立 `OpenAI Key` 账号优先走 `DoNativeAPIKeyProbe`，真实发送题库 `prompt`、探针 `instructions` 与策略 `reasoning.effort`（如 `xhigh`）；遇 `ErrFallbackAdminAccountTest`（Chat Completions-only 账号）自动无缝回退 `probeAdminAccountTest`；
     - [builtin_account_monitor_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/builtin_account_monitor_service_z.go)：挂载 `opts.DoNativeAPIKeyProbe = s.doNativeAPIKeyProbe` 并实现 `doNativeAPIKeyProbe` / `validateProbeBaseURL`——从 `accountRepo` 解析账号及影子凭据、校验 `base_url`、应用模型映射/代理/`ApplyHeaderOverrides`，默认走 Responses API 直接 POST `/v1/responses`（含 `stream: true`、`store: false`、`instructions`、`reasoning.effort` 与真实 `prompt`），且**不伪造 `codex-tui` UA/`originator`**（防止上游也是 `sub2api`/`sub2api-z` 时被误判为官方 Codex CLI 而跳过非原生请求合成），出错时对 API Key 脱敏；对关闭 Responses API 的账号返回 `ErrFallbackAdminAccountTest`。
  2. **同步修复 `/api/v1/admin/accounts/:id/test` Responses 载荷忽略自定义 `prompt`**：
     - [account_test_service.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_test_service.go)：在 `testOpenAIAccountConnection` 改调 `createOpenAITestPayloadWithPrompt(upstreamTestModelID, isOAuth, prompt)`，入参 `prompt` 非空时真实填入 `input[0].content[0].text`（非 OAuth 账号同时使用中性 `instructions`，避免 Codex 默认指令干扰答题），留空则保持原有 `"hi"` + `openai.DefaultInstructions` 行为不变。
  3. **单元测试与版本文档**：
     - [healthy_groups_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/healthy_groups_z_test.go)：新增 `TestBuiltinProbeUsesNativeAPIKeyTransportAndFallback`（覆盖原生 API Key 探针透传 `prompt`/`reasoning`/`instructions` 并判 `pass`，以及 `ErrFallbackAdminAccountTest` 回退路径）；
     - [builtin_account_monitor_service_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/builtin_account_monitor_service_z_test.go)：新增 `TestBuiltinAccountMonitorNativeAPIKeyProbe`（断言 URL、代理、模型映射、真实 `prompt`、`reasoning.effort=xhigh`、不伪造 Codex UA/`originator` 及 Chat Completions-only 回退）与 `TestCreateOpenAITestPayloadWithPrompt`；
     - 更新 [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION) 为 `0.2.32-z.17`，同步更新 [PROJECT.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/PROJECT.md)、[TASKS.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/TASKS.md)、[DEVELOPMENT_LOG.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/DEVELOPMENT_LOG.md)。
- **验证方法与结果**（本机自动化测试、竞态检查、静态检查与嵌入编译）：
  - `go test -race -count=1 ./internal/builtinmonitor/...`：**全部通过（`4.377s`）**；
  - `go test -race -tags=unit -count=1 -run "TestBuiltinAccountMonitor|TestCreateOpenAITestPayload|TestBuiltinMonitorNativeOAuthProbe|TestAccountTestService_OpenAI" ./internal/service/...`：**全部通过（`3.745s`）**；
  - `go vet ./internal/builtinmonitor/... ./internal/service/...`：**通过（0 警告）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**编译通过**；
  - 注：本次纯后端改动未修改前端资源，未在真实线上号池实发探测，待部署 `v0.2.32-z.17` 后在账号检测页对独立 OpenAI API Key 账号点击「立即检测」验证。
- **版本与交付物**：提交 `main-z` 并推送 annotated tag `v0.2.32-z.17` 触发 GitHub Actions Release 构建。
- **状态**：已推送发版 `v0.2.32-z.17`。

---

## 2026-12-23 · 问题排查：独立 OpenAI API Key 账号智商检测始终返回 `"hi"` 回复（`Hey! What are we working on today?`）

- **用户问题**：将自有号池以独立 OpenAI API Key 账号（`OpenAI Key / API`）接入后，执行 `tibo探针` 等智商检测每次都判「降智 · 回答不符合预期」，实际回复始终是对 `"hi"` 的问候（`Hey! What are we working on today?`）。
- **根因定位**（只读源码核对）：
  1. `builtinmonitor` 在 [probe.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/probe.go#L24-L26) 对独立 OpenAI API Key 账号（非 OAuth、非「供应商」通道）走 [probeAdminAccountTest](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/apikey_accounts.go#L193-L230)，向本机 `POST /api/v1/admin/accounts/:id/test` 发送 `{"model_id": c.Model, "prompt": prompt}`（且未传递策略中的 `reasoning.effort`）；
  2. 原版宿主与 `sub2api-z` 的 [testOpenAIAccountConnection](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_test_service.go#L892-L992) 仅在图片模型或非 Responses API（Chat Completions）分支使用了入参 `prompt`；走默认 OpenAI Responses API 时（第 988 行）调用 `createOpenAITestPayload(upstreamTestModelID, isOAuth)`，未传入 `prompt`；
  3. [createOpenAITestPayload](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_test_service.go#L2883-L2909) 写死了 `"text": "hi"`（第 2892 行）与 `"instructions": openai.DefaultInstructions`（第 2906 行），导致题库 `prompt` 被完全丢弃，上游实际收到的是带 Codex 默认指令的 `"hi"`，因而正常回复 `"Hey! What are we working on today?"`，被判「回答不符合预期 · 降智」。
  4. 同源独立插件 `account-monitor` 的 [apikey_accounts.go](file:///Users/zlux/subPlugin/sub2api/plugins/account-monitor/internal/monitor/apikey_accounts.go#L193-L230) 同样走 `/admin/accounts/:id/test`，受同一上游限制影响；而 OAuth 账号（`doNativeOAuthProbe`）与「供应商」/「本站 Key」均直连 `/responses` 发送完整 `prompt` 与 `reasoning`，不受影响。
- **改动**：仅记录本次排查与待办，未修改业务源码、版本或构建产物。
- **验证方法与结果**：源码逐行核对确认根因；未执行测试或编译。
- **状态**：根因已确认，待用户确认后可在 `sub2api-z` 中同时为独立 OpenAI API Key 补齐进程内原生探针（携带真实 `prompt`/`instructions`/`reasoning.effort`）并修复 `createOpenAITestPayload` 支持传入自定义 `prompt`。

---

## 2026-12-23 · `v0.2.32-z.16` 调整「规范日报」默认预设为 Pro/Plus 总数 + 降智 + 今日产出

- **需求**：用户要求「规范日报」默认预设严格对齐管理层格式，仅展示 `Pro号`（总数）与 `（降智Pro号）`、`Plus号`（总数）与 `（降智Plus号）` 及 `今日产出`（自定义变量仍保留 `正常Pro号`/`正常Plus号` 供随时增补）。
- **具体改动与涉及文件**：
  - [account_lifecycle_wecom_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_wecom_z.go)：将 `standard_brief` 预设精简为 `Pro号：**{{pro_total_count}}**（降智Pro号：<font color="warning">{{pro_degraded_count}}</font>）`、`Plus号：**{{plus_total_count}}**（降智Plus号：<font color="warning">{{plus_degraded_count}}</font>）` 与 `今日产出：<font color="info">**{{today_standard_cost}}**</font>`；
  - [account_lifecycle_service_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_service_z_test.go)：同步更新 `standard_brief` 断言；
  - [zh/admin/accountLifecycle.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/accountLifecycle.ts)、[en/admin/accountLifecycle.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/accountLifecycle.ts)：同步更新「规范日报」模式说明文案；
  - [VERSION](file:///Users/zlux/subPlugin/sub2api-z/backend/cmd/server/VERSION)、[PROJECT.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/PROJECT.md)、[TASKS.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/TASKS.md)、[DEVELOPMENT_LOG.md](file:///Users/zlux/subPlugin/sub2api-z/docs/z/DEVELOPMENT_LOG.md)：更新版本至 `0.2.32-z.16`。
- **验证方法与结果**：Go 单测 `TestWeComDailyReportConfigAndMarkdown`、前端 `pnpm run build`（含 `check:i18n` + `vue-tsc -b` + `vite build`）与 `go build -tags embed -o /dev/null ./cmd/server` 全部通过；未做真实浏览器与线上企微群实发验证。
- **版本与交付物**：提交 `main-z` 并推送 annotated tag `v0.2.32-z.16` 触发 GitHub Actions Release。
- **状态**：已推送发版 `v0.2.32-z.16`。

---

## 2026-12-23 · 企微日报新增「规范日报」预设及 Pro/Plus 正常与降智、今日产出变量

- **需求**：用户需要给管理层看精简规范日报，只保留「正常Pro号、（降智Pro号）、正常Plus号、降智Plus号、今日产出」（不含 Free 号与报错明细），并同步将相关计数补入自定义模版变量防止后续返工。
- **具体改动与涉及文件**：
  1. **后端按套餐拆分正常/降智与今日实时产出**（[account_lifecycle_repo_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/account_lifecycle_repo_z.go)）：
     - 在 `GetWeComDailyReportData` 中新增今日实时产出查询（`Asia/Shanghai` 当日 `00:00` 至今实时汇总 `usage_logs` 的 `total_cost` / `actual_cost`，并与 `account_lifecycle_daily_stats` 当日值取 `MAX` 防日志裁剪回退）；
     - 复用既有 `plan_type × monitor_status` 分组查询，按 `pro100`/`pro200`/`pro500` 合并统计 `ProTotalCount`、`ProNormalCount`、`ProDegradedCount`（含 `degraded` 与 `mild_degraded`），按 `plus` 统计 `PlusTotalCount`、`PlusNormalCount`、`PlusDegradedCount`。
  2. **企微模版预设与变量池扩展**（[account_lifecycle_wecom_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_wecom_z.go)、[account_lifecycle_service_z_test.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_service_z_test.go)）：
     - 新增 `standard_brief`（「规范日报」）预设模版：以 `Pro号：{{pro_total_count}}（正常 {{pro_normal_count}} · 降智 {{pro_degraded_count}}）`、`Plus号：{{plus_total_count}}（正常 {{plus_normal_count}} · 降智 {{plus_degraded_count}}）` 与 `今日产出：{{today_standard_cost}}` 呈现（总数为首、同时列出正常与降智拆分，不含 Free 号、邮箱与报错块）；
     - 在 `WeComAvailableTemplateVars` 与 `BuildWeComTemplateVars` 中新增 9 个可点击插入变量：`today_date`（今日日期）、`today_standard_cost`（今日产出）、`today_user_cost`（今日实扣）、`pro_normal_count`（正常Pro号）、`pro_degraded_count`（降智Pro号）、`pro_total_count`（Pro总数）、`plus_normal_count`（正常Plus号）、`plus_degraded_count`（降智Plus号）、`plus_total_count`（Plus总数）；
     - 扩充 `TestWeComDailyReportConfigAndMarkdown` 覆盖 `standard_brief` 渲染与新变量自定义替换。
  3. **前端企微日报弹窗与中英双语 i18n**（[AccountLifecycleWeComModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/AccountLifecycleWeComModal.vue)、[accountLifecycle.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/api/admin/accountLifecycle.ts)、[zh/admin/accountLifecycle.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/zh/admin/accountLifecycle.ts)、[en/admin/accountLifecycle.ts](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/i18n/locales/en/admin/accountLifecycle.ts)）：
     - 模式切换栏新增「规范日报」一键选项，自定义编辑器新增「载入规范日报」按钮；
     - 预览标题在「规范日报」及引用 `{{today_*}}` 的自定义模版下自动切换为今日日期标题（`日报内容预览（{date}）`），保持精简版/详细版原有昨日预览标题不变。
- **验证方法与结果**（本机自动化测试、静态检查与前后端一体编译）：
  - `go test -v -tags unit -count=1 -run "TestWeCom|TestAccountLifecycle" ./internal/service/... ./internal/handler/admin/...`：**全部通过**；
  - `go vet ./internal/service/... ./internal/repository/... ./internal/handler/admin/...`：**通过（0 警告）**；
  - `pnpm run check:i18n` 与 `pnpm run build`（含 `vue-tsc -b` + `vite build`）：**全部通过**；
  - `pnpm exec vitest run src/views/admin/__tests__/AccountLifecycleView.spec.ts`：**通过（2/2）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体编译通过**。
- **已知限制与未验证项**：
  - 本次未在浏览器中打开弹窗实测桌面/窄屏渲染效果，也未向真实企业微信 Webhook 实发消息，待线上升级 `v0.2.32-z.15` 后实测验证。
- **版本与交付物**：
  - 更新 `backend/cmd/server/VERSION` 为 `0.2.32-z.15`，提交至 `main-z` 并推送 annotated tag `v0.2.32-z.15` 触发 GitHub Actions Release 自动构建。
- **状态**：已推送发版 `v0.2.32-z.15`。

---

## 2026-12-23 · 企微自定义日报模版变量支持范围咨询（按套餐拆分正常/降智数与今日/昨日产出）

- **需求**：用户咨询能否直接通过「日报模版 → 自定义」改写为仅包含 `Pro号`、`（降智Pro号）`、`Plus号`、`降智Plus号`、`今日产出`（不含 Free 号）的规范日报。
- **核对范围**（只读源码核查）：
  - [account_lifecycle_wecom_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_wecom_z.go)（`WeComAvailableTemplateVars`、`BuildWeComTemplateVars`、`RenderWeComTemplate`、`WeComTemplatePresets`）；
  - [account_lifecycle_repo_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/account_lifecycle_repo_z.go)（`GetWeComDailyReportData`，第 2226–2460 行）；
  - [AccountLifecycleWeComModal.vue](file:///Users/zlux/subPlugin/sub2api-z/frontend/src/components/account/AccountLifecycleWeComModal.vue) 与 [account_lifecycle_handler_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/handler/admin/account_lifecycle_handler_z.go)。
- **核心结论**：
  - 「自定义」输入框本身可直接自由增删改排版并实时预览/保存生效；
  - 但现有变量池**尚不支持**按套餐拆分正常数与降智数（SQL 已按 `plan_type × monitor_status` 分组查询，但聚合时被拆成了全池 `normal_count`/`mild_count`/`degraded_count` 与混合 `plan_breakdown`），且现有产额变量 `{{standard_cost}}` 统计的是**昨日**（而非当天实时「今日产出」）。
- **改动**：仅补充本条咨询记录，未修改业务代码、版本或构建产物。
- **验证方法与结果**：纯源码只读核对，未运行测试、编译或实际发送推送。
- **状态**：咨询完成，待用户确认具体统计口径后决定是否新增对应模板变量。

---

## 2026-12-23 · 账号收益/生命周期/降智恢复与用户日消耗数据库表及 SQL 查询咨询

- **需求**：用户咨询账号每日产生收益、账号注册、账号订阅、账号升级时间、账号降智时间、账号恢复时间、平台用户每日消耗费用分别关联哪些数据库表以及如何查询。
- **核对范围**（只读源码与迁移核查）：
  - 官方表结构：[account.go](file:///Users/zlux/subPlugin/sub2api-z/backend/ent/schema/account.go)、[usage_log.go](file:///Users/zlux/subPlugin/sub2api-z/backend/ent/schema/usage_log.go)、[user.go](file:///Users/zlux/subPlugin/sub2api-z/backend/ent/schema/user.go)、[user_subscription.go](file:///Users/zlux/subPlugin/sub2api-z/backend/ent/schema/user_subscription.go)、[payment_order.go](file:///Users/zlux/subPlugin/sub2api-z/backend/ent/schema/payment_order.go)、[034_usage_dashboard_aggregation_tables.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/034_usage_dashboard_aggregation_tables.sql)、[107_add_account_cost_to_dashboard_tables.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/107_add_account_cost_to_dashboard_tables.sql)、[222_group_usage_daily_rollups.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/222_group_usage_daily_rollups.sql)；
  - 二开生命周期与监控表：[255_account_lifecycle.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/255_account_lifecycle.sql)、[256_account_monitor.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/256_account_monitor.sql)、[account_lifecycle_repo_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/repository/account_lifecycle_repo_z.go)、[account_lifecycle_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/account_lifecycle_service_z.go)、[builtin_account_monitor_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/builtin_account_monitor_service_z.go)、[builtin_runtime_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/builtin_runtime_z.go)、[sync.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/sync.go)。
- **改动**：仅补充本条咨询记录，未修改任何代码、版本或产物。
- **验证方法与结果**：源码与 SQL 迁移只读核对，未连接线上数据库实跑 SQL。
- **状态**：咨询完成。

---

## 2026-12-23 · 另一台已有旧插件服务器升级 `sub2api-z` `v0.2.32-z.14` 迁移方案咨询

- **需求**：用户咨询另一台已部署原版 `sub2api` + 旧插件（`local.account-monitor`）的服务器如何平滑升级到当前 `sub2api-z`（`v0.2.32-z.14`）。
- **核对范围**：只读核查 [builtin_account_monitor_service_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/builtin_account_monitor_service_z.go)（`loadOrSeedConfig` 首次启动自动解密承接 `sub2api_plugin_installations` 配置）、[builtin_runtime_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/builtinmonitor/builtin_runtime_z.go)（`watchBuiltinLoops` 旧插件冲突保护与停用后 10 秒自动接管）、[plugin_manager_legacy_export_z.go](file:///Users/zlux/subPlugin/sub2api-z/backend/internal/service/plugin_manager_legacy_export_z.go)（进程内共享 `plugin:kv:v1:local.account-monitor:*` Redis KV）、[257_builtin_account_monitor.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/257_builtin_account_monitor.sql)、[254_backfill_codex_fingerprint_default_full.sql](file:///Users/zlux/subPlugin/sub2api-z/backend/migrations/254_backfill_codex_fingerprint_default_full.sql)、[deploy/sub2api.service](file:///Users/zlux/subPlugin/sub2api-z/deploy/sub2api.service)、[.github/release-tools/release_matrix.py](file:///Users/zlux/subPlugin/sub2api-z/.github/release-tools/release_matrix.py) 及 [.github/release-tools/release-images.sh](file:///Users/zlux/subPlugin/sub2api-z/.github/release-tools/release-images.sh)，并补充本地二进制 + systemd + 1Panel OpenResty 替换命令与自定义菜单清理步骤。
- **改动**：仅补充本条咨询记录，未修改任何源码、版本或产物。
- **验证方法与结果**：纯源码与发布脚本只读核对，未运行测试、编译或远程操作用户服务器。
- **状态**：咨询完成，待用户按步骤在目标服务器执行升级。

---

## 2026-12-23 · `v0.2.32-z.14` 落地后七方全链路对比复审（指纹 / `session_id` / 并发子代理可优化清单）

- **需求**：在 `v0.2.32-z.14`（Z-08）正式发版后，再次以源码为据，将当前 `sub2api-z`（`b49cec5ef`）与官方 `sub2api`（`dfbcf17e2`）、`sub2api-zuchengchen`（`41863ade5`）、`sub2api-ranxi2001`（`a2697cc`）、官方 `codex-rs`（`0519eb6`）、朋友的 `rust-g`（`sub2api-rust-gateway-v0.2.30`）及 `codex-proxy-rs`（`e9254ba`）做指纹、`session_id` 与并发子代理横向对比，梳理仍然值得优化的增量项。
- **核心发现（相对 `v0.2.32-z.14` 仍存在的真实可优化点）**：
  1. **P0 · WS Ingress 账号并发槽位零等待直接 1013**：`openai_gateway_handler.go:3572-3590`（首轮建连）、`3798-3810`（后续 turn）、`3998-4006`（同号重试）均只调一次 `TryAcquireAccountSlot`，满并发即回 `1013 Try Again Later`；而官方 `codex-rs` 默认 `max_concurrent_threads_per_session = 4`（父+3 并发子代理）且每子代理开独立 WS 连接共用根 `session-id`，账号并发设为 2~3 时易频繁断连/掉回 HTTP 冷却 5m。可借鉴 `ranxi2001` 的异步等槽（`admitOpenAIWSTurn`）与 `zuchengchen` 的队满重选（`acquireOpenAIAccountSlotWithQueueReselection`）。
  2. **P0 · 并发子代理突发 429 缓冲与 WS 边缘退避**：`sub2api-z` 尚未移植 `zuchengchen` 的瞬时 429 软缓冲（`ratelimit_openai_429.go`、`openai_same_account_retry.go`）及细粒度 WS 边缘退避（`openai_ws_edge_backoff.go`、`openai_ws_pool_preconnect.go`）。
  3. **P0 · `openAICodexTurnStateSeed` 仅读 HTTP 请求头**：`openai_codex_turn_state.go:40-49` 仅读 `extractClientSessionID(c.Request.Header)`；当上游反代/中继剥离请求头、会话 ID 仅存在于 `client_metadata` / `x-codex-turn-metadata` 时，`seed` 为空会导致跨号 `turn-state` 守卫（`guardOpenAICodexTurnStatePayload`）静默跳过。建议复用 `collectCodexTurnEvidence` 统一优先级。
  4. **P1 · HTTP `zstd` 请求压缩默认关闭 & 常规版 `accept-encoding: zstd,gzip` 门控**：`openai_codex_request_compression.go`（zstd level 3）已实现但 `account.go:2694-2700` 默认关闭；`http_upstream_codex_z.go:29` 的 `appendCodexResponseEncoding` 仅对 `source-build` 生效。
  5. **P1 · 粘性会话并发 CAS 保护 + 非 `codex-auto-review` 子代理父亲和 + Guardian 协议细节**：`openai_sticky_compat.go` 缺 `ranxi2001` 式 Redis CAS（防等槽后覆写并发切号结果）；`openai_guardian_affinity.go:29` 仅覆盖 `codex-auto-review`；官方 `codex-rs` 的 Guardian 子代理还发送 `x-codex-guardian: reviewer|classifier` 且不发 `x-codex-routing-hint`（`openai_routing_hint.go` 当前对全部 OAuth 请求无差别写入）。
  6. **P2 · 长期演进储备**：按 `(account_id, proxy_url)` 严格隔离的 CF/`__oailb` Cookie Jar（对齐 `codex-rs` `chatgpt_cloudflare_cookies.rs`）；升级超过 `0.166.0` 黄金库时放行 `x-codex-installation-id` 头；按需移植 `zuchengchen` 的 `openai_ws_delta_chain` 与 `compat_cc2_`、以及 `ranxi2001` 的分组禁子代理 / 本地 OAuth RPM 预检。
  7. **已验证无需重复投入项**：`rust-g` 的按账号+代理隔离连接池在 `sub2api-z` 的 `DoHTTP1`（单请求独立 TCP+TLS）及 `H2Pool`（池键含 `accountID|proxyURL|target` 且业务请求独立池）中已天然满足；Go `x/net/proxy.SOCKS5` 已默认远端解析 DNS；`deriveCodexIdentityCompositeValue` 已覆盖 `guardian:<uuid>` 复合缓存键。
- **改动**：仅更新 `docs/z/DEVELOPMENT_LOG.md` 与 `docs/z/TASKS.md`；未修改任何业务源码、版本或构建产物。
- **验证方法与结果**：7 个本地仓库并行只读源码审计 + `sub2api-z` 关键文件逐行交叉核验；未执行测试、编译或线上网络抓包。
- **状态**：对比复审完成，待用户确认是否优先实施 P0/P1 优化项；未发版。

---

## 2026-12-23 · `v0.2.32-z.14` 补齐 4 项指纹与并发子代理接线缺口并合并 Z-08 正式发版

- **需求**：在 `v0.2.32-z.14` 发版前补齐八方源码比对新发现的 4 项真实接线缺口，与工作区既有 Z-08 六项加固合并提交并推送 annotated tag `v0.2.32-z.14` 触发 Release 构建。
- **具体改动与涉及文件**：
  1. **补齐 `guardOpenAICodexTurnStatePayload` 3 处跨账号守卫挂载**（防并发子代理或 WS 回退切号时把旧号的 `client_metadata["x-codex-turn-state"]` 带给新号）：
     - `backend/internal/service/openai_ws_forwarder_support.go`：新增 `applyOpenAIWSNativeTurnState` 与 `applyOpenAIWSNativeTurnStateForAccount`（写入帧内 `client_metadata.x-codex-turn-state` 并调用 `guardOpenAICodexTurnStatePayload`）；
     - `backend/internal/service/openai_gateway_forward.go`、`backend/internal/service/openai_gateway_passthrough.go`：在构造上游 HTTP 请求前调用 `guardOpenAICodexTurnStatePayload`。
  2. **补齐绑定代理 Fail-Closed 漏掉的 3 个 OpenAI OAuth 入口**：
     - `backend/internal/service/openai_ws_v2_passthrough_adapter.go`（WS v2 透传）、`backend/internal/service/openai_ws_http_bridge.go`（WS->HTTP 桥接）、`backend/internal/service/openai_codex_models_service.go`（`/backend-api/codex/models`）均改为调用 `account.BoundOpenAIProxyURL()`。
  3. **WS Ingress 与 WS v2 透传彻底移除握手头 `x-codex-turn-state`**：
     - `backend/internal/service/openai_ws_forwarder_ingress.go`、`backend/internal/service/openai_ws_v2_passthrough_adapter.go`：对 Codex 协议/原生客户端启用 `nativeTurnState`，在首轮与后续轮 `wsHeaders`/`updatedHeaders` 剥离 `x-codex-turn-state` 握手头，改由 `applyOpenAIWSNativeTurnStateForAccount` 在帧内 `client_metadata` 注入与归属守卫；同步更新 `backend/internal/service/openai_ws_forwarder_ingress_session_test.go`。
  4. **同步 `openai_ws_execution_scope.go` 至统一元数据优先级**：
     - `backend/internal/service/openai_ws_execution_scope.go`、`backend/internal/service/openai_ws_execution_scope_test.go`：对齐 `zuchengchen` 的 `collectCodexTurnEvidence` 统一优先级（内嵌 `turn-metadata` > 扁平 `client_metadata` > 请求头），过滤 `codex_anonymous_http_session`，不再把单独的 `x-codex-window-id` 当作 `thread_id`，并补充 `openAIWSLocalStateScope`。
  5. **测试与发版文件**：
     - `backend/internal/service/openai_codex_fingerprint_hardening_z_test.go`：新增 `TestCodexTurnStatePayloadGuardAndWSNativeRelocation` 覆盖 HTTP 转发、HTTP 透传与 WS 原生帧的跨号 `turn-state` 剥离与保留断言；
     - `backend/cmd/server/VERSION` 更新为 `0.2.32-z.14`，同步更新 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md`。
- **验证方法与结果**（本机自动化测试、静态检查与前后端一体编译）：
  - `go test -v -tags unit -count=1 -run "TestCodexTurnStatePayloadGuardAndWSNativeRelocation|TestResolveOpenAIWSExecutionScope|TestResolveOpenAIWSClientThreadID|TestResolveOpenAIWSExecutionLane|TestOpenAICodexTurnState|TestGuardOpenAICodexTurnState|TestOpenAIPrivacyService_UsesCodexUAAndDropsBrowserHeaders|TestOpenAIOAuthService_EnrichRefreshThrottle24h|TestBuiltinMonitorNativeOAuthProbe_MatchesCodexHTTPWireShape|TestOpenAIBoundProxyGuard_FailClosed|TestCodexRefreshReasonAndWSWireHooks|TestForwardOpenAIWSV2|TestBuiltinModeBlocksLegacyOAuthRoutes|TestCodexDeviceProfile|TestCodexWire|TestCodexRequestSynth|TestCodexWSFrame|TestOpenAICodexFingerprint|TestOpenAIOAuth401Recovery" ./internal/service/... ./internal/builtinmonitor/...`：**全部通过**；
  - `go vet ./cmd/server/... ./internal/service/... ./internal/repository/... ./internal/builtinmonitor/...`：**通过（0 警告）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体单二进制编译通过**。
- **已知限制与未验证项**：
  - 沙盒环境限制本地 `127.0.0.1` 环回端口拨号，`openai_ws_forwarder_ingress_session_test.go` 中依赖本地 `httptest.NewServer` 真 WS 建连的用例未在沙盒中运行（已由 `go test` 编译通过并由无网络依赖的 `TestCodexTurnStatePayloadGuardAndWSNativeRelocation` 与 `TestForwardOpenAIWSV2_CodexOAuthRelocatesTurnStateAndLaneMetadata` 验证核心逻辑）；
  - 未做真机/线上运行验证，待 GitHub Actions 发布 `v0.2.32-z.14` 产物后线上升级验证。
- **版本与交付物**：
  - 提交 `main-z` 并推送 annotated tag `v0.2.32-z.14` 至 `origin`，触发 GitHub Actions Release 自动发布二进制包与 GHCR 镜像（`ghcr.io/zluxyao/sub2api:0.2.32-z.14` / `latest`）。

---

## 2026-12-23 · 再次执行指纹 / session_id / 并发子代理静态对比：复核旧结论并发现 `x-codex-installation-id` 头判断偏差

- **需求**：用户再次要求把当前 `sub2api-z` 与工作区其他 Sub2API 版本、官方 `codex-rs`、朋友的网关-g 套件、`codex-proxy-rs` 做指纹、`session_id` 与并发子代理对比。
- **核对范围**（全部只读）：`../codex/codex-rs`（`0519eb6`）`core/src/{client,responses_metadata,codex_delegate}.rs`、`codex-api/src/requests/headers.rs`、`codex-api/src/endpoint/responses.rs`、`protocol/src/{session_id,thread_id}.rs`、`http-client/src/{openai_endpoints,chatgpt_hosts}.rs`、`core/tests/suite/{client,runtime_auth}.rs`；`../sub2api`（`dfbcf17e2`，`v0.2.30-54`）；`../sub2api-ranxi2001`（`a2697cc`）；`../sub2api-zuchengchen`（`41863ade5`）；`../rust-g/sub2api-rust-gateway-v0.2.30/` README、`rust-tls-bridge.patch`、`codex-tls-bridge/src/main.rs`；`../codex-proxy-rs`（`e9254ba`）`src/{codex,server,openai}.rs`；`sub2api-z`（`v0.2.32-z.13` + 工作区未提交 Z-08）`backend/internal/service/` 相关文件。
- **本次新发现（与本日志前两条记录的结论不同，需按此修正认知）**：
  1. **官方在 OAuth 登录且目标为 OpenAI 自有域名时确实发送 `x-codex-installation-id` HTTP 头**。`core/src/client.rs:3253-3272` 的 `add_responses_installation_id` 在 `is_openai_api_url(destination)` 为真且带 `Authorization` 时插入该头（HTTP 路径 `client.rs:2367,2425-2430`；WS 握手 `client.rs:1763-1765`）；`http-client/src/openai_endpoints.rs` 把 `chatgpt.com` 列为受支持主机；`core/tests/suite/runtime_auth.rs:49-107` 用 `header(INSTALLATION_HEADER, ID)` 断言 `chatgpt.com/backend-api/codex/responses` 请求必须带该头（未登录请求则断言不带）。`core/tests/suite/client.rs:2156` 断言为 `None` 的用例把 `base_url` 指向本地 mock（`127.0.0.1`），不适用于 `chatgpt.com`。
  2. **`sub2api-z` 与网关-g 补丁都把它当作「官方从不发送」的头删除**：`openai_codex_identity.go:296-318` 注释称「官方仅作为 `client_metadata` 键发送，从不作为 HTTP 头」并列入 `codexHTTPNonOfficialHeaders` / `codexWSNonOfficialHeaders`，`projectCodexOutboundHeaders` 在 `openai_gateway_forward.go:1880`、`openai_gateway_passthrough.go:737`、`openai_ws_forwarder_v2.go:187`、`openai_ws_forwarder_payload.go:225` 生效；`rust-tls-bridge.patch` 第 3503-3521 行同样列入删除名单。该注释与官方源码不符，实际效果是出站请求少一个官方会发的头。
  3. **`sub2api-z` 与 `sub2api-zuchengchen` 的 Codex 指纹/会话/turn 系列 10 个文件逐字节相同**（`openai_codex_fingerprint{,_convergence}.go`、`openai_codex_identity.go`、`openai_codex_account_identity.go`、`codex_session_identity.go`、`openai_codex_turn_{identity,metadata}.go`、`openai_codex_wire_metadata.go`、`codex_device_profile.go`、`openai_codex_frame.go`），与 `sub2api-z` 提交 `9785eddab`「port Codex identity convergence…」的移植记录一致。
  4. **官方 `sub2api` 与 `sub2api-ranxi2001` 的 `openai_codex_fingerprint.go` 逐字节相同**；两者 `codexFingerprintModeFromExtra` 缺省为 `off`，`full` 模式把 `session_id` 与 `thread_id` 都收敛为同一账号级值；出站仍写下划线 `session_id` / `conversation_id`（`openai_gateway_forward.go:1644-1652`）。
  5. **官方 `codex-rs` 根线程与全部子代理共用同一 `session-id`**：`core/src/session/session.rs:737-740` 的 `session_id()` 返回 `services.agent_control.identity()`（共享身份），子代理在 `codex_delegate.rs` 只继承 `parent_thread_id` / `forked_from_thread_id` / `originator`，各自新建 `thread-id`；`client.rs:888-893` 对非根代理直接用 `metadata.session_id`，根线程用 session 派生的 cache key。此点与本日志「八方对比」条目的结论一致，本次补充了源码位置。
- **其余结论（与前两条记录一致，本次未推翻）**：`sub2api-z` 默认 `full` 收敛（`openai_codex_fingerprint.go:129-141`）；`session-id` / `thread-id` / `x-client-request-id` 统一映射为确定性 UUIDv7；WS 抢占按 `thread_id + lane` 作用域（`openai_ws_execution_scope.go:145-156`），兄弟子代理不会互相取消；`codex-proxy-rs` 每个进程只生成一个 `conversation_id` 供所有请求复用（`src/server.rs:50,112,135`），并发送下划线 `session_id`（`src/codex.rs:94-100`）；网关-g 的 Rust 桥只负责 TLS/H2 与 `(账号, 代理)` 连接池隔离（`codex-tls-bridge/src/main.rs:59-125,302-330`），业务身份由补丁版 sub2api 负责。
- **改动**：仅更新本文件与 `TASKS.md`；未修改业务源码、版本或构建产物。
- **验证方法与结果**：本地源码只读检查与跨仓库 `diff`；未运行测试或构建，未访问内部网站，未做网络/线上指纹实测。第 1、2 项依据官方仓库自带测试断言与源码，未在真实账号上抓包确认。
- **已知限制**：本地 `../codex` 为浅克隆（仅 1 个提交 `0519eb6`），无法查提交历史，因此 `x-codex-installation-id` 头在官方仓库中何时引入、是否长期保留未能确认；`openai_codex_identity.go` 注释引用的官方提交 `f4e18a95bb` 在本地不存在，其引用的 `responses_metadata.rs:325-334` 在当前 HEAD 上已是 `CodexResponsesMetadata::new` 构造函数而非 `client_metadata` 构造，注释的行号已过时。`sub2api-z` 工作区另有未提交 Z-08 改动，当前 VERSION 仍为 `0.2.32-z.13`。
- **状态**：对比咨询完成；是否修正 `codexHTTPNonOfficialHeaders` / `codexWSNonOfficialHeaders` 名单待用户决定；未发版。

---

## 2026-12-23 · Codex 指纹、session_id 与并发子代理静态对比咨询

- **需求**：比较当前 `sub2api-z` 与工作区其他 Sub2API 版本、官方 `codex-rs`、朋友提供的 gateway-g 套件和 `codex-proxy-rs`，聚焦网络/应用指纹、会话标识与并发子代理。
- **核对范围**：只读检查 `sub2api-z/backend/internal/service/` 身份/会话/turn-state/WS 转发代码；`../sub2api/`（v0.2.30，官方镜像）；`../sub2api-zuchengchen/`（v0.2.29.8）；`../rust-g/sub2api-rust-gateway-v0.2.30/` 的说明与 `codex-tls-bridge/src/main.rs`；`../codex-proxy-rs/src/{server,codex,openai}.rs`；`../codex/codex-rs/{core/src/client.rs,core/src/responses_metadata.rs,protocol/src/{session_id,thread_id}.rs,core/src/session/multi_agents.rs}`。
- **结论**：官方 CLI 使用 UUIDv7 `SessionId`/`ThreadId`，会话亲和、父线程/子代理标签与 turn 元数据分层传递，并有按 session 配置的并发上限。当前 `sub2api-z` 默认 `full` 收敛身份，按 API Key + OAuth 账号域对 session/thread/turn/prompt-cache 等做确定性隔离；保留父子线程拓扑，按执行作用域隔离 WS 连接与 turn-state，具有代理转发和 failover 能力，但它是网关，不负责启动 Codex CLI 式子代理。gateway-g 的 Rust bridge 主要提供 reqwest/rustls/H2 和 `(account, proxy)` 连接池隔离，业务身份仍由补丁版旧 Sub2API 负责；文档里的 JA4 与线上行为本次没有独立复测。`codex-proxy-rs` 对每个服务进程只生成一个 `conversation_id`，供所有请求的 `prompt_cache_key`、`x-client-request-id` 和 `session_id` 复用，且没有 thread/parent/subagent 投影或并发会话状态隔离；它也使用 reqwest/rustls，但未见 Codex 专用传输画像或对应黄金测试，因此不能据源码断定其 JA4 与 gateway-g 相同或不同。
- **改动**：仅更新本文件与 `TASKS.md` 的交接记录；未修改业务源码、版本或构建产物。
- **验证**：本地源码与版本文件只读检查；未运行测试或构建，未访问用户提到的内部 URL，未进行线上/网络指纹实测。
- **限制**：官方 CLI 请求行为以工作区当前 `codex-rs` 源码为准；多个 Sub2API 版本存在独立分支差异，gateway-g 的 JA4 文档值及生产连接行为不代表本次实测。`sub2api-z` 工作区另有未提交 Z-08 改动，当前 VERSION 仍为 `0.2.32-z.13`。
- **状态**：对比咨询完成；未发版。

---

## 2026-12-23 · 八方全链路指纹与 `session_id` / 并发子代理源码深度对比（咨询分析）

- **需求**：以官方 `codex-rs`（`0519eb6`）为基准，横向对比 `sub2api-z`（`v0.2.32-z.13` + 待发版 Z-08）、官方 `sub2api`（`dfbcf17e2`）、`sub2api-zuchengchen`（`41863ade5`）、`sub2api-ranxi2001`（`a2697cc`）、`vm2api`（`f51f6a866`）、朋友的 `rust-g`（`sub2api-rust-gateway-v0.2.30`）与 `codex-proxy-rs`（`e9254ba`）的全链路指纹，以及 `session_id` 与并发子代理机制。
- **具体改动与涉及文件**：
  - 仅执行全仓只读源码比对与文档登记，未修改 `sub2api-z` 业务源码或版本号；
  - 同步更新 `docs/z/DEVELOPMENT_LOG.md` 与 `docs/z/TASKS.md`，登记本次新发现的 5 处 `sub2api-z` 接线缺口与并发子代理注意事项。
- **核心发现（针对 `sub2api-z`）**：
  1. **官方 `codex-rs` 并发子代理基准**：父线程与全部子代理（含嵌套深度 2+）**共用根线程 UUIDv7 作为 `session-id`（及 `prompt_cache_key`）**，每个子代理各自生成独立 UUIDv7 `thread-id` / `x-client-request-id` / `x-codex-window-id`（`<subagent_tid>:0`），携带 `x-codex-parent-thread-id` 与 `x-openai-subagent`（`collab_spawn`/`review`/`compact`/`memory_consolidation`/`guardian`），`x-codex-turn-state` 严格按每线程每轮独立（WS 永不放握手头，仅放 `client_metadata`）；每个并发子代理开启**独立 WS 连接**（单连接 1-permit 信号量，不复用 socket），默认 `agent_max_threads=6` / `max_concurrent_threads_per_session=4`。
  2. **`sub2api-z` 综合定位**：在全部 7 个代理/网关实现中，`sub2api-z`（含 Z-08）与 `sub2api-zuchengchen` 同属**第一梯队**，是唯二完整对齐 `codex-rs` 传输指纹（`openssl36`/`rustls`+自定义 H1/H2/HPACK/WS+deflate）、UUIDv7 时间戳保形、统一 `session`/`thread`/`prompt-cache`/`parent-thread-id` 同域改写、按 `thread_id+lane` 隔离并发子代理 WS 抢占与按 `(seed, stateBlob)` 隔离 `turn_state` 归属的实现；且 Z-08 在 Privacy UA、内置探针与 Fail-Closed 守卫上进一步补强。
  3. **本次新核查出 `sub2api-z` 的 5 处具体缺口（建议在 `v0.2.32-z.14` 发版前或后续顺手补齐）**：
     - `guardOpenAICodexTurnStatePayload`（`backend/internal/service/openai_codex_turn_state.go:168`）已移植但**未接线**（`zuchengchen` 已接入 `openai_ws_forwarder_support.go:58`、`openai_gateway_forward.go:2240`、`openai_gateway_passthrough.go:727`），导致跨账号故障转移时请求体 `client_metadata["x-codex-turn-state"]` 未被剥离；
     - Z-08 绑定代理 Fail-Closed 漏掉 `openai_ws_v2_passthrough_adapter.go:878`、`openai_ws_http_bridge.go:619`、`openai_codex_models_service.go:2005`（及次要入口）仍直调 `account.Proxy.URL()`；
     - WS Ingress（`openai_ws_forwarder_ingress.go:954-979,1110-1115`）在默认 `full` 模式下仍可能将 `x-codex-turn-state` 写入 WS Upgrade 握手头（`relocateCodexWSTurnState` 仅接在 `forwardOpenAIWSV2`）；
     - `openai_ws_execution_scope.go` 仍停留在官方旧版优先级（尚未同步 `zuchengchen` 统一的 `collectCodexTurnEvidence` 优先级与 `codex_anonymous_http_session` 过滤）；
     - 并发子代理的运营注意：WS Ingress 在 `account.Concurrency` 满额时 `TryAcquireAccountSlot` **不等待直接回 `1013 Try Again Later`**（`openai_gateway_handler.go:3577-3590`），若账号并发上限设为 2、客户端并发拉起父线程+3 子代理会直接触发 1013；且若未来有客户端/子代理未共用 `session-id`（仅带 `x-codex-parent-thread-id`），`WithOpenAIGuardianParentAffinity` 当前仅对 `codex-auto-review` 生效，其他模型会散落到不同账号并产生孤儿 `parent_thread_id`。
  4. **关于 `x-codex-installation-id` 请求头的版本真相核验**：查验 `backend/internal/pkg/codexwire/testdata/golden/0.166.0/`（`2026-10-30` 真机代理拦截 `chatgpt.com` 录包）确认 `0.166.0` 确实**不发** `x-codex-installation-id` HTTP/WS 头（仅放 `client_metadata`），而 `codex-rs` HEAD（`0519eb6`，`2026-12-20`，`client.rs:3253-3272` / `runtime_auth.rs:49-107`）已新增在请求 OpenAI 官方域名且带 `Authorization` 时发送该头。结论：**锁定 `0.166.0` 身份期间须继续剥离该头以保版本自洽；未来升级新版黄金版本库时必须将其移出 `codexHTTPNonOfficialHeaders`/`codexWSNonOfficialHeaders` 并随头发送**。
- **验证方法与结果**：纯源码只读审阅与 `diff`/`grep` 交叉核验，未修改代码、未运行测试或构建。
- **已知限制**：`vm2api` 闭源内核 `kin-codex-kernel` 仅审计了开源网关侧契约与直连 `codex_ws.rs`；`rust-g` 已审计完整打包的 `codex-tls-bridge/src/main.rs` 与 `sub2api/rust-tls-bridge.patch`。

---

## 2026-12-23 · Z-08 Codex 指纹 P0/P1 六项加固落地（待发版 `v0.2.32-z.14`）

- **需求**：针对六方源码比对发现的指纹缺口与抗风控短板，在 `sub2api-z` 中最小侵入落地 P0 + P1 + 封堵旧 OAuth 入口共 6 项加固。
- **具体改动与涉及文件**：
  1. **隐私/账号补全接口消除 `req/v3` UA 暴露 + 24h 刷新节流**：
     - `backend/internal/service/openai_privacy_service.go`：新增 `resolveCodexPrivacyUserAgent(ctx)`（优先取 ctx 中的账号设备画像 UA，回退 `codexWebCanonicalUserAgent()`），在 `disableOpenAITraining`、`fetchChatGPTAccountInfo`、`fetchChatGPTSubscriptionExpiresAt` 显式设置 `User-Agent` 并移除浏览器 `Origin`/`Referer`/`Accept`/`sec-fetch-*` 头；
     - `backend/internal/service/openai_oauth_service.go`：新增 `enrichThrottle`（按 `chatgpt_account_id|chatgpt_user_id` 24 小时节流），`ExchangeCode` 始终立即补全并登记时间，常规 `RefreshTokenWithClientID` 在 `PlanType` 已知且 24h 内跳过重复调用；同步记录 `last_refresh` 供 8 天周期刷新判定。
  2. **内置监控探针 `doNativeOAuthProbe` 对齐官方 Codex HTTP `/responses` 形态**：
     - `backend/internal/service/builtin_account_monitor_service_z.go`：移除 HTTP 非法的 `OpenAI-Beta: responses=experimental`；为每次探针生成真实 RFC 9562 UUIDv7 `session-id`/`thread-id`/`x-client-request-id` 与 `x-codex-window-id`；接入 `synthesizeCodexOAuthRequest`、`applyCodexFingerprintConvergenceHeaders`、`applyCodexDeviceWireProfile`、`enforceCodexIdentityHeadersWithUA`、`applyOpenAICodexBetaFeatures`、`applyCodexRequestMetadata`、`applyCodexHTTPWireMetadata`、`reorderCodexRequestTopLevelJSON`、`reorderCodexClientMetadataJSON`、`copyCodexResponseExclusions` 与 `projectCodexOutboundHeaders(req.Header, false)`，并接入绑定代理 Fail-Closed。
  3. **WS 转发链 4 处线协议收口**：
     - `backend/internal/service/openai_ws_forwarder_payload.go`：透传 4 个 Codex WS 扩展头（`x-codex-parent-thread-id`、`x-openai-subagent`、`x-openai-memgen-request`、`x-responsesapi-include-timing-metrics`），禁止 Codex OAuth 通道降级 WS v1 `OpenAI-Beta`，并在 `buildOpenAIWSCreatePayload` 接入 `prependCodexWSInstructionsItem` 下沉顶层 `instructions`；
     - `backend/internal/service/openai_ws_forwarder_v2.go`、`backend/internal/service/openai_gateway_forward.go`：向 `forwardOpenAIWSV2` 传入 `bodyRaw`，接入 `normalizeCodexRequestMetadataMap`、`relocateCodexWSTurnState`、`applyCodexWireLaneMetadata`、`prompt_cache_key` 补齐、二次 `projectCodexOutboundHeaders(wsHeaders, true)` 与 `marshalCodexWSCreateFrame(bodyRaw, ...)`。
  4. **后台刷新真实 `refresh_reason` + 刷新后 `RetireAuthClient`**：
     - `backend/internal/service/token_refresher.go`：按 `access_token` JWT `exp <= now+5m`（`"proactive_expiry"`）与 `last_refresh > 8d`（`"scheduled"`）注入真实 `refresh_reason`（其余 `"forced"`），并实现 `AuthCredentialsPersisted`；
     - `backend/internal/repository/openai_oauth_service.go`、`backend/internal/service/openai_oauth_service.go`、`backend/internal/service/oauth_refresh_api.go`、`backend/internal/service/token_refresh_service.go`：新增 `RetireAuthClient` 优雅退场 `codexAuthH2Pool` 并在 `persistOpenAIRefreshCredentials` 成功后触发。
  5. **绑定代理 OpenAI OAuth 全链路 Fail-Closed**：
     - 新增 `backend/internal/service/openai_bound_proxy_guard_z.go`（`IsValidBoundOpenAIProxy`、`BoundOpenAIProxyURL`、`resolveOpenAIBoundProxyURL`），覆盖 `openai_gateway_forward.go`、`openai_gateway_passthrough.go`、`openai_ws_forwarder_v2.go`、`openai_ws_forwarder_ingress.go`、`openai_oauth_service.go`、`openai_quota_service.go`、`builtin_account_monitor_service_z.go`；在代理缺失/禁用/过期/直连回退时返回被 `proxyurl.Parse` 强拒的畸形占位地址或 `ErrOpenAIBoundProxyUnavailable`，同时兼容合法备用代理切换。
  6. **内置模式禁用旧插件独立 OAuth 路由**：
     - `backend/internal/builtinmonitor/manual.go`：`s.builtinMode == true` 时对 `/account-monitor/api/oauth/*` 返回 `410 Gone`。
  7. **配套单元测试**：
     - 新增 `backend/internal/service/openai_codex_fingerprint_hardening_z_test.go`（6 组测试含 WS v2 端到端捕获）与 `backend/internal/builtinmonitor/oauth_blocked_z_test.go`。
- **验证方法与结果**（本机自动化测试、静态检查与前后端一体编译）：
  - `go test -v -tags unit -count=1 -run "TestOpenAIPrivacyService_UsesCodexUAAndDropsBrowserHeaders|TestOpenAIOAuthService_EnrichRefreshThrottle24h|TestBuiltinMonitorNativeOAuthProbe_MatchesCodexHTTPWireShape|TestOpenAIBoundProxyGuard_FailClosed|TestCodexRefreshReasonAndWSWireHooks|TestForwardOpenAIWSV2|TestBuiltinModeBlocksLegacyOAuthRoutes|TestBuiltinAccountMonitorHandlerAndLifecycleSync|TestCodexDeviceProfile|TestCodexWire|TestCodexRequestSynth|TestCodexWSFrame|TestOpenAICodexFingerprint|TestOpenAIOAuth401Recovery" ./internal/service/... ./internal/builtinmonitor/...`：**全部通过**；
  - `go vet ./cmd/server/... ./internal/service/... ./internal/repository/... ./internal/builtinmonitor/...`：**通过（0 警告）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体单二进制编译通过**；
  - 扩大回归 `TestOpenAIWS|TestOpenAIQuota|TestTokenRefresh|TestOAuthRefresh|TestOpenAIOAuth|TestCodex`：所有非沙盒环回限制用例均通过（0 回归）。
- **已知限制与未验证项**：
  - 沙盒环境限制本地 `127.0.0.1` 环回拨号（`connect: operation not permitted`），依赖 `httptest.NewServer` 真实本地连接的历史用例未在沙盒执行；
  - 未修改 `VERSION`、未提交或推送标签，待用户确认后发版 `v0.2.32-z.14` 并在线上实测。

---

## 2026-12-23 · 六方 Codex 指纹全景对比与请求/换票设备信息上传源码核查（咨询分析）

- **需求**：对比 `sub2api-z`（`v0.2.32-z.13`）、`sub2api-zuchengchen`（`czc-v2026.12.19.3`）、`vm2api`（`f51f6a866`）、朋友的 `rust-g`（`sub2api-rust-gateway-v0.2.30`）、新拉取的 `Max-109/codex-proxy-rs` 与官方 `openai/codex`（`codex-rs` `0519eb6`）的传输层/应用层指纹，并核查业务请求与 OAuth 换票/刷新阶段是否上传设备信息或硬件指纹。
- **具体改动与涉及文件**：
  - 仅执行只读源码调研并克隆参考仓库 `../codex-proxy-rs`，未修改 `sub2api-z` 任何业务源码或版本；
  - 同步更新 `docs/z/DEVELOPMENT_LOG.md` 与 `docs/z/TASKS.md`，登记本次发现的 4 项 `sub2api-z` 指纹接线缺口待修复项。
- **核查发现的关键结论（针对 `sub2api-z`）**：
  1. `sub2api-z` 的底层 `tlsfingerprint`、`codexwire` 与 92 个核心指纹/元数据/时区文件与 `sub2api-zuchengchen`（`41863ade5`）逐字节一致；合并官方 `v0.2.32` 未对 Codex 指纹产生负向影响。
  2. 发现 4 处 `sub2api-z` 相对大佬版本或官方行为的真实接线缺口：
     - `backend/internal/service/openai_privacy_service.go`（换票/刷新后的 `accounts/check`、`subscriptions`、`account_user_setting`）未设置 `User-Agent`，经 `codexDeviceRoundTripper` 发出时默认暴露 `User-Agent: req/v3 (https://github.com/imroc/req)`（`sub2api-zuchengchen` 已显式覆写为 `codexWebCanonicalUserAgent()`）；
     - WS 转发链（`openai_ws_forwarder_v2.go` / `openai_ws_forwarder_payload.go` / `openai_ws_forwarder_support.go`）尚未接入 `relocateCodexWSTurnState`、`applyCodexWireLaneMetadata`、`prependCodexWSInstructionsItem`，且 `marshalCodexWSCreateFrame` 传入 `nil` 而非 `bodyRaw`；
     - `token_refresher.go` 定时刷新未注入 `WithCodexRefreshReason`（恒发 `"forced"`，未区分 `"proactive_expiry"` / `"scheduled"`）且未在刷新后调用 `RetireAuthClient`；
     - 内置监控探针 `doNativeOAuthProbe`（`builtin_account_monitor_service_z.go:251`）虽走 `codexwire` OpenSSL 3.6 TLS，但在 HTTP `/responses` 上仍发 `OpenAI-Beta: responses=experimental`、未走 `projectCodexOutboundHeaders` 且缺 `session-id`/`thread-id`/`client_metadata`/`x-codex-installation-id`。
  3. **设备信息上传核查**：官方 `codex-rs` 与 `sub2api-z` 在所有 OAuth 换票/刷新中均不上传硬件指纹、`oai-device-id` 或 `installation_id`；`installation_id` 仅为随机/种子派生的 UUIDv4（不采集硬件/MAC/主板/磁盘 ID），仅随 Responses 推理请求（以及官方可选的 Statsig/Runtime 注册）发送。
- **验证方法与结果**：纯源码静态审阅与交叉比对，未修改代码、未运行测试或构建。
- **已知限制**：`vm2api` 生产推理与 ABI 2 刷新委托给闭源二进制 `kin-codex-kernel`，仅可从开源网关侧契约与直连 `codex_ws.rs` 还原，无法直接审计闭源内核内部出站包。
- **补充比对（同日追加 `ranxi2001/sub2api` `2.32.0` / `a2697cc`）**：已克隆 `../sub2api-ranxi2001` 并完成指纹比对——该仓**无 `codexwire` / OpenAI uTLS**（推理/OAuth/Models 全走纯 Go TLS、Quota/Privacy 走 `ImpersonateFirefox()` 混 `Codex Desktop`+`zh-CN`，Refresh 仍为表单+无节流，`session_id` 16-hex 分裂），指纹抗风控底座明显弱于已落地 Z-08 的 `sub2api-z`；其独有亮点集中在 `Ticket/Harvest`（`x-codex-turn-state` 292/336/780 + `__cflb`/`__oailb` 路由钉死与两发续接降智探测）与传输层默认 `zstd` 请求体压缩（含 415 冷却回退）。

---

## 2026-12-23 · v0.2.32-z.13 同步官方 v0.2.32 主线并发版

- **需求**：合并官方 `Wei-Shaw/sub2api` 最新主线 `v0.2.32` 到 `sub2api-z`，按用户最新要求保持 `-z.` 后的累计二开序号不变发布 `v0.2.32-z.13`（并更新 `AGENTS.md` 版本规范），提供线上更新命令。
- **具体改动与涉及文件**：
  - **官方同步与合并**：
    - `main` 分支通过 `git merge --ff-only upstream/main` 快进至官方 `v0.2.32`（commit `998890b2d`，共合入 105 个文件，**无新增 SQL 迁移文件**，与二开 `254~257` 迁移零冲突）；
    - 主要合入官方特性与修复：Claude Opus 5.6 / Sonnet 5.6 模型与定价（含 Bedrock 全球推理配置）、组合分组选号失败自定义错误规则（`composite_no_available_accounts`）、Kimi / 智谱 / MiniMax 模型列表与兜底定价、MiniMax 国内站 `api.minimax.cn` M Plan 额度与白名单适配、Codex OAuth 剥离 `max_tool_calls` 与 Responses 占位工具清理、MiniMax Codex 图片能力与远程图片保留、HTTP 透传 `UpstreamModel` 记录修复、管理后台用量分页下界标注、前端并发刷新用户信息防余额回退、`parse5 >= 8.1.1` 安全覆写；
    - 合并至 `main-z` 时仅 `backend/cmd/server/VERSION` 发生冲突，已按用户新约定保持 `-z.` 后序号不变更新为 `0.2.32-z.13`（同步撤回刚推的 `v0.2.32-z.1` 标签）；其余 9 个与二开有交集的原版文件（`config.go`、`account.go`、`openai_codex_models_service.go`、`openai_codex_transform.go`、`openai_gateway_forward.go`、`openai_gateway_passthrough.go`、`openai_gateway_request_body.go`、`openai_oauth_passthrough_test.go`、`frontend/src/types/index.ts`）全部自动合并，且逐一人工复核 diff 确认与 Z-01～Z-07 无语义冲突。
  - **文档同步**：更新 `AGENTS.md`（同步官方新版时 `-z.` 序号保持不变）、`docs/z/PROJECT.md`、`docs/z/TASKS.md` 与 `docs/z/DEVELOPMENT_LOG.md`。
- **验证方法与结果**（本机自动化测试与前后端一体构建）：
  - 前端：`cd frontend && pnpm run build`：**`check:i18n` 3/3、`vue-tsc -b` 与 Vite 构建全部通过**；
  - 前端单测：`pnpm exec vitest run` 覆盖本次官方变更（`auth.spec.ts`、`Pagination.lowerBound.spec.ts`、`UsageView.spec.ts`）与二开页面/弹窗（`AccountLifecycleView`、`AccountMonitorView`、`OpenAIRequestTimezoneField`、`BulkEditAccountModal`、`AccountLifecycleDetailModal`）：**8 个测试文件 131/131 全部通过**；
  - 后端静态检查与一体构建：`go vet ./cmd/server/... ./internal/service/... ./internal/repository/... ./internal/handler/... ./internal/server/... ./internal/builtinmonitor/... ./internal/config/...` **通过（0 警告）**；`go build -tags embed -o /dev/null ./cmd/server` **前后端一体单二进制编译通过**；
  - 后端单测：
    - `internal/config`、`internal/domain`、`migrations`、`internal/pkg/claude`、`internal/pkg/oauth`、`internal/pkg/apicompat`、`internal/builtinmonitor`、`internal/handler`（含 `handler/admin`）及 `TestUsageLogRepo`：**全部通过**；
    - `internal/service` 中本次 `v0.2.32` 新增/改动及二开生命周期/企微/全景图/降智监控/安全加固单测（`OAuthPassthrough_PopulatesUpstreamModel`、`CompactFallbackUpdatesUpstreamModelAndResetsObserver`、`OpenAIResponsesPlaceholder`、`OpenAIResponsesRejectedField`、`MiniMax`、`BillingService`、`Bedrock`、`PricingService`、`ErrorPassthrough`、`AccountLifecycle`、`WeCom`、`PanoramaPNG`、`AccountMonitor`、`OpenAI403Edge`、`OpenAIRequestTimezone`、`OpenAILocalTime` 等）：**全部通过**。
- **已知限制与未验证项**：
  - 本机执行环境沙盒限制本地 `127.0.0.1` 环回端口拨号（`connect: operation not permitted`），依赖本地 `httptest.NewServer` / `miniredis` 的 Go 单测未在沙盒中执行；
  - 两项既有 Z-02 刻意设计差异单测保持预期行为差异：`TestCodexCLIVersionMeetsEmbeddedModelMinimums`（Z-02 锁定白名单版本 `0.166.0` vs 上游 `0.177.0`）与 `TestOpenAIGatewayService_OAuthPassthrough_CompactUsesJSONAndKeepsNonStreaming` / `TestAccountTestService_TestAccountConnection_OpenAICompactProbeIdentityMatchesRealTraffic`（Z-02 会话与 compact 协议规则）；
  - 未做真机/线上环境运行验证，待推送标签由 GitHub Actions 构建完成后线上升级核对。
- **版本与交付物**：
  - 已推送 `origin/main`、`origin/main-z` 与 annotated tag `v0.2.32-z.13`（并删除远端与本地 `v0.2.32-z.1` 标签），触发 GitHub Actions Release 自动发布多架构二进制（`sub2api_0.2.32-z.13_linux_amd64.tar.gz` 等）与 GHCR 镜像（`ghcr.io/zluxyao/sub2api:0.2.32-z.13` / `latest`）。

---

## 2026-12-23 · v0.2.31-z.13 企微日报接入 7 天额度容量与自定义模版模式 + 修复全景图产额与午夜刻度偏差

- **需求**：
  1. 在企微每日运营日报中补充「账号检测」顶部栏同款 4 项正常通道 7 天额度容量指标（`不限最大额度 / 按限制最大额度 / 剩余可用（不限） / 剩余可用（按限制）`）；
  2. 为企微日报新增**模版模式（精简版 / 详细版 / 自定义）**，允许用户自由编排 Markdown 模版、点选变量插入并实时预览；
  3. 排查并修复线上全景图在午夜后出现「历史早期柱子接近 `$0`」「`12-23` 刻度压在 `12-22` 柱子下方」「日均被未走完今日拉低且与右侧红点重叠」等偏差。
- **具体改动与涉及文件**：
  - **正常通道 7 天额度容量 1:1 复刻**：
    - `backend/internal/builtinmonitor/builtin_runtime_z.go`：新增 `ExportQuotaConfigSnapshot()` 导出 `quota_stats`、`naming`、`account_healthy_groups` 与状态模式通道映射；
    - `backend/internal/service/builtin_account_monitor_service_z.go`：新增 `ComputePoolQuotaSummary(ctx)` 严格复刻 `quota-stats.js` + `concurrency.js` + `standalone.js` 的 7 天已用/停调阈值/可用性与可选 7 天真实费用预估算法；
    - `backend/internal/service/account_lifecycle_service_z.go`、`backend/internal/service/wire.go`：新增 `SetQuotaSummaryProvider` 并在 `ProvideAccountMonitorService` 无环注入。
  - **企微日报三模版模式与自定义编排**：
    - `backend/internal/service/account_lifecycle_wecom_z.go`、`backend/internal/handler/admin/account_lifecycle_handler_z.go`：新增 `report_mode`（`executive` 精简版 / `ops_detail` 详细版 / `custom` 自定义）、`custom_template`、`template_vars`、`template_presets` 与 `available_vars`；`POST /wecom-report/test` 支持直接按当前草稿模版发群测试；
    - `frontend/src/components/account/AccountLifecycleWeComModal.vue`、`frontend/src/api/admin/accountLifecycle.ts`、`frontend/src/i18n/locales/{zh,en}/admin/accountLifecycle.ts`：新增「精简版 / 详细版 / 自定义」切换、4 组可点击插入变量胶囊、一键载入精简版/详细版预设与 0 延迟实时预览；修复 `vue-i18n` 占位文案中双花括号引发切换「自定义」闪退的问题。
  - **全景图历史日产额、时区切日与午夜刻度修复**：
    - `backend/internal/repository/account_lifecycle_repo_z.go`：`RollupDailyStats` 改为显式 `AT TIME ZONE $1`（默认 `Asia/Shanghai`）切自然日，消除 UTC PostgreSQL 下 8 小时偏移；`GetPanoramaData` 每日产额改为汇总全部有过付费历史的 OAuth 账号（含已到期/已归档历史号），还原真实历史日产额；
    - `backend/internal/service/account_lifecycle_panorama_z.go`、`frontend/src/components/account/AccountLifecyclePanoramaModal.vue`：「日均」自动排除未走完的今日；刚过午夜（< 6 小时）最后日期刻度锚定在昨日整天柱子且隐藏 < 4px 今日残条；网页版 `日均` 标签挪至左侧避免压住右侧红点。
  - **版本与单测**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.13`；扩展 `TestWeComDailyReportConfigAndMarkdown` 覆盖 4 项 7 天额度与自定义模版渲染断言。
- **验证方法与结果**：
  - `cd frontend && pnpm run build`：**`check:i18n` 3/3、`vue-tsc -b` 与 Vite 构建通过**；
  - `cd backend && go test -v -tags unit -count=1 -run "TestWeComDailyReportConfigAndMarkdown|TestBuildAndRenderPanoramaPNG|AccountLifecycle" ./internal/service/... ./internal/handler/admin/...`：**全部通过**；
  - `go vet ./internal/service/... ./internal/repository/... ./internal/handler/admin/... ./internal/server/... ./internal/builtinmonitor/...`：**通过（0 警告）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体单二进制编译通过**；
  - 用户在本机预览（`http://127.0.0.1:18080/admin/account-lifecycle`）实测确认「精简版 / 详细版 / 自定义」与全景图修正无闪退、无遮挡。
- **已知限制与未验证项**：
  - 线上升级后需在「账号生命周期」页面点击一次右上角「同步」以按北京时间全量重算既有历史日汇总。
- **版本与交付物**：
  - `main-z` 分支已提交并推送 `v0.2.31-z.13` 标签，由 GitHub Actions 自动构建发布多架构二进制与 Docker 镜像。

---

## 2026-12-22 · v0.2.31-z.12 企微领导版精简日报、报错内容聚合、禁止保存误发与内置中文字体

- **需求**：用户上线实测 `v0.2.31-z.11` 企微日报后提出 4 项关键体验改进：
  1. 企微日报面向领导阅读，需精简篇幅、**彻底隐藏所有账号邮箱与账号名**；
  2. 「主要报错」改为展示**实际报错内容**（次数与占比），不再点名账号邮箱；
  3. 全景图 PNG 在 Linux 服务器开箱即显示高清中文，不依赖人工安装系统字体；
  4. **保存配置后不要默认立即发一条到群里**，仅在点击「立即发送测试到群」或次日到达设定时间时发送。
- **具体改动与涉及文件**：
  - **禁止保存配置后立刻误发群**：
    - `backend/internal/service/account_lifecycle_wecom_z.go`：为 `WeComDailyReportConfig` 新增 `armed_at` 生效时间锚点，并在 `shouldFireScheduledWeComReport` 引入严格 4 重校验（到达设定时间 + 仅限设定时间后 15 分钟窗口内 + `armed_at` 必须早于当日设定时间 + 按日去重），彻底杜绝在设定时间之后保存配置时立即补发的问题；同步更新 `frontend/src/i18n/locales/{zh,en}/admin/accountLifecycle.ts` 说明文案。
  - **领导版精简日报与真实报错内容 Top 3**：
    - `backend/internal/repository/account_lifecycle_repo_z.go`：`GetWeComDailyReportData` 改为直接从 `ops_error_logs` 聚合昨日非 `count_tokens` 报错的 `(状态码, 上游/网关错误消息, 错误码/类型)` Top 3 原因及占比，并统计即将到期账号的套餐构成（`ExpiringPlanCounts`），移除账号名/邮箱查询；
    - `backend/internal/service/account_lifecycle_wecom_z.go`：新增 `SanitizeWeComErrorReason`（解包 JSON 错误体、剥离 HTML/邮箱/密钥/UUID/请求 ID 并归并常见上游故障为简明中文描述）与重构后的 `BuildWeComDailyReportMarkdown`（约 11 行一屏可读，零邮箱、零账号名）。
  - **开箱即用高清中文全景图 PNG**：
    - 新增 `backend/internal/service/fonts/panorama_cjk_subset_z.ttf`（67 KB，SIL OFL 1.1 开源 Noto Sans SC 精简子集，含完整 ASCII、全文件全部汉字及常见地区名，附 `OFL-NotoSansSC.txt` 许可文件）；
    - `backend/internal/service/account_lifecycle_panorama_z.go`：通过 `//go:embed` 内置兜底中文字体，优先读取系统完整 CJK 字体，无系统字体时自动使用内置 Noto Sans SC 子集保证 100% 中文高清渲染，并移除首次失败永久缓存限制。
  - **版本与单测**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.12`；扩展 `TestWeComDailyReportConfigAndMarkdown` 覆盖脱敏无邮箱断言、保存防误发 4 种时序边界、以及强制使用内置中文字体的 PNG 出图校验。
- **验证方法与结果**：
  - `cd frontend && pnpm run build`：**`check:i18n` 3/3、`vue-tsc -b` 与 Vite 构建全部通过**；
  - `cd backend && PANORAMA_EMBEDDED_FONT_OUT=... go test -v -tags unit -count=1 -run "TestWeComDailyReportConfigAndMarkdown|TestBuildAndRenderPanoramaPNG|AccountLifecycle" ./internal/service/... ./internal/handler/admin/...`：**全部通过**；
  - `go vet ./internal/service/... ./internal/repository/... ./internal/handler/admin/... ./internal/server/...`：**通过（0 警告）**；
  - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体单二进制编译通过**；
  - 实图视觉核验强制使用内置 67 KB 字库渲染的 `panorama_embedded_cjk.png`：标题、图例、泳道地区标签、峰值/当前/日均标签及页脚「至」字全部清晰无缺字方块。
- **已知限制与未验证项**：
  - 极少数生僻自定义地区名在未安装系统完整中文字体的 Linux 机器上可能缺字，安装 `fonts-wqy-zenhei` 即可自动覆盖全部汉字。
- **版本与交付物**：
  - `main-z` 分支已提交并推送 `v0.2.31-z.12` 标签，由 GitHub Actions 自动构建发布多架构二进制与 Docker 镜像。

---

## 2026-12-22 · v0.2.31-z.11 默认按账号名称排序 + 内置企业微信群机器人每日运营日报

- **需求**：
  1. 将「账号生命周期」列表默认排序改为按第一行加粗的 **账号名称（`account_name` A→Z）** 排序，使已规范命名的 `01/02/04`（正常）→ `1x`（微降智）→ `21/22/24`（降智）→ `5x`（到期）自然分段有序；
  2. 原生内置**企业微信群机器人每日运营日报**，每天按设定时间自动汇总昨日官方产额、总 Token、缓存命中率、总请求数、有效成功率（不含 429）、上游总成功率、报错数与主要报错拆解、号池在役付费套餐与智商分布、昨日变化、即将到期账号数量与可升级候选名单并推送到企微群。
- **具体改动与涉及文件**：
  - **默认按账号名称排序**：
    - `backend/internal/service/account_lifecycle_service_z.go`、`backend/internal/repository/account_lifecycle_repo_z.go`：新增 `sort_by=account_name`（`LOWER(account_name)`）并设为默认排序（`sort_order=asc`），保留 `email` / `standard_cost` 等全部排序项；
    - `frontend/src/views/admin/AccountLifecycleView.vue`、`frontend/src/views/admin/__tests__/AccountLifecycleView.spec.ts`：默认选中「按账号名称 (A→Z)」，切换账号名/邮箱默认升序、数值项默认降序。
  - **内置企业微信每日运营日报（零新增迁移，复用 `account_lifecycle_sync_state`）**：
    - 新增 `backend/internal/service/account_lifecycle_wecom_z.go`：提供 Webhook 校验（强制 HTTPS、禁止回环/内网地址）与脱敏展示、`BuildWeComDailyReportMarkdown`（紧凑高信号企微 Markdown 排版，内置 4096 字节安全截断）、`SendWeComMarkdown`（解析企微 `errcode` 返回明确错误）、以及挂入 `AccountLifecycleService.Start()` 的 1 分钟定时检查循环（按 `Asia/Shanghai` 时间触发，发送前自动增量同步，按日期幂等去重防重启重复发送）；
    - `backend/internal/repository/account_lifecycle_repo_z.go`：实现 `GetWeComDailyReportData`，一次聚合昨日产出/Token/缓存命中率/总请求/有效与总成功率/错误码拆解与 Top3 报错账号、当前在役付费套餐与智商分布、昨日新增降智/恢复正常/到期转 Free 数、未来 N 天即将到期账号及连续正常 ≥ M 天 Plus 可升级候选；
    - `backend/internal/handler/admin/account_lifecycle_handler_z.go`、`backend/internal/server/routes/admin.go`：新增 `GET/PUT /api/v1/admin/account-lifecycle/wecom-report` 与 `POST /api/v1/admin/account-lifecycle/wecom-report/test`；
    - 新增 `frontend/src/components/account/AccountLifecycleWeComModal.vue`，并在 `AccountLifecycleView.vue`、`frontend/src/api/admin/accountLifecycle.ts`、`frontend/src/i18n/locales/{zh,en}/admin/accountLifecycle.ts` 接入「企微日报」弹窗入口：支持开关、Webhook 脱敏保存/清空、北京时间定时、到期与升级天数阈值、昨日日报实时预览、一键「立即发送测试到群」与取消丢弃草稿/失败保留草稿；
    - `backend/cmd/server/VERSION` 递增至 `0.2.31-z.11`；新增 `TestWeComDailyReportConfigAndMarkdown` 单元测试并更新 handler stub 与 `docs/z/PROJECT.md`。
  - **全池付费账号 30 天降智 / 正常全景图（纯 Go 高清 PNG + 企微自动附图 + 网页交互弹窗）与视觉细节打磨**：
    - 新增 `backend/internal/service/account_lifecycle_panorama_z.go`：仅统计付费套餐账号（严格排除 `free`/非付费/API Key），按 **`套餐 · 地区`** 分组（每组标注当前正常率）并在上下双图均绘制清晰日期刻度与纵向网格；底部双轴叠加「全池付费实时正常率 (%)」深钴蓝折线（左 `%` 轴，标注峰值与当前值）+「每日付费产额 ($)」暖金橙柱状图（右 `$` 轴，细化刻度档位与柱高严格 1:1 对齐）+ **「日均产额参考虚线」**（深琥珀水平虚线配左侧 `日均 $X` 标签，与右侧 `当前` 标签零遮挡）；自动发现系统 CJK 字体（无中文字体时安全回退 Go Regular 英文标签防乱码），支持企业微信原生 `msgtype: "image"`（Base64 + MD5）紧随文字日报发送；
    - 扩展 `backend/internal/service/account_lifecycle_wecom_z.go`、`backend/internal/repository/account_lifecycle_repo_z.go`、`backend/internal/handler/admin/account_lifecycle_handler_z.go`、`backend/internal/server/routes/admin.go`：新增 `include_panorama` 开关（默认开启）、`GET /api/v1/admin/account-lifecycle/panorama`（结构化数据）与 `GET /api/v1/admin/account-lifecycle/panorama.png`（实时 PNG）；
    - 新增 `frontend/src/components/account/AccountLifecyclePanoramaModal.vue`（支持近 14/30/60 天、「交互视图：点账号直达档案」与「企微原图 PNG 预览」切换、一键下载 PNG、日均产额参考虚线与图例、独立固定高度单行悬停槽 `h-5` + 无缝行热区彻底消除跨行悬停抖动、原生 SVG 透明度属性消除非法 Tailwind `/8` 发黑问题），并在 `AccountLifecycleWeComModal.vue` 内增加全景图附图开关与缩略图预览；
    - 更新 `frontend/src/components/account/AccountLifecycleDetailModal.vue`：将双轨日历上方套餐色带加粗至 `h-2` 并拉开各档位高区分度配色（`Free 灰 → Plus 天蓝 → Pro 200 亮紫红 → Pro 500 琥珀金`），解决此前蓝紫相邻色段难以分辨的问题；
    - 视觉自检 `panorama_preview.png` 时发现 Go `color.RGBA` 非预乘 Alpha 导致底图半透明面积与警示带偏色，已改用 `color.NRGBA` 并上移底图图例消除与 100% 峰值的遮挡。
- **验证方法与结果**（本机自动化测试、PNG 视觉复检、用户本机实测验收与前后端一体编译）：
  - `go test -v -tags unit -count=1 -timeout 30s -run "TestBuildAndRenderPanoramaPNG|TestWeComDailyReport|AccountLifecycle" ./internal/service/... ./internal/handler/admin/...`：**全部通过（含 72 账号全景图 PNG 渲染校验）**；
  - `go vet ./internal/service/... ./internal/repository/... ./internal/handler/admin/... ./internal/server/...`：**通过（0 警告）**；
  - `cd frontend && pnpm run check:i18n && pnpm exec vitest run src/views/admin/__tests__/AccountLifecycleView.spec.ts && pnpm run build`：**i18n 3/3 通过、Vitest 通过、`vue-tsc -b` + Vite 构建通过**；
  - `cd backend && go build -tags embed -o /dev/null ./cmd/server`：**前后端一体单二进制编译通过**；
  - 本机实图复检 `panorama_preview.png` 与用户本机页面实测验收（验证悬停无抖动、冷暖对比、日均产额虚线与套餐色带区分度）。
- **已知限制与未验证项**：
  - 尚未连接真实企业微信群 Webhook 实测文字+PNG双消息推送；Linux 服务器若未安装中文字体会自动降级为清晰英文标签（执行 `sudo apt-get install -y fonts-wqy-zenhei` 即可启用高清中文渲染）。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.11` 提交并推送至 `origin/main-z` 及发布标签 `v0.2.31-z.11`（由 GitHub Actions 自动构建发布多架构二进制与 Docker 镜像）。

---

## 2026-12-22 · v0.2.31-z.10 账号生命周期体验重构：双轨日历、1 小时降噪主线、4 分栏默认在役付费、邮箱排序与到期自动改名首位 5

- **需求**：用户实测 `v0.2.31-z.9` 线上「账号生命周期」详情页后提出 4 项具体优化：
  1. 详情页 18 段彩色碎片方块太多太乱且悬浮提示遮挡文字，希望清晰直观，并按 **1 小时阈值**合并短抖动；
  2. 套餐升级历程起点时间与完整历史变化要清晰准确（修复单段自动种子取成今天导致的 `6小时25分` 偏差），并体现订阅到期后自动归为 `Free`；
  3. 账号生命周期主页默认聚焦「**在役付费**」套餐账号，同时兜底保留/捞回「**已到期 / 免费**」及「**已经不在面板上的历史已删**」账号；默认按 **邮箱 (A→Z)** 排序（账号检测页保持原样不改）；
  4. 订阅到期转为 `Free` 的 OpenAI OAuth 账号，自动把账号名首位通道码改为 **`5`**（如 `04 plus xxx → 54 plus xxx`），并同步写入原版账号管理 `accounts.name`。
- **具体改动与涉及文件**：
  - **后端降噪主线、双轨日历、套餐分阶段统计、到期首位改 `5` 与历史删号捞回**：
    - `backend/internal/service/account_lifecycle_service_z.go`：
      - 新增分栏常量 `LifecycleStagePaidActive`（`paid_active`）与 `LifecycleStageExpiredFree`（`expired_free`），默认分栏切换为 `paid_active`，默认排序切换为 `email`（`asc`）；
      - 新增 `MergeShortDegradationSegments(segments, 1h)`：默认合并 `< 1 小时` 已完成内部短抖动并累计 `absorbed_jitters`，同时保留完整原始段与当前实时段；
      - 新增 `ExtractAccountLifecycleExpiresAt`、`IsAccountSubscriptionExpired`、`EffectiveAccountLifecyclePlan`（OpenAI OAuth 订阅到期自动按 `free` 结算）与 `RenameExpiredAccountLeadingFive`（正则 `^([012])([0-9]{1,3})(\s+.*)$` 安全将首位通道码改为 `5`）；
      - 新增 `BuildLifecycleDailyHealth`（按日对齐最多 60 天的套餐 + 每日正常/波动/降智/未测状态 + 当日产额/请求数）与 `BuildLifecyclePlanStageMetrics`（按套餐阶段聚合停留时长、产额、Token、正常/降智时长）。
    - `backend/internal/repository/account_lifecycle_repo_z.go`、`backend/internal/handler/admin/account_lifecycle_handler_z.go`：
      - `SyncProfilesFromAccounts` 补查 `accounts.created_at` 与 `first_used_at`，修准套餐历史起点并对 `v0.2.31-z.9` 产生的单段晚时间自动种子自动回溯修正；
      - 检测到 OpenAI OAuth 订阅到期或由付费掉回 `free` 时，自动更新 `accounts.name` 首位为 `5` 并写入 `expired` 生命周期事件；持久化 `subscription_expires_at` 至 `external_meta`；
      - 自动归档已从 `accounts` 硬删除的活跃档案，并从 `usage_logs` / `account_monitor_runs` 自动捞回此前已删老账号建档到「历史已删」；
      - `ListAccounts` 支持 `paid_active` / `expired_free` / `archived` / `all` 4 栏过滤、全局 4 栏计数与 `email` 排序；`GetDetail` 附加全周期 `daily_health` 与 `plan_stage_metrics`。
  - **前端「账号生命周期」主页与详情弹窗清爽重构（不改动「账号检测」页）**：
    - `frontend/src/api/admin/accountLifecycle.ts`、`frontend/src/i18n/locales/{zh,en}/admin/accountLifecycle.ts`：补齐 4 分栏、邮箱排序、双轨日历、1 小时主线/原始切换与阶段产额双语键；
    - `frontend/src/views/admin/AccountLifecycleView.vue`：默认分栏改为「**在役付费**」+ 顶部 4 栏带实时数量角标（`在役付费 / 已到期·免费 / 历史已删 / 全部`）；默认排序改为「**按邮箱 (A→Z)**」；列表迷你绿/红条改用 1 小时降噪后的主线分段；
    - `frontend/src/components/account/AccountLifecycleDetailModal.vue`：彻底移除 18 个碎片气泡墙，重构为清晰三段：① 套餐升级历程卡片（带套餐色点、起止日期、停留时长与**阶段产额**，内联编辑新增 `Plus → 到期 Free` 预设）；② **三轨严格对齐日历视图**（上轨细套餐色带 + 中轨 Uptime 风格每日智商竖条 + 下轨按同一自然日时间轴像素级对齐的连续绿/红比例条 + 顶部固定单行读数，消除上下起止时间不一致导致的错位，绝不弹浮层遮挡文字）；③ **纵向极简主线阶段列表**（随右上角「主线视图 · 合并 <1h 抖动 / 原始明细」同步切换，每行带时长比例条与合并抖动计数）。
  - **版本与单测**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.10`；新增 `TestMergeShortDegradationSegmentsAndExpiredRename`（覆盖 1h 降噪合并、首位改 `5`、到期转 `free`、日历健康与阶段产额），同步更新 `AccountLifecycleView.spec.ts` 与 `docs/z/PROJECT.md`。
- **验证方法与结果**（本机自动化测试、构建与浏览器模拟联调）：
  - `go test -v -tags unit -count=1 -timeout 30s -run "AccountLifecycle|TestExtractAccountLifecycle|TestMergeShortDegradation|ComputeLifecycle|InferAccountArchiveReason" ./internal/service/... ./internal/handler/admin/...`：**全部通过（7/7）**；
  - `go vet ./internal/service/... ./internal/repository/... ./internal/handler/admin/...`：**通过（0 警告）**；
  - `cd frontend && pnpm run check:i18n && pnpm exec vitest run src/views/admin/__tests__/AccountMonitorView.spec.ts src/views/admin/__tests__/AccountLifecycleView.spec.ts src/components/account/__tests__/AccountLifecycleDetailModal.spec.ts && pnpm run build`：**i18n 3/3 通过、Vitest 3 文件 7/7 通过、`vue-tsc -b` + Vite 构建通过**；
  - `cd backend && go build -tags embed -o /dev/null ./cmd/server`：**前后端一体单二进制编译通过**；
  - 本机浏览器模拟联调（`http://127.0.0.1:18080/admin/account-lifecycle`，基于 `backend/internal/web/dist` 生产产物 + 模拟 18 段多抖动账号/到期首位变 5 账号/历史已删账号）：验证 4 分栏默认「在役付费 (3)」与邮箱 `A→Z` 排序、切「已到期 / 免费」见 `54 plus ...`、切「历史已删」见已删归档号、点开 `#116` 弹窗核对套餐阶段产额、双轨日历点击更新单行读数（无遮挡）、`主线视图（合并 <1h 抖动 · 6 段）` 与 `原始明细（18 段）` 一键切换，无新增错误、无错位遮挡。
- **已知限制与未验证项**：
  - 尚未在真实线上 PostgreSQL/Redis 环境实测订阅到期自动改名首位 `5` 及全量历史删号捞回，待用户本机预览确认并发布 `v0.2.31-z.10` 后上线核对。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.10` 提交并推送至 `origin/main-z` 及发布标签 `v0.2.31-z.10`（由 GitHub Actions 自动构建发布多架构二进制与 Docker 镜像）。

---

## 2026-12-22 · v0.2.31-z.9 全生命周期轨迹：套餐演进（Free → Plus → Pro）与正常/降智全过程可视化

- **需求**：用户查看线上「账号生命周期」页面后反馈，希望在生命周期中**清晰明了地展示完整过程**——既包括每个账号从 `Free → Plus → Pro` 的完整套餐升级历程，也包括从头到尾「正常 ↔ 降智」的全过程轨迹；同时从线上截图发现既有 OpenAI OAuth 账号未显示套餐标签。
- **根因定位与具体改动**：
  - **修复 OpenAI OAuth 套餐提取缺失 & 自动追踪套餐升级历程（零新增迁移）**：
    - 排查发现 `ExtractAccountLifecyclePlan` 此前仅读 `account.Extra`，未读官方存储 OAuth 套餐的 `account.Credentials["plan_type"]`；
    - 更新 `backend/internal/service/account_lifecycle_service_z.go`、`backend/internal/repository/account_lifecycle_repo_z.go` 与 `backend/internal/handler/admin/account_lifecycle_handler_z.go`：
      - 优先读取 `credentials.plan_type` / `chatgpt_plan_type` → 再读 `extra` → 最后回退解析账号名中的套餐标识，并统一规范化为 `free / go / plus / team / pro100 / pro200 / pro500 / enterprise / edu / api`；
      - 新增 `LifecycleEventPlanChanged`（`plan_changed`）、`AccountLifecyclePlanStage` 与 `Profile.PlanHistory`：每次 5 分钟聚合或账号更新检测到套餐变化时，自动向 `external_meta.plan_history` 追加阶段并写入 `套餐变更：A → B` 事件；
      - 扩展 `PATCH /api/v1/admin/account-lifecycle/:id/profile` 支持编辑/补录 `plan_history`（按时间自动排序并校验合法性）。
  - **完整同步 `正常 ↔ 降智` 全过程分段（持久留档，删号不丢）**：
    - 更新 `backend/internal/builtinmonitor/builtin_runtime_z.go` 与 `backend/internal/service/builtin_account_monitor_service_z.go`：`ExportLifecycleStates()` 改为通过 `buildTimeline(runs, degrade, recover)` 导出完整的交替 `normal` / `degraded` 分段（不再只导出降智段），并由 `handleStateSynced` 持久化至 `account_lifecycle_profiles.external_meta["degradation_timeline"]`，同时同步正常与降智双方向历史切换事件；
    - 更新 `backend/internal/repository/account_lifecycle_repo_z.go`：在 `ListAccounts` 与 `GetDetail` 均直接解析 `degradation_timeline`（若缺失则按 `account_monitor_runs` 自动兜底合成），计算 `total_normal_seconds`、`total_degraded_seconds`、`normal_time_ratio` 与 `state_transitions`。
  - **列表页与详情弹窗清晰明了的全过程可视化 UI**：
    - 更新 `frontend/src/api/admin/accountLifecycle.ts` 与 `frontend/src/i18n/locales/{zh,en}/admin/accountLifecycle.ts`（双语完整对齐）；
    - 更新 `frontend/src/views/admin/AccountLifecycleView.vue`：
      - 「账号与档案」列：当存在多阶段套餐升级时直接展示紧凑路径徽章（如 `Free → Plus → Pro 200`），单阶段清晰展示规范化套餐徽章（如 `Pro 500`、`Pro 200`、`Plus`）；
      - 「降智情况」列：展示当前状态 + `正常占 XX%`、迷你全过程比例色条（绿=正常、红=降智，悬浮查看各段时长）以及 `正常 X天 · 降智 Y小时（切换 Z 次）`。
    - 更新 `frontend/src/components/account/AccountLifecycleDetailModal.vue`：
      - 顶部身份卡下方新增统一**「全生命周期轨迹（套餐升级与智商过程）」**卡片：
        - 上半部展示可视化水平套餐演进链（每段显示套餐名、停留时长、起始日期与备注，已归档账号末尾串联死因节点），支持点击「编辑套餐历程」展开内联编辑器（提供 `Free → Plus → Pro 200` / `Free → Plus → Pro 500` 一键预设、增删阶段、取消丢弃草稿、保存失败保留草稿）；
        - 下半部展示全宽比例正常/降智时间条（含起止时间与逐段提示）、4 项核心指标（累计正常时长、累计降智时长、正常时长占比、切换次数与段数）、按时间顺序排列的 `正常 → 降智 → 正常` 分段路径卡片（超 6 段默认折叠可一键展开），并在底部无缝整合最近 15 轮智商色条（移除重复旧卡片）；
      - 底部「生命周期事件时间线」新增分类筛选（`全部` / `套餐变更` / `降智与恢复` / `异常与运维`）。
  - **内置监控新增 5h/7d 额度 ≥ 99% 自动跳过探针保护（排查 `#160` 开关消失问题）**：
    - 排查用户线上截图反馈（账号 5h 额度已达 `100%` 且列表显示 `429 · 待处理`、`恢复调度` 按钮代替绿色开关）：由于原 `builtinmonitor` 仅检查宿主的 `RateLimitResetAt`/`ExpiresAt` 而不检查 `codex_5h_used_percent` / `codex_7d_used_percent`，额度耗尽账号仍被定时探针命中返回 `429`，并触发「按状态码停调（`429`）」进入 `held` 待处理态（界面将开关替换为「恢复调度」按钮）；
    - 更新 `backend/internal/builtinmonitor/dispatch_actions.go` 与 `backend/internal/builtinmonitor/service.go`：新增 `quotaExhaustedForProbe`（`quotaProbeSkipPercent = 99.0`），当 OpenAI OAuth 账号 5h 或 7d 额度达到 `≥ 99%` 且未过重置时间（优先校验 `codex_5h_reset_at` / `codex_7d_reset_at`，其次 `codex_usage_updated_at + reset_after_seconds`，兜底窗口时长）时，**定时检测、批量检测与自动调度探针自动跳过并记录中文原因（`5h/7d 额度已用 XX%（≥99%），暂缓探针`）**，待重置窗口过后自动恢复探测，单账号手动点击「立即检测」仍可用；同步在 `ApplyConfig` 中将 `AccountHealthyGroups` 纳入免重启拷贝路径，避免调整健康分组时误重置定时探针节奏；
    - 更新 `backend/internal/builtinmonitor/ui/{index.html,assets/dispatch-ui.js,assets/app.js}` 与 `backend/internal/builtinmonitor/dispatch_stop.go`：在「按状态码停调」选中 `429` 时增加醒目风险提示（提醒 5h/7d 额度耗尽与普通限流会永久关闭调度，建议仅留 `401、403`）；在「自动调度记录」弹窗新增「状态码停调」分类筛选与「一键恢复全部待处理 (N)」批量恢复按钮（支持部分成功明细提示）；清理 `dispatch_stop.go` 中遗留的「管理员 Key / 插件检测」旧文案；
    - 补充 `TestQuotaExhaustedSkipsProbeAt99Percent` 覆盖 5h `100%`、5h `99.5%`、重置后恢复及正常额度场景。
  - **版本与单测**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.9`；补充 `TestExtractAccountLifecyclePlanAndTimelineStats`、`TestQuotaExhaustedSkipsProbeAt99Percent` 与 `AccountLifecycleDetailModal.spec.ts` 套餐历程/全过程时间轴用例。
- **验证方法与结果**（本机自动化测试、静态检查与前后端一体构建）：
  - `go test -v -tags unit -count=1 ./internal/builtinmonitor/...`（4/4 通过，含 `TestQuotaExhaustedSkipsProbeAt99Percent`）；
  - `go test -tags unit -count=1 ./migrations/... ./internal/handler/admin/... ./internal/web/...`：**全部通过**；
  - `go test -v -tags unit -count=1 -timeout 30s -run "TestBuiltinAccountMonitor|TestLegacyPlugin|TestAccountMonitor|AccountLifecycle|TestExtractAccountLifecycle|ComputeLifecycle|InferAccountArchiveReason" ./internal/service/...`：**9/9 通过**；
  - `go vet ./internal/builtinmonitor/... ./internal/service/... ./cmd/server/...`（二次复验通过，0 警告）及前期 `repository/handler` `go vet`：**通过（0 警告）**；
  - `cd frontend && pnpm run check:i18n && pnpm exec vitest run src/views/admin/__tests__/AccountMonitorView.spec.ts src/views/admin/__tests__/AccountLifecycleView.spec.ts src/components/account/__tests__/AccountLifecycleDetailModal.spec.ts && pnpm run build`：**i18n 3/3 通过、Vitest 3 文件 7/7 通过、Vite 生产构建通过**；
  - `cd backend && go build -tags embed -o /dev/null ./cmd/server`：**前后端一体单二进制编译通过（新增 ≥99% 额度跳过保护后复验通过）**；
  - 本机浏览器模拟联调（`http://127.0.0.1:18080/admin/account-lifecycle`，基于 `backend/internal/web/dist` 生产产物 + 模拟数据）：验证列表页多阶段套餐演进（`Free → Plus → Pro 200 → Pro 500`）、迷你绿/红比例时间条与汇总文案、详情弹窗「全生命周期轨迹」卡片（套餐升级步进 + 内联编辑/取消 + 正常/降智全过程时间条与 5 段交替卡片 + 15 轮智商色条）渲染正常、无新增控制台报错。
- **已知限制与未验证项**：
  - 尚未在线上真实服务器（真实 PostgreSQL/Redis 数据）核对全量回填与窄屏/移动端布局细节；
  - 升级后点击一次页面顶部「刷新聚合」（或等待 5 分钟定时同步）即可为所有既有 OAuth 账号自动补齐当前套餐徽章，而**升级前**发生过的历史 `Free → Plus` 升级节点因原库未保留历史套餐快照，需按需在详情弹窗点「编辑套餐历程」补录，**升级后**的所有套餐变化会自动记录。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.9` 提交并推送至 `origin/main-z` 及发布标签 `v0.2.31-z.9`（由 GitHub Actions 自动构建发布多架构二进制与 Docker 镜像）。

---

## 2026-12-22 · v0.2.31-z.8 内置账号检测深度原生化、免管理员 Key 与单账号健康分组恢复

- **需求**：用户上线 `v0.2.31-z.7` 后依次确认并提出本版优化目标：
  1. 清理旧插件遗留无用入口（「插件日志」「请求指纹」「请求内容 (ctx503)」及旧文案）；
  2. 自动调度、停调、503 统计、供应商、真实利润与 API Key 测题不再手工填写「管理员 Key」；
  3. 支持「每个账号可单独绑定正常时的健康分组，恢复正常自动回到对应分组，同时保留一套默认正常通道设置作为未绑定账号的兜底」；
  4. 智商探针直接复用 `sub2api-z` 原生 `codexwire` + Linux Codex CLI 传输，添加账号与重新授权改走原生 OpenAI OAuth 通道并对齐 Z-03 默认参数，账号表增加「生命周期」直达入口并清理无用死代码。
- **具体改动与涉及文件**：
  - **免「管理员 Key」宿主内置管理员通道**：
    - `backend/internal/service/builtin_account_monitor_service_z.go`、`backend/internal/service/wire.go`、`backend/cmd/server/wire_gen.go`：注入 `SettingService`、`UserService` 与 `AuthService`，提供 `resolveAdminCredential(ctx)`（优先复用宿主 `AdminAPIKey`，未配置时内存自动签发 10 分钟短时管理员 JWT，不落库、不回传浏览器）；
    - `backend/internal/builtinmonitor/{builtin_runtime_z,dispatch_config,admin,apikey_accounts}.go`：内置模式下内存以哨兵占位 `Dispatch.AdminKey`，发起本机回环管理调用前动态解析宿主凭据（自动兼容 `x-api-key` 与 `Bearer` JWT），移除 `admin_key` 必填校验；
    - `backend/internal/builtinmonitor/ui/assets/{dispatch-ui,supplier-editor}.js`：隐藏「管理员 Key」输入框并明示已接入内置管理员通道。
  - **单账号专属「正常恢复分组（健康分组）」+ 全局默认正常分组兜底**：
    - `backend/internal/builtinmonitor/{config,naming,dispatch_config,dispatch_status,dispatch_actions,dispatch_carry,builtin_runtime_z}.go`：在 `Config` 中新增 `account_healthy_groups`（`map[string][]int64`）与校验（去重排序、禁止将微降智 `1` / 降智 `2` 主通道绑定为健康分组）；新增 `channelCodeForAccount` 与 `channelGroupsForAccount`，未绑定账号沿用「统一命名」中的默认 `0` 通道+携带分组，已绑定账号在降智/微降智时移出专属健康分组、恢复正常时自动回到专属健康分组（无关分组全程保留），并将健康分组同步至账号生命周期状态；
    - `backend/internal/builtinmonitor/ui/{index.html,assets/naming.js,assets/app.js,assets/bulk-naming.js}`：在单账号「设置」弹窗新增「正常恢复分组（健康分组）」多选区，提供「设为当前分组」与「恢复默认」快捷按钮（随右下角「保存并完成」提交），主表「通道 / 分组」列清晰展示 `健康组已绑` 或降智时的 `恢复→目标组名`，统一命名页说明默认携带分组与单号健康分组的兜底关系，删号时同步清理 `account_healthy_groups`。
  - **智商探针复用 `sub2api-z` 原生 `codexwire` OAuth 传输**：
    - `backend/internal/builtinmonitor/{builtin_runtime_z,probe,activity}.go`、`backend/internal/service/{builtin_account_monitor_service_z,wire}.go`：为 `BuiltinOptions` 增加 `DoNativeOAuthProbe` 钩子；内置模式下 OpenAI OAuth 探针直接调用 `OpenAIGatewayService.doOpenAIHTTPTransport` + `OpenAITokenProvider` + `enforceCodexIdentityHeadersWithUA` + 账号代理，与业务流量共享完全一致的 Linux Codex CLI TLS/UA/代理，同时被动刷新 5h/7d 额度头并保留原有 SSE 判题与 503 分类；`saveProbeUse` 补充 `host == nil` 空指针保护。
  - **添加账号 / 重新授权对齐原生 OpenAI OAuth 与 Z-03 默认参数**：
    - `backend/internal/builtinmonitor/ui/assets/{add-account,standalone,app}.js`、`ui/index.html`：添加账号默认 `ws_mode` 改为 `ctx_pool`，建号 `extra` 默认显式写入 `codex_fingerprint_mode: "full"` 与 `codex_experimental_fingerprint_convergence: true`（对齐 Z-03）；授权链接生成与换票改走原生 `/api/v1/admin/openai/generate-auth-url` 与 `/api/v1/admin/openai/exchange-code`。
  - **清理无用入口、遗留文案、死代码与新增生命周期直达**：
    - `backend/internal/builtinmonitor/ui/{index.html,assets/app.js,assets/dispatch-ui.js,assets/profit.js,assets/suppliers.js}`：隐藏「插件日志」「请求指纹」「请求内容 (ctx503)」及旧指纹徽章，统一清理遗留「插件」「管理员 Key」界面文案；主表操作列新增「生命周期」直达链接（`/admin/account-lifecycle?account_id=<id>`，`target="_top"`）；
    - `frontend/src/views/admin/AccountLifecycleView.vue` 与 `AccountLifecycleView.spec.ts`：支持读取 `?account_id=<id>` 自动展开该账号生命周期档案弹窗；
    - `backend/internal/service/account_monitor_service_z.go`：已挂载 `builtinmonitor` 时不再启动旧版 30s `runSchedulerLoop` 重复定时器；删除不再使用的 `frontend/src/components/account/AccountMonitorSettingsModal.vue`。
  - **版本与新增单测**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.8`；新增 `backend/internal/builtinmonitor/healthy_groups_z_test.go`（覆盖默认兜底、单号健康分组 `正常→微降智→降智→正常` 往返与无关组保留、非法绑定微降智/降智组拦截、原生 OAuth 探针回调判题），更新 `builtin_account_monitor_service_z_test.go` 与 `AccountLifecycleView.spec.ts`。
- **验证方法与结果**（本机自动化测试、JS 语法检查、静态检查与前后端一体构建）：
  - `node --check` 遍历 `backend/internal/builtinmonitor/ui/assets/*.js`（全部 JS 资源）：**全部通过（`ALL_JS_OK`）**；
  - `go test -tags unit -count=1 ./internal/builtinmonitor/... ./migrations/... ./internal/handler/admin/... ./internal/web/...`：**全部通过**；
  - `go test -tags unit -count=1 -run "TestProvide" ./cmd/server/...`：**通过**；
  - `go test -v -tags unit -count=1 -timeout 30s -run "TestBuiltinAccountMonitor|TestLegacyPlugin|TestAccountMonitor|AccountLifecycle" ./internal/service/...`：**6/6 通过**；
  - `go vet ./internal/builtinmonitor/... ./migrations/... ./internal/repository/... ./internal/service/... ./internal/handler/... ./internal/server/... ./internal/web/... ./cmd/server/...`：**通过（0 警告）**；
  - `cd frontend && pnpm run check:i18n && pnpm exec vitest run src/views/admin/__tests__/AccountMonitorView.spec.ts src/views/admin/__tests__/AccountLifecycleView.spec.ts src/components/account/__tests__/AccountLifecycleDetailModal.spec.ts && pnpm run build`：**i18n 3/3 通过、Vitest 3 文件 6/6 通过、Vite 生产构建通过**；
  - `cd backend && go build -tags embed -o /dev/null ./cmd/server`：**前后端一体单二进制编译通过**。
- **已知限制与未验证项**：
  - 尚未在真实线上服务器（真实 PostgreSQL/Redis 与真实浏览器）实测本次 4 项新能力（单号专属健康分组实际调组往返、原生 `codexwire` 探针真实出网、原生 OAuth 添加/重授权弹窗全流程与宽/窄屏渲染效果）。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.8` 提交并推送至 `origin/main-z` 及发布标签 `v0.2.31-z.8`（由 GitHub Actions 自动构建发布多架构二进制与 Docker 镜像）。

---

## 2026-12-22 · v0.2.31-z.7 原生内置完整 `account-monitor`（v0.5.113）引擎与原版独立界面（Z-07）

- **需求**：用户实测 `v0.2.31-z.6` 简化版监控页面后，明确要求直接把现有 `sub2api/plugins/account-monitor`（v0.5.113）的**完全相同界面与全部功能**原生搬进 `sub2api-z`，作为独立页面运行（不修改原版 `AccountsView.vue`），保留付费/正常/降智/额度汇总、5h/7d 进度条、30 轮每题独立色条、状态时长时间线、连续正常、首字统计、添加账号、批量改名、按套餐应用、供应商+融合调度+真实利润+模型对比、503 统计、插件日志、全屏与独立打开等全部能力。
- **具体改动与涉及文件**：
  - **完整引擎与原版 UI 原生迁入**：
    - 新增 `backend/internal/builtinmonitor/`（原样迁入 `sub2api/plugins/account-monitor/internal/monitor/` 的 60 个生产 Go 文件 + 完整 `ui/` 静态资源并由 `assets.go` 嵌入单二进制，改包名为 `builtinmonitor` 并复用宿主 `pkg/pluginapi/v1`）；
    - 新增 `backend/internal/builtinmonitor/builtin_runtime_z.go` 并微调 `service.go` / `manual.go` / `rounds.go` / `web.go` / `ui/assets/standalone.js`：
      - 新增内置模式直连接口 `/account-monitor/api/{config,status,test,binding}`，解除前端对 `/admin/plugins` 的依赖，即使停用/卸载外部 `.s2plugin` 也能完整运行；
      - `verifyAdmin` 在内置模式下校验管理员会话并支持自定义服务监听端口；`web.go` 显式输出 `X-Frame-Options: SAMEORIGIN` 允许同源嵌入；
      - 自动冲突保护：检测到旧插件 `local.account-monitor` 仍在运行时，内置版只读加载界面与历史数据、暂缓启动重复定时循环并在顶部给出提示；在「插件管理」停用旧插件后 10 秒内自动接管全部后台定时检测、自动调度、供应商与 503 统计。
  - **进程内宿主桥接、独立加密配置与账号生命周期联动**：
    - 新增迁移 `backend/migrations/257_builtin_account_monitor.sql`（独立表 `account_monitor_builtin_config`）；
    - 扩展 `backend/internal/service/plugin_manager_legacy_export_z.go`（零修改官方 `plugin_manager.go`）：提供进程内 `inProcessHostServiceClient` 直连宿主 `pluginHostServiceServer`（复用 `plugin:kv:v1:local.account-monitor:*` 全部既有 Redis KV 数据，实现历史/色条/时间线/供应商/503/指纹零迁移无缝继承）；
    - 新增 `backend/internal/service/builtin_account_monitor_service_z.go` 及单测 `builtin_account_monitor_service_z_test.go`：首次启动自动只读继承 `sub2api_plugin_installations` 中旧插件配置并加密落库；每轮检测完成与周期同步自动写入 `account_monitor_runs`、`account_monitor_account_state` 与 `account_lifecycle_events`（`degradation_changed`），确保「账号生命周期」页面持续展示实时与历史降智情况；
    - 最小侵入挂载：`backend/internal/web/embed_on.go`（放行 `/account-monitor` 与 `/account-monitor/` 不走 Vue SPA 回退）、`backend/internal/server/router.go`（直接挂载 `/account-monitor` 与 `/account-monitor/*filepath`，不再需要 `127.0.0.1:17731` 或额外 OpenResty 反代）、`backend/internal/handler/admin/account_monitor_handler_z.go`（`ServeBuiltinHTTP`）、`backend/internal/service/{account_monitor_service_z,wire}.go` 与 `backend/cmd/server/wire_gen.go`。
  - **前端独立菜单承载**：
    - 更新 `frontend/src/views/admin/AccountMonitorView.vue` 与单测 `AccountMonitorView.spec.ts`：侧边栏「账号检测」（`/admin/account-monitor`）全高无边框同源嵌入 `/account-monitor/`（共享管理员登录态，支持页内「全屏」与「独立打开」新窗口访问 `/account-monitor/`）；同步调整中文导航标题 `nav.accountMonitor` 为「账号检测」。
  - **版本与交接文档**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.7`；同步更新 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md`。
- **验证方法与结果**（本机自动化测试、静态检查与前后端一体构建）：
  - 后端测试与静态检查：
    - `go test -tags unit -count=1 ./migrations/... ./internal/builtinmonitor/... ./internal/handler/admin/... ./internal/web/...`：**全部通过**（含 `257_builtin_account_monitor.sql` 校验）；
    - `go test -tags unit -count=1 -run "TestProvide" ./cmd/server/...`：**通过**；
    - `go test -tags unit -count=1 -run "TestBuiltinAccountMonitorHandlerAndLifecycleSync|TestEvaluateMonitorAnswer|TestGradeMonitorRound|TestComputeMonitorTargetGroups|TestAccountMonitorService|TestLegacyPluginPreviewAndIdempotentImport|AccountLifecycle" ./internal/service/...`：**全部通过**（验证 `/account-monitor/` HTML、`X-Frame-Options: SAMEORIGIN`、`standalone.js`/`defaults.js`、检测轮次写入与生命周期事件同步）；
    - `go vet ./internal/builtinmonitor/... ./migrations/... ./internal/repository/... ./internal/service/... ./internal/handler/... ./internal/server/... ./internal/web/... ./cmd/server/...`：**通过（0 警告）**；
    - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体编译通过**（单二进制同时嵌入 Vue 前端与原版 `account-monitor` 全部界面资源）。
  - 前端校验、单测与构建：
    - `pnpm run check:i18n`：**3/3 通过**；
    - `pnpm exec vitest run src/views/admin/__tests__/AccountMonitorView.spec.ts src/views/admin/__tests__/AccountLifecycleView.spec.ts src/components/account/__tests__/AccountLifecycleDetailModal.spec.ts`：**3 文件 5/5 通过（0 警告）**；
    - `pnpm run build`（`check:i18n && vue-tsc -b && vite build`）：**通过**。
  - 本机浏览器模拟数据联调：
    - 使用真实 `builtinmonitor` + 嵌入式前端 + `SecurityHeaders` 中间件在本机 `127.0.0.1:18080` 拉起临时模拟服务，经 `/login` 模拟登录进入 `/admin/account-monitor`（由用户在浏览器中直接查看确认嵌入页正常加载），验证完毕后已清理临时验证文件。
- **已知限制与未验证项**：
  - 尚未在真实线上服务器（含真实 PostgreSQL/Redis 与旧插件 `0.5.113` 实例）启动 `v0.2.31-z.7` 实测真实历史数据承接、停用旧插件自动接管及全部线上操作弹窗；
  - 若服务器上原 Nginx/OpenResty 仍有把 `/account-monitor/` 反代到 `127.0.0.1:17731` 的独立 `location` 规则，停用旧插件后需删除或注释该 `location`（改由主站默认反代直达 `sub2api-z` 的 `8080` 端口），否则反代仍会去连已关闭的 `17731` 端口。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.7` 提交并推送至 `origin/main-z` 及发布标签 `v0.2.31-z.7`（由 GitHub Actions 自动构建发布多架构二进制与 Docker 镜像）。

---

## 2026-12-22 · v0.2.31-z.6 原生降智监控与「健康分组 + 微降智/降智」三规则自动调度（Z-06 / Phase 2）

- **需求**：将独立插件 `account-monitor` 的核心降智检测与自动分组调度能力原生移植到 `sub2api-z` 独立页面与独立数据表（**零修改原版 `AccountsView.vue` 及官方表**），并采用更直观零黑盒的「全局 2 分组槽 + 单号健康分组」三规则模型：
  - 全局（按平台默认 OpenAI）仅配置 2 个槽位：`微降智分组`（可选，未设则微降智只标记不挪组）与 `降智分组`；运行模式支持 `off`（默认）/ `shadow`（影子模式：正常探测并写模拟日志，绝不挪组）/ `active`（自动调度生效）；
  - 每个 OpenAI OAuth 主账号仅绑定 1 项「健康分组（多选）」，未绑定则只检测不挪组（明示提示），支持批量勾选设置与一键将当前分组设为健康分组（自动剔除微降智/降智组）；自动跳过 Spark 影子账号（`parent_account_id IS NOT NULL`）；
  - OpenAI API Key 账号永不挪动分组，但全量支持定时/手动智商监控、色条与上游返回查看；
  - 3 条固定集合规则（保留账号上其他无关分组不动）：`正常` → 移出微降智/降智组并放回健康分组；`微降智` → 移出健康/降智组并放入微降智组；`降智` → 移出健康/微降智组并放入降智组；
  - 预置用户线上正在使用的 3 道核心题目（`Ciallo 暗号` / `糖果推理` / `tibo探针`），并联动 Z-05 生命周期事件（状态变化自动记录 `degradation_changed`）。
- **具体改动与涉及文件**：
  - **独立数据库迁移与预置题库（不改动官方表结构）**：
    - 新增 `backend/migrations/256_account_monitor.sql` 及单测 `account_monitor_migration_test.go`：幂等创建 `account_monitor_config`、`account_monitor_questions`、`account_monitor_policies`、`account_monitor_account_state`、`account_monitor_runs`、`account_monitor_dispatch_logs` 6 张独立表，并按 `WHERE NOT EXISTS` 幂等预置 OpenAI 默认配置（`dispatch_mode = 'off'`）、3 道内置题目及 `默认策略`。
  - **后端领域规则、仓储、原生探测引擎、调度服务与管理接口**：
    - 新增 `backend/internal/service/account_monitor_types_z.go`：定义监控配置/题库/策略/单号状态/探测记录/调度日志模型，以及纯函数 `EvaluateMonitorAnswer`（支持 `contains` / `number` / `exact` / `regex`）、`GradeMonitorRound`（区分 `judge` 与 `observe`）与 `ComputeMonitorTargetGroups`（3 条固定集合规则，严格保留无关分组、未绑健康组/API Key 永不挪组）；
    - 新增 `backend/internal/repository/account_monitor_repo_z.go`：实现 6 张监控表完整 CRUD、live 账号与分组加载（自动过滤 `parent_account_id IS NULL` 跳过 Spark 影子号并纳管 OAuth 主号与 API Key）、最近 N 轮智商窗口查询及 `ops_error_logs` 503 计数查询；
    - 新增 `backend/internal/service/account_monitor_probe_z.go`：复用 `sub2api-z` 既有 `codexwire` Linux CLI TLS/指纹通道发起 OAuth 探测，支持 API Key 的 Responses / Chat Completions 探测、SSE 与 JSON 响应解析及脱敏 `response_preview` 截取；
    - 新增 `backend/internal/service/account_monitor_service_z.go` 及单测 `account_monitor_service_z_test.go`：实现完整看板汇总（含付费号正常率与按充值地区正常率/可升级存活率）、题库/策略 CRUD 与引用冲突保护（`409` 返回具体引用名称列表，支持 `force_unbind=true` 解绑并删除）、题库拖拽重排与 JSON 导入导出、批量设置健康分组（`set` / `clear` / `from_current`）、单号/批量并发探测、降智/恢复连续轮数状态机、微降智复查与降智冷却、503 观察转微降智、命中状态码停调与一键恢复、正常池最低保留熔断、`shadow` 影子日志与 `active` 实际挪组、30s 后台定时巡检调度器以及向 `AccountLifecycleService` 写入 `degradation_changed` 事件；
    - 新增 `backend/internal/handler/admin/account_monitor_handler_z.go` 及单测 `account_monitor_handler_z_test.go`，在 `backend/internal/server/routes/admin.go` 注册 `/api/v1/admin/account-monitor/*` 全部接口；
    - 同步更新 Wire 注入与生命周期清理：`backend/internal/repository/wire.go`、`backend/internal/service/wire.go`、`backend/internal/handler/{handler,wire}.go`、`backend/cmd/server/{wire,wire_gen,wire_gen_test}.go`。
  - **前端独立页面、4 标签设置弹窗与双语 i18n（零改动 `AccountsView.vue`）**：
    - 新增 `frontend/src/api/admin/accountMonitor.ts` 并导出至 `frontend/src/api/admin/index.ts`；
    - 新增 `frontend/src/i18n/locales/{zh,en}/admin/accountMonitor.ts` 并挂载 `admin/index.ts` 与 `common.ts`（`nav.accountMonitor`）；
    - 新增 `frontend/src/components/account/AccountMonitorSettingsModal.vue`：4 标签页（调度与分组含三规则说明卡与 503/停调/熔断配置、题库管理含拖拽与键盘排序/JSON 导入导出/删除引用冲突提示与解绑删除、检测策略与状态槽位、调度与影子日志），统一草稿编辑与「保存并完成」；
    - 新增 `frontend/src/views/admin/AccountMonitorView.vue` 及单测 `AccountMonitorView.spec.ts`：顶部运行模式与双槽位状态条、6 项 KPI 概览卡与可展开地区正常率面板、`OAuth 主账号 / API Key（仅测智商）/ 全部账号` 分页、多维筛选（含未绑定健康分组/可升级/快到期/停调）、勾选批量操作条（批量检测 / 批量设健康分组 / 一键当前分组设为健康分组）、智商色条点击查详情与脱敏上游返回弹窗、单账号监控与健康分组弹窗、以及「从旧插件导入」只读预览与一键导入弹窗；
    - 最小侵入挂载：`frontend/src/router/index.ts`（`/admin/account-monitor`）与 `frontend/src/components/layout/AppSidebar.vue`（侧边栏菜单项）。
  - **旧插件数据一键只读预览与幂等导入（`local.account-monitor`）**：
    - 新增 `backend/internal/service/plugin_manager_legacy_export_z.go`（只读封装 `PluginManager` 解密配置与读取 `PluginKVStore`，零改动官方 `plugin_manager.go`）；
    - 新增 `backend/internal/service/account_monitor_legacy_import_z.go` 及单测 `account_monitor_legacy_import_z_test.go`：提供 `GET /legacy-plugin/preview` 与 `POST /legacy-plugin/import`，支持分项勾选导入旧插件全局分组槽/阈值、题库、策略、单号状态/地区/取消续订/停调、以旧插件正常通道组初始化 OAuth 健康分组、历史探测轮次（保留原始 `created_at` 与脱敏返回，按时间窗去重）、调度事件日志，并将历史 `timeline/*` 中的降智段按原始时间回填到 `account_lifecycle_events`（`source = 'monitor_import'`，可重复执行且绝不修改旧插件数据、绝不自动开启 `active` 调组）。
  - **账号生命周期补齐降智监控情况**：
    - 更新 `backend/internal/service/account_lifecycle_service_z.go`、`backend/internal/repository/account_lifecycle_repo_z.go` 与 `backend/internal/handler/admin/account_lifecycle_handler_z.go`：在 `ListAccounts` 与 `GetDetail` 中联表汇总 `account_monitor_account_state`、`account_monitor_runs` 与 `degradation_changed` 事件，返回单号降智状态/最近轮次/最近降智时间/连续正常天数/降智次数/总轮次/智商通过率及详情页最近 15 轮智商色条；支持按 `monitor_status`（含 `ever_degraded`）筛选；删号归档时若无 403/401/过期且当前监控状态为 `degraded` 自动推断淘汰原因为 `degraded`；
    - 更新 `frontend/src/api/admin/accountLifecycle.ts`、`frontend/src/i18n/locales/{zh,en}/admin/accountLifecycle.ts`、`frontend/src/views/admin/AccountLifecycleView.vue`（新增「降智监控分布」概览卡、「降智状态」筛选下拉、「降智情况」表格列）及 `frontend/src/components/account/AccountLifecycleDetailModal.vue`（头部降智状态徽章 + 「降智监控与智商记录」汇总与色条卡片）。
  - **版本与交接文档**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.6`；同步更新 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md`。
- **验证方法与结果**（本机自动化测试、静态检查与前后端一体构建）：
  - 后端单测与静态检查：
    - `go test -tags unit -count=1 ./migrations/... ./internal/handler/admin/...`：**全部通过**（含 `256_account_monitor.sql` 迁移校验与 `409` 删除冲突/参数校验 handler 单测）；
    - `go test -tags unit -count=1 -run "TestProvide" ./cmd/server/...`：**通过**（验证 Wire `provideCleanup` / `AppLifecycle` 含 `AccountMonitorService` 无 panic）；
    - `go test -tags unit -count=1 -run "TestEvaluateMonitorAnswer|TestGradeMonitorRound|TestComputeMonitorTargetGroups|TestAccountMonitorService|TestLegacyPluginPreviewAndIdempotentImport|AccountLifecycle|ComputeLifecycle|InferAccountArchiveReason" ./internal/service/...`：**全部通过**（含 4 种答题匹配、判题/观察分级、三规则集合计算与无关组保留、API Key 与未绑号永不挪组、删除引用保护与 `force_unbind`、`shadow` vs `active` 调度、`from_current` 批量健康分组、最低保留熔断、旧插件预览与幂等导入含历史生命周期事件回填及生命周期全套单测）；
    - `go vet ./migrations/... ./internal/repository/... ./internal/service/... ./internal/handler/... ./internal/server/routes/... ./cmd/server/...`：**通过（0 警告）**。
  - 前端校验、单测与一体构建：
    - `pnpm run check:i18n`：**3/3 通过**（中英文 schema 完全一致、无空叶子、无断引用）；
    - `pnpm exec vitest run src/views/admin/__tests__/AccountMonitorView.spec.ts src/views/admin/__tests__/AccountLifecycleView.spec.ts src/components/account/__tests__/AccountLifecycleDetailModal.spec.ts`：**3 文件 7/7 通过（0 警告）**（验证 OAuth/API Key 分页、未绑提示、一键当前分组设健康分组、单号检测、点击智商色条查看上游返回预览、旧插件预览与一键导入弹窗，以及生命周期列表中的降智状态与通过率展示）；
    - `pnpm run build`（含 `check:i18n && vue-tsc -b && vite build`）：**通过**（产物写入 `backend/internal/web/dist`）；
    - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体编译通过**。
- **已知限制与未验证项**：
  - 本次尚未迁移独立插件中的「外部供应商（余额/账单/利润/融合调度）」模块，留作下一阶段（`v0.2.31-z.7` 候选）在原生监控之上按需落地；
  - 尚未在真实 PostgreSQL 数据库上运行 `256_account_monitor.sql` 迁移与真实 OpenAI OAuth / API Key 账号探测（建议上线后先开 `shadow` 影子模式与旧插件并行观察 1–2 天再切 `active`）；
  - 尚未在真实浏览器中打开 `/admin/account-monitor` 人工查验桌面/窄屏渲染与拖拽交互（关键交互与状态已由 Vitest 覆盖）。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.6` 提交并推送至 `origin/main-z` 及发布标签 `v0.2.31-z.6`（由 GitHub Actions 自动构建发布多架构二进制与 Docker 镜像）。

---

## 2026-12-22 · v0.2.31-z.5 原生账号生命周期管理与历史复盘（Z-05 / Phase 1）

- **需求**：作为后续渐进式收编外部资产台账（`/zlux/test`）与降智检测插件（`account-monitor`）的第一阶段零风险底座，在 `sub2api-z` 中以「独立新表 + 独立文件 + 最小侵入钩子」落地完整的**账号生命周期管理与历史复盘**模块：区分「当前使用（在役）」与「历史账号（已软删除/归档）」，支持今日 / 近 7 天 / 近 30 天 / 全生命周期（All-time） / 自定义区间统计，覆盖三套费用口径、Token 构成与缓存命中率、有效成功率（剔除 429）与总成功率、401/403/429/503/5xx 错误拆解、TTFT/平均耗时、存活天数、删号自动归档快照、同邮箱多服役周期关联、关键生命周期事件时间线与可编辑复盘档案（预留注册时间、升级状态、批次、月费/ROI 与降智事件槽位）。
- **具体改动与涉及文件**：
  - **独立数据库迁移（不改动官方表结构）**：
    - 新增 `backend/migrations/255_account_lifecycle.sql` 及单测 `account_lifecycle_migration_test.go`：幂等创建 `account_lifecycle_profiles`（单号档案与删前分组/代理/状态快照）、`account_lifecycle_daily_stats`（按日永久归档统计，避免日志清理或删号后丢账）、`account_lifecycle_events`（生命周期事件流水，预留 `degradation_changed` 事件类型）及 `account_lifecycle_sync_state`（同步水位状态）。
  - **后端仓储、聚合服务与最小侵入钩子**：
    - 新增 `backend/internal/repository/account_lifecycle_repo_z.go`：实现全量账号档案同步（自动纳管既有在役与已软删除历史账号，回填 `first_used_at`）、`usage_logs` + `ops_error_logs` 按日 `FULL OUTER JOIN` 聚合滚算（全量回填采用 `GREATEST` 保护被清理日志的历史总账，近 2 天增量滚算保持实时准确）、在役/历史/全部队列与聚合概览查询（含归档死因分布）、单号全维度详情、每日趋势、事件分页、同邮箱关联历史及档案更新；
    - 新增 `backend/internal/service/account_lifecycle_service_z.go` 及单测 `account_lifecycle_service_z_test.go`：实现后台每 5 分钟增量滚算 + 首次自动全量回填、非阻塞异步事件写入队列（随 `AppLifecycle` 优雅排空）、衍生指标计算（有效/总成功率、缓存命中率、ROI 回本倍数、存活天数）、删号淘汰原因自动推断（过期 / 403 / 401 / 手动）以及兼容通道/套餐前缀（如 `0-plus-user@example.com`）的邮箱与套餐提取；
    - 最小侵入挂载点：`backend/internal/service/{admin_service,admin_account,ratelimit_service,openai_gateway_service,openai_oauth_401_recovery_z}.go`（通过可选 setter 注入，不破坏任何既有构造函数与单测；覆盖建号、修改状态/调度/代理/分组、删号前捕获 `account_groups` 分组快照并推断淘汰原因、清错/标错、运行期 401/403/429/503 阻塞与 401 单飞自愈事件）；
    - 新增 `backend/internal/handler/admin/account_lifecycle_handler_z.go` 及单测 `account_lifecycle_handler_z_test.go`，在 `backend/internal/server/routes/admin.go` 注册 `/api/v1/admin/account-lifecycle`（列表、手动刷新/全量回填、单号详情、事件分页、档案更新）；
    - 同步更新 Wire 注入：`backend/internal/repository/wire.go`、`backend/internal/service/wire.go`、`backend/internal/handler/{handler,wire}.go`、`backend/cmd/server/{wire,wire_gen,wire_gen_test}.go`。
  - **前端界面与双语 i18n**：
    - 新增 `frontend/src/api/admin/accountLifecycle.ts` 并导出至 `frontend/src/api/admin/index.ts`；
    - 新增 `frontend/src/i18n/locales/{zh,en}/admin/accountLifecycle.ts` 并同步挂载 `admin/index.ts`、`common.ts`（`nav.accountLifecycle`）与 `admin/accounts.ts`（`viewLifecycle`）；
    - 新增 `frontend/src/views/admin/AccountLifecycleView.vue` 及单测 `AccountLifecycleView.spec.ts`：顶部「当前使用 / 历史账号 / 全部账号」切换 + 时间区间 pills + 刷新聚合/全量回填、5 项队列概览 KPI 卡、可点击筛选的历史归档死因分布条、筛选/排序工具栏与全周期数据表格；
    - 新增 `frontend/src/components/account/AccountLifecycleDetailModal.vue` 及单测 `AccountLifecycleDetailModal.spec.ts`：身份与代理/分组快照头部、6 节点生命周期里程碑条、同邮箱历史服役记录一键切换条、4 项核心 KPI 卡（三套费用+ROI / Token 细分+缓存命中率 / 有效与总成功率+TTFT / 上游错误拆解）、每日趋势双轴图、模型与端点分布、事件时间线及可编辑复盘档案（取消丢弃草稿、保存失败保留草稿并报错）；
    - 最小侵入挂载：`frontend/src/router/index.ts`（`/admin/account-lifecycle`）、`frontend/src/components/layout/AppSidebar.vue`（侧边栏菜单项）、`frontend/src/components/admin/account/AccountActionMenu.vue` 与 `frontend/src/views/admin/AccountsView.vue`（账号操作菜单新增「生命周期档案」入口）。
  - **版本与交接文档**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.5`；同步更新 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md`。
- **验证方法与结果**（本机自动化测试、静态检查与前后端一体构建）：
  - 前端校验与构建：
    - `pnpm run check:i18n`：**3/3 通过**（中英文 schema 一致、无空叶子、无断引用）；
    - `pnpm exec vitest run src/views/admin/__tests__/AccountLifecycleView.spec.ts src/components/account/__tests__/AccountLifecycleDetailModal.spec.ts`：**2 文件 4/4 通过（0 警告）**（验证在役/历史切换、区间切换、详情渲染、取消丢弃草稿、失败保留草稿与同邮箱切换）；
    - `pnpm run build`（含 `check:i18n && vue-tsc -b && vite build`）：**通过**（产物写入 `backend/internal/web/dist`）。
  - 后端单测、静态检查与一体编译：
    - `go test -tags unit -count=1 ./migrations/... ./internal/handler/admin/...`：**全部通过**；
    - `go test -tags unit -count=1 -run "TestProvide" ./cmd/server/...`：**通过**（验证 `provideCleanup` / `AppLifecycle` 含 `AccountLifecycleService` 无 panic）；
    - `go test -tags unit -count=1 -run "AccountLifecycle|ComputeLifecycle|InferAccountArchiveReason|OpenAI401Recovery|EdgeChallenge" ./internal/service/...`：**全部通过**（含衍生指标、归档推断、带前缀邮箱提取、删前快照与事件落库）；
    - `go vet ./migrations/... ./internal/repository/... ./internal/service/... ./internal/handler/... ./internal/server/routes/... ./cmd/server/...`：**通过（0 警告）**；
    - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体编译通过**。
- **已知限制与未验证项**：
  - 本机命令沙箱禁止 `127.0.0.1` 回环 TCP 监听，因此 `cmd/server` 中依赖本地监听端口的 `TestShutdownServer_BlueGreenDrain...` 未在本次沙箱内执行；
  - 尚未在真实 PostgreSQL 数据库实例执行 `255_account_lifecycle.sql` 迁移与真实历史账号/日志回填 SQL 实测；
  - 尚未在本地启动完整服务并在真实浏览器中打开 `/admin/account-lifecycle` 检查桌面/窄屏渲染与真实接口交互（组件交互已由 Vitest 覆盖）。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.5` 本地代码变更与前后端构建验证，待确认提交、推送并按需打标签发版。

---

## 2026-12-22 · v0.2.31-z.4 账号安全三项加固（出口 IP 时区改写 / 边缘 403 豁免 / OAuth 401 单飞恢复，Z-04）

- **需求**：在已推送 `v0.2.31-z.3`（`ebc011517`）的基础上，从 `zuchengchen/sub2api`（`41863ade5`）按最小侵入原则移植三项对账号安全收益最高的能力，不引入 SIWC/BPS 等高侵入重耦合体系：
  1. **出口 IP 自动解析请求时区 + 客户端本地时间改写 + 停止 WS 透传 `Accept-Language`**（含后台账号编辑页时区覆盖与生效来源展示）；
  2. **边缘/反爬 403 挑战页豁免**（补充官方 `v0.2.31` 仅识别 `<!doctype html`/`<html` 的空缺，覆盖 `<head>` 片段与纯文本 Cloudflare/JS 挑战，避免连环处罚同出口账号）；
  3. **OpenAI OAuth 请求期 HTTP 401 单飞自愈**（优先从 DB 复用并发/后台刚刷新的新 token，否则通过 `OAuthRefreshAPI` 互斥刷新一次并重放，避免并发 401 刷新风暴与误判掉线）。
- **具体改动与涉及文件**：
  - **出口 IP 时区解析、客户端本地时间改写与 `Accept-Language` 收敛**：
    - `backend/internal/config/config.go`：新增 `gateway.disable_openai_client_local_time_rewrite`（默认 `false`）与 `gateway.openai_request_timezone_fallback`（默认 `America/Los_Angeles`）；
    - `backend/internal/repository/proxy_probe_service.go`、`backend/internal/service/{admin_service,proxy,proxy_latency_cache,admin_proxy}.go`、`backend/internal/handler/dto/{types,mappers}.go`：代理出口探测采集 ip-api 的 `timezone` 字段并写入 `proxy:latency` 共享缓存与代理 DTO；
    - 新增 `backend/internal/service/{openai_request_timezone,openai_local_time_rewrite,openai_local_time_rewrite_history,openai_local_time_helpers_z}.go` 及配套单测：按「账号手动覆盖 → 代理出口缓存 → 直连出口缓存 → 可配置兜底」解析时区；后台 `OpenAIRequestTimezoneRefreshWorker` 每小时刷新活跃代理与直连出口时区；自动改写非官方客户端请求中的 `environment_context` / `current_date` / `current_time` / `user_location` 时区（官方 Codex CLI 原生请求保持原样）；
    - `backend/internal/service/{openai_gateway_service,openai_gateway_forward,openai_gateway_chat_completions,openai_ws_forwarder_ingress,openai_ws_v2_passthrough_adapter}.go`：注入 `requestTimezoneResolver` 并在 Responses / Chat Completions / WS ingress / WS v2 passthrough 全路径挂载本地时间改写；
    - `backend/internal/service/openai_ws_forwarder_payload.go`：移除 WS 握手复制客户端 `accept-language` 头的逻辑（HTTP 出站已由 `v0.2.31-z.2` 的 `openai_codex_identity.go` 剥离）；
    - `backend/internal/service/admin_account.go`、`backend/internal/handler/admin/{account_handler,account_codex_import,openai_oauth_handler}.go`：在创建/更新/批量更新/OAuth 换票/Codex 导入全入口校验 `extra.openai_request_timezone` 为合法 IANA 时区；
    - `backend/internal/service/wire.go`、`backend/cmd/server/{wire,wire_gen,wire_gen_test}.go`：注册 `ProvideOpenAIRequestTimezoneResolver` / `ProvideOpenAIRequestTimezoneRefreshWorker` 并接入 `AppLifecycle` 停机排空清理；
    - 前端新增 `frontend/src/components/account/OpenAIRequestTimezoneField.vue` 及单测；更新 `frontend/src/types/index.ts`、`frontend/src/components/account/EditAccountModal.vue`、`frontend/src/i18n/locales/{zh,en}/admin/accounts.ts`，在 OpenAI 账号编辑弹窗提供 IANA 时区覆盖与实时来源提示（手动覆盖 / 代理出口 / 直连出口 / 回退默认值）。
  - **边缘/反爬 403 豁免**：
    - 新增 `backend/internal/service/openai_403_edge_challenge.go` 与 `ratelimit_service_403_edge_test.go`；
    - `backend/internal/service/ratelimit_service.go`：在 `handleOpenAI403` 的 `isHTMLResponse` 检查之后追加 `isOpenAIEdgeChallenge403(responseBody)`，对 `<head>` meta refresh 片段及纯文本 Cloudflare/JS 挑战页跳过账号 403 计数与临时冷却（返回 `shouldDisable = false`，JSON 账号级 403 仍照常计次冷却与停用）。
  - **OpenAI OAuth HTTP 401 单飞恢复**：
    - 新增 `backend/internal/service/openai_oauth_401_recovery_z.go` 与 `openai_oauth_401_recovery_z_test.go`；
    - `backend/internal/service/openai_plugin_transport.go`：`doOpenAIUpstream` 统一经由 `doOpenAIUpstreamWith401Recovery` 包裹 `doOpenAIUpstreamOnce`，仅对可重放请求体（`Body == nil || Body == http.NoBody || GetBody != nil`）且排除模型权限类 401（`model_not_found`/`unsupported_model`/`param=model`）执行最多「DB 新 token 重放 1 次 + `OAuthRefreshAPI.RefreshIfNeeded` 互斥单飞刷新重放 1 次」，刷新前保留压缩前原始 Body/Header 快照与 source-build 认证身份上下文，第三次 401 立刻终止；
    - 顺带补齐 `v0.2.31-z.2` 遗留测试 `codex_source_build_auth_identity_test.go` 所依赖的 `recoverOpenAIOAuthHeaders` 与单测夹具，使其在 `-tags unit` 下恢复编译并通过。
  - **版本与交接文档**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.4`；同步更新 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md`。
- **验证方法与结果**（本机自动化测试、静态检查与前后端一体构建）：
  - 前端校验与构建：
    - `pnpm run check:i18n`：**3/3 通过**（中英文 schema 一致、无空叶子、无断引用）；
    - `pnpm exec vitest run src/components/account/__tests__/{OpenAIRequestTimezoneField,EditAccountModal,CreateAccountModal,BulkEditAccountModal}.spec.ts`：**4 文件 246/246 通过**；
    - `pnpm run build`（含 `check:i18n && vue-tsc -b && vite build`）：**通过**（产物写入 `backend/internal/web/dist`）。
  - 后端单测、静态检查与一体编译：
    - `go test -tags unit -count=1 ./internal/config/... ./internal/handler/dto/... ./internal/handler/admin/... ./cmd/server/...`：**全部通过**；
    - `go test -tags unit -count=1 -run "OpenAI401Recovery|CodexSourceBuild|OpenAIRequestTimezone|OpenAILocalTime|GPTClientLocalTime|EdgeChallenge" ./internal/service/...`：**全部通过**（含并发 5 路 401 仅触发 1 次刷新、DB 重读免刷新、不可重放体跳过、模型权限 401 跳过、第三次 401 终止、出口时区解析、时间改写与边缘 403 豁免）；
    - `go test -tags unit -count=1 -run "OpenAIHTML403|Cloudflare1010|OpenAIChatSessionID|OpenAIWS" ./internal/service/...`：**全部通过**；
    - `go vet ./internal/config/... ./internal/repository/... ./internal/handler/... ./internal/service/... ./cmd/server/...`：**通过（0 警告）**；
    - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体编译通过**。
- **已知限制与未验证项**：
  - 本次前端 `OpenAIRequestTimezoneField` 与编辑弹窗已通过 Vitest 组件测试及 `vue-tsc`/Vite 生产构建，但尚未在本地启动 `sub2api-z` 服务并在真实浏览器中打开编辑弹窗手工核对桌面/窄屏渲染效果；
  - 尚未在真实线上代理与真实 OpenAI OAuth 账号环境验证 ip-api 定时探测写 Redis、真实边缘 403 挑战页与真实 401 过期 token 刷新恢复；
  - 尚未推送 `origin/main-z` 或打 `v0.2.31-z.4` 标签。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.4` 本地提交，待用户确认后推送远端并打 `v0.2.31-z.4` 标签发版。

---

## 2026-12-22 · v0.2.31-z.3 对齐 OpenAI OAuth 默认参数与前端实验性线协议投影开关（Z-03）

- **需求**：对照参考仓库 `zuchengchen/sub2api`（`41863ade5`），将 `sub2api-z` 前后端在 OpenAI OAuth 默认 **WS mode**、**Codex 指纹收敛**与**实验性线协议投影**上的参数与界面彻底对齐，修复 `v0.2.31-z.2` 中前端仍默认显示 `off` 且关闭时删键导致与后端默认 `full` 不一致的问题。
- **具体改动与涉及文件**：
  - **前端账号弹窗与双语 i18n**：
    - `frontend/src/components/account/CreateAccountModal.vue`、`EditAccountModal.vue`、`BulkEditAccountModal.vue`：
      - OpenAI OAuth 默认 `WS mode` 改为 `ctx_pool`（API Key 保持默认 `off`）；
      - `Codex 指纹收敛` 默认选中与缺省回显改为 `full`，提交时无论选 `off` 或其他模式均显式落键 `extra.codex_fingerprint_mode`（避免删键后被后端缺省当成 `full`）；
      - 新增「实验性线协议投影」开关（`extra.codex_experimental_fingerprint_convergence`，默认 `true`，覆盖新建、编辑回显/保存与批量编辑勾选/重置全路径）。
    - `frontend/src/i18n/locales/zh/admin/accounts.ts`、`en/admin/accounts.ts`：更新 `codexFingerprintModeDesc` / `codexFingerprintOff` / `codexFingerprintFull` 文案，新增 `codexFingerprintConvergence` 与 `codexFingerprintConvergenceDesc`。
    - `frontend/src/components/account/__tests__/BulkEditAccountModal.spec.ts`：对齐批量编辑选 `off` 显式落键测试，并新增默认 `full` 与独立切换 `codex_experimental_fingerprint_convergence` 断言。
  - **后端默认参数与契约测试**：
    - `backend/internal/service/account.go`：`IsOpenAIResponsesWebSocketV2Enabled()` 在所有 WS 开关键均缺失时对 OpenAI OAuth/SetupToken 默认返回 `true`（显式 `false` 或 `mode=off|http_bridge` 仍关闭；API Key 保持默认 `false`），与前端默认 `ctx_pool` 完全一致。
    - `backend/internal/config/config.go`：`gateway.openai_ws.prewarm_generate_enabled` 默认值改为 `true`。
    - `backend/internal/service/{account_openai_passthrough_test,openai_account_scheduler_test,openai_ws_protocol_resolver_test,openai_ws_forwarder_v2_execution_scope_test,openai_ws_forwarder_success_test}.go`：更新旧原版测试中依赖 OAuth 默认关闭 WS、默认 `codex_cli_rs` 或下划线 `session_id` 别名头的断言，对齐新契约。
  - **版本与交接文档**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.3`；同步更新 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md`。
- **验证方法与结果**：
  - 前端双语与单元测试：
    - `pnpm run check:i18n`：**3/3 通过**；
    - `pnpm exec vitest run src/components/account/__tests__/{CreateAccountModal,EditAccountModal,BulkEditAccountModal}.spec.ts`：**242/242 通过**；
    - `pnpm run build`（含 `check:i18n && vue-tsc -b && vite build`）：**通过**（产物写入 `backend/internal/web/dist`）。
  - 后端单元测试与一体编译：
    - `go test -count=1 ./internal/config/...`：**通过**（2.12s）；
    - `go test -count=1 -run "TestAccount_IsOpenAIResponsesWebSocketV2Enabled|TestAccount_ResolveOpenAIResponsesWebSocketV2Mode|TestOpenAIGatewayService_SelectAccountWithScheduler_RequiredWSV2_NoAvailableAccount|TestOpenAIGatewayService_Forward_WSv2_OAuthStoreFalseByDefault|TestOpenAIGatewayService_Forward_WSv2_OAuthHonorsAccountUserAgent|TestOpenAIGatewayService_Forward_WSv2_HeaderSessionFallbackFromPromptCacheKey|TestOpenAIGatewayService_Forward_WSv2_ExecutionScopeUsesOriginalIdentity|TestOpenAIWSProtocolResolver_Resolve" ./internal/service/...`：**全部通过**（2.16s，连同首轮整组 WS 回归用例一起覆盖）；
    - `go build -tags embed -o /dev/null ./cmd/server`：**前后端一体编译通过**。
- **已知限制与未验证项**：
  - 本次前端交互与表单序列化已通过 242 项 Vitest 组件测试与 `vue-tsc`/Vite 构建校验，但尚未启动 `sub2api-z` 本地服务在真实浏览器中打开账号弹窗手工点击验证（桌面/窄屏渲染待本地实跑确认）；
  - 尚未推送 `origin/main-z` 或打 `v0.2.31-z.3` 标签触发远端 Release 构建。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.3` 本地提交。

---

## 2026-12-21 · v0.2.31-z.2 完成 Codex 全链路指纹移植（Z-02 / 模块 B1–B4）

- **需求**：在 `v0.2.31-z.1`（模块 A 底层传输）基础上，将 `zuchengchen/sub2api` (`41863ade5`) 的 Codex 应用层与会话全链路指纹（B1 账号设备画像与深度身份收敛、B2 Turn 元数据/State 归属与响应排除头、B3 非原生请求合成与 Rust serde 键序/抖动、B4 辅助端点契约闭环）分两批完整移植至 `sub2api-z` 的 `main-z` 分支；版本策略完全按大佬白名单锁定在已验证的 `0.166.0`（官方 Linux Codex CLI 口径），并登记后续在 Ubuntu 装真 CLI 抓包升级新版本的维护要求。
- **具体改动与涉及文件**：
  - **第一批提交（commit `9785eddab`，B1 + B2 + B4）**：
    - **默认身份与版本白名单**：`backend/internal/pkg/openai/request.go`（`CodexDefaultOriginator = CodexTUIOriginator`）、`backend/internal/service/openai_gateway_service.go`（`codexCLIUserAgentSuffix = " (Ubuntu 26.4.0; x86_64) xterm-256color"`、尾段 `(codex-tui; 0.166.0)`、`codexCLIVersion = "0.166.0"`）、`backend/internal/service/codex_wire_profile.go`、`openai_codex_version_sync_service.go`、`setting_gateway_runtime.go`（自动同步仅放行 `verifiedCodexWireProfile` 白名单 `0.163.0`/`0.164.0`/`0.166.0`）。
    - **Linux CLI 设备画像与默认 `full` 收敛**：新增 `backend/migrations/254_backfill_codex_fingerprint_default_full.sql`、`backend/internal/config/codex_wire_z.go`、`backend/internal/service/{codex_device_profile,codex_session_identity,codex_source_build_identity,openai_codex_fingerprint_convergence,openai_codex_http_identity,openai_oauth_owner}.go`；升级 `openai_codex_fingerprint.go`、`openai_codex_identity.go`、`openai_codex_account_identity.go`（默认 `full`、UUIDv7 保形、`<thread_id>:<window_number>` 保形、24h 同会话锁定、HTTP 补齐 `session-id`/`thread-id`/`x-codex-parent-thread-id`/`x-openai-subagent` 并剥离非官方 `x-codex-installation-id` 与下划线 `session_id` 头）。
    - **Turn 元数据 / State 归属与响应排除头**：新增 `backend/internal/service/{openai_codex_turn_identity,openai_codex_turn_state_commit,openai_codex_wire_metadata,openai_codex_response_exclusions}.go`，升级 `openai_codex_turn_metadata.go`（复刻 `CodexTurnMetadataPayload` Rust serde 键序）与 `openai_codex_turn_state.go`（SHA-256 `(seed, state)` + `openAIOAuthOwner` 归属校验 + WS `response.metadata.headers` 交付登记），并在 `openai_ws_pool.go` 将 `x-codex-exclude*` 纳入连接池兼容分桶。
    - **OAuth / Quota / Models 辅助端点闭环**：`backend/internal/repository/openai_oauth_service.go`（换票改走 `createOpenAICodeExchangeClient` 无 UA/Originator + WHATWG 字段序；刷新改为 JSON 契约带 `refresh_reason` 无 `scope` + `CodexAuthIdentityForContext`）、`backend/internal/service/openai_oauth_service.go`、`openai_quota_service.go`（移除 `Codex Desktop` 与 `Sec-Fetch-*` 浏览器伪装头，统一使用 Codex CLI 设备画像 UA）、`openai_codex_models_service.go`。
    - **网关与 WS 挂载点**：最小侵入接入 `openai_gateway_{forward,passthrough,messages,chat_completions}.go`、`openai_ws_{forwarder_v2,forwarder_payload,forwarder_ingress,v2_passthrough_adapter,http_bridge}.go`，清理 `openai_codex_tls_z.go` 中的重复声明。
  - **第二批提交（B3 + 版本 `0.2.31-z.2` + 文档）**：
    - **官方目录与 0.163 稳定基线**：新增 `backend/internal/pkg/openai/{codex_catalog.go,codex_catalog_models.json,codex_catalog_test.go,codex_instructions_z.go,instructions_gpt5_5_0_163.txt}`。
    - **非原生请求合成与 `WireProfile` 规则**：新增 `backend/internal/service/{codex_request_synth.go,codex_official_tools_0_163.json,codex_synth_helpers_z.go,image_token_estimate.go}` 及配套单测；扩展 `openai_gateway_request_body.go`（保留 `v0.2.31` 的 `prompt_cache_breakpoint` 清理并支持按 wire profile 处理 `internal_chat_message_metadata_passthrough`）与 `openai_codex_transform.go`（`WireProfile` 去重相邻 `configuration_update` 与清理非 lite `content_item_metadata`）；接入 `openai_gateway_{forward,messages,chat_completions}.go`（含 OAuth 扩展头白名单 `allowOpenAIClientHeader`、流式上下文超限返回 200 SSE `response.failed`、Messages 桥接 `ensureCodexBaseInstructionsFirstInBody`）。
    - **Rust serde 顶层 / WS 帧键序与 `client_metadata` 抖动**：新增 `backend/internal/service/openai_codex_frame.go` 及测试；HTTP 合成体接入 `reorderCodexRequestTopLevelJSON` + `reorderCodexClientMetadataJSON`，原生改造体接入 `restoreOpenAIUpstreamJSONTopLevelOrder`，WS `response.create` 与 prewarm 帧接入 `marshalCodexWSCreateFrame`，WS→HTTP 桥接接入顶层键序重排。
    - **版本与交接文档**：`backend/cmd/server/VERSION` 递增至 `0.2.31-z.2`；同步更新 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md`。
- **验证方法与结果**（本机沙箱内自动化测试与编译，零新增第三方依赖）：
  - `go build -o /dev/null ./cmd/server`：**通过**；
  - `go test -count=1 ./internal/pkg/openai/... ./internal/config/...`：**全部通过**（含 `TestCodexCatalogPinnedHash` 等全部包内单测）；
  - `go test -count=1 -run "TestIsCodexOAuthAccountScope|TestCodexFullSynthesis|TestCodexSynth|TestCodexFrame|TestCodexBodyKeyOrder|TestMarshalCodexWSCreateFrame|TestReorderCodex|TestCodexCatalog|TestCodexWireProfile|TestOpenAICodexVersionSync|TestCodexSessionIdentity|TestCodexSourceBuildAuthIdentity|TestCodexFingerprint|TestCodexAccountIdentity|TestCodexTurnIdentity|TestCodexTurnMetadata|TestCodexTurnState|TestCodexResponseExclusions|TestCodexWireMetadata|TestCodexForkKeepsParentPromptCacheKeyUpstream|TestOpenAIGatewayService_CodexFingerprint|TestOpenAIGatewayService_BuildOpenAIWSHeadersDeviceMode|TestOpenAIGatewayService_Forward_WSv2_CodexFingerprint|TestProxyOpenAIWSHTTPBridgeTurn_StagesCodexFingerprint|TestOpenAISetupTokenMessagesUsesCodexBridgeAndTurnState|TestUpdateExtraCodex|TestApplyCodexOAuthTransform" ./internal/service/... ./internal/repository/... ./internal/pkg/openai/... ./internal/config/...`：**全部通过**（`service` 2.91s、`repository` 2.58s、`pkg/openai` 1.39s、`config` 1.39s）；
  - `go vet ./internal/pkg/openai/... ./internal/config/... ./internal/repository/... ./internal/service/...`：**通过（0 警告）**。
- **已知限制与未验证项**：
  - 本机命令沙箱禁止 `127.0.0.1` 回环 TCP 连接，因此依赖本地 `httptest.NewServer` / 本地 TLS socket 的用例（`codexwire`/`tlsfingerprint` 黄金测试、`repository/openai_oauth_service_test.go`、`codex_source_build_identity_test.go`、`openai_quota_spark_window_test.go` 回环部分）未在本次沙箱内重跑（其中模块 A 底层 `codexwire`/`tlsfingerprint` 已在 `v0.2.31-z.1` 验证通过且本次未改动其代码）；
  - 未改动前端 UI 与 Wire 注入，未运行前端构建或浏览器测试；未在真实 PostgreSQL 实例执行迁移 `254_backfill_codex_fingerprint_default_full.sql` 或真实线上 OpenAI 账号抓包验证；
  - 后续若需升级 Codex CLI 版本超过 `0.166.0`，需在 Ubuntu 环境安装目标版本真 CLI 抓包并更新 `verifiedCodexWireProfile` 白名单。
- **版本与交付物**：
  - `main-z` 分支已完成 `0.2.31-z.2` 两批本地提交，待确认推送 `origin` 与打 `v0.2.31-z.2` 标签发版。

---

## 2026-12-21 · 四方对比咨询：官方 `sub2api` / `sub2api-z` / `zuchengchen/sub2api` / 插件宿主 `sub2api` + `account-monitor`

- **需求**：梳理并对比工作区内四个 `sub2api` 相关形态的定位、版本基线、指纹与协议栈差异、独有功能及组合部署注意点。
- **核对范围（只读检查源码、Git 历史与项目文档）**：
  - 官方 `sub2api`：`sub2api-z` `main` 分支（`v0.2.31` / `eb78a3370`）；
  - 插件所在宿主 `sub2api/`：纯净官方 `Wei-Shaw/sub2api`（`dfbcf17e2`，`VERSION` 为 `0.2.30` 含 PR #9589 蓝绿热重载，工作区无改动）及独立插件 `sub2api/plugins/account-monitor`（`v0.5.113`）；
  - `sub2api-z`：`main-z` 分支（`v0.2.31-z.1` / `2598b9671`，含 Z-01 模块 A 底层传输指纹），重点复核 `backend/internal/service/openai_plugin_transport.go` 中插件转发拦截顺序；
  - `sub2api-zuchengchen`：`main-czc` 分支（`czc-v2026.12.19.3` / `0.2.29.8` / `41863ade5`，基于 `v0.2.29` `b0d971761`，领先 2779 提交），核对 `docs/codex-oauth-compatibility.md`、`docs/openai-siwc.md`、`docs/runtime-customizations-migration-ledger.md` 与 `docs/changes/2026-12-13-upstream-codex-scheduling.md`。
- **关键结论**：
  - 明确四者定位差异与组合部署边界：在 `sub2api-z` 上启用 `account-monitor` 插件的 OpenAI OAuth 转发时，`doOpenAIUpstream` 会先交给插件 `RoundTripOpenAIOAuth`，导致 HTTP 业务流量走插件传输栈（绕过 `codexwire` 与原版请求压缩），而 WS / 后台 OAuth 续期 / Quota / Models 走 `sub2api-z` 的 Linux `codexwire`；如需全链路统一走 `sub2api-z` 指纹，应关闭插件流量转发（仅保留检测/调度/供应商功能）。
- **验证与交付**：纯只读对比咨询与开发日志记录；未修改任何源码、版本或构建产物，无需运行测试。

---

## 2026-12-21 · v0.2.31-z.1 整合 Codex 底层 TLS / HTTP / WS 传输指纹与 OAuth/Quota 统一通道（Z-01 / 模块 A）

- **需求**：确定二开版本号规范为 `v0.2.31-z.1`（标准 SemVer，0 改动兼容官方 Release Actions）；拉取参考仓库 `zuchengchen/sub2api` 最新提交（`41863ade5` / `czc-v2026.12.19.3`），以最小侵入方式将其 **模块 A（Codex 底层 TLS / HTTP / WS 传输指纹与 OAuth/Quota/Models 统一通道）** 干净整合至 `sub2api-z` 的 `main-z` 分支（不含模块 B 会话身份收敛与模块 C Claude 线协议收敛）。
- **具体改动与涉及文件**：
  - **版本与规范**：
    - `backend/cmd/server/VERSION`：更新为 `0.2.31-z.1`；
    - `AGENTS.md`、`docs/z/PROJECT.md`、`docs/z/TASKS.md`：落地 `v<官方版>-z.<序号>` 版本规范并登记 Z-01 改动索引。
  - **底层 TLS ClientHello 指纹层**（`backend/internal/pkg/tlsfingerprint/`）：
    - 新增 `builtin_profiles.go`（内置 `openssl36`、`openssl35-gnu`、`rustls`、`rustls-h2`、`nodejs24`、`nodejs22` 真实 ClientHello 模板）、`hybrid_keyshare.go`（`X25519MLKEM768` 混合后量子密钥共享与 rustls 复用 X25519 share）及黄金/回归测试；
    - 更新 `dialer.go`、`dialer_test.go`（支持 `H1`/`H2` 通道标识、证书压缩扩展 27、自定义 Root CA、扩展乱序、Codex 形态代理 CONNECT 与 HTTPS 代理外层 TLS 握手）。
  - **Codex CLI 线协议传输包**（`backend/internal/pkg/codexwire/`，全独立新包）：
    - 完整移植 `codexwire`（含 HTTP/1.1、HTTP/2 + HPACK 精确帧与 Header 排序、WebSocket、Custom CA、`native_tls_profile.go` 及 `testdata/golden/0.163.0/` 黄金测试基准）。
  - **配置与上下文辅助**：
    - `backend/internal/pkg/openai/codex_client_context.go`（新增）：`WithCodexAuthAccount` / `CodexAuthAccountFromContext` 等极简上下文键；
    - `backend/internal/config/config.go`（+13 行）、`backend/internal/config/codex_native_tls_test.go`（新增）：新增 `gateway.openai_ws.exact_fidelity_enabled`（默认 `true`）、`gateway.openai_ws.codex_http_h2_enabled`（默认 `false`，默认走官方 Linux `openssl36` + HTTP/1.1）与 `SUB2API_CODEX_NATIVE_TLS_PROFILE` 启动校验。
  - **Repository 统一通道层**（`backend/internal/repository/`）：
    - 新增 `codex_device_transport.go`、`codex_quota_transport.go`、`codex_h2_response_lifecycle.go`、`http_upstream_codex_z.go` 及对应测试（保留 `SUB2API_CODEX_DEVICE_CLIENT_DISABLED=1` 紧急回退开关）；
    - 最小侵入修改 `http_upstream.go`（+12 行：`DoWithTLS` 按 `profile.H2`/`profile.H1` 路由至 `codexwire`）、`req_client_pool.go`（+4 行：`CreatePrivacyReqClient` 统一走 Codex 设备通道，覆盖 Quota/Privacy/Referral 等 backend-api 调用）、`openai_oauth_service.go`（+4 行：`createOpenAIReqClient` 走 Codex 设备通道 + 自定义 CA，保留官方原有 OAuth 表单与头契约）。
  - **Service 业务接入层**（`backend/internal/service/`）：
    - 新增 `codex_business_http_context.go`、`openai_codex_tls_z.go`、`openai_ws_client_codexwire.go`、`openai_codex_tls_z_test.go`；
    - 最小侵入修改 `tls_fingerprint_profile_service.go`（+8 行：支持 `extra["tls_fingerprint_builtin"]`）、`openai_plugin_transport.go`（+2/-1 行：OpenAI Codex OAuth HTTP 经由 `doOpenAIHTTPTransport` 走 Codex TLS）、`openai_ws_pool.go`（+2/-1 行）与 `openai_ws_v2_passthrough_adapter.go`（+6/-1 行：WS 连接池与透传统一经 `dialOpenAIWSForAccount` 走 `codexwire` rustls 通道，同时尊重测试 mock dialer）、`openai_codex_models_service.go`（+19 行：`/codex/models` 拉取走同一 Codex CLI TLS 通道）。
- **验证方法与结果**（本机自动化测试与编译，零新增第三方依赖）：
  - `go test -count=1 ./internal/pkg/tlsfingerprint/... ./internal/pkg/codexwire/... ./internal/config/...`：**全部通过**（`tlsfingerprint` 2.45s、`codexwire` 5.85s、`config` 3.03s，含全部 0.163.0 黄金 ClientHello / HTTP / WS 字节级比对测试）；
  - `go test -count=1 -run "Codex|TLS|HTTPUpstream|OpenAIOAuth|CreatePrivacy" ./internal/repository/...`：**全部通过**（1.46s）；
  - `go test -count=1 -run "TLSFingerprint|OpenAIWS|CodexModels|OpenAIGateway|AccountTest" ./internal/service/...`：**全部通过**（62.16s）；
  - `go test -count=1 -run "TestResolveCodexHTTPSTLSProfile|TestTLSFingerprintProfileServiceBuiltinExtra" ./internal/service/...`：**全部通过**（2.10s）；
  - `go vet ./internal/pkg/tlsfingerprint/... ./internal/pkg/codexwire/... ./internal/pkg/openai/... ./internal/config/... ./internal/repository/... ./internal/service/...`：**通过（0 警告）**；
  - `go build -o /dev/null ./cmd/server`：**编译通过**；`./scripts/resolve-version.sh` 精确输出 `0.2.31-z.1`。
- **已知限制与未验证项**：
  - 本次仅整合模块 A（底层 TLS / HTTP / WS 传输指纹与 OAuth/Quota/Models 统一通道），未修改前端 UI、数据库表结构与 Wire 注入，因此未执行前端构建或浏览器交互测试；
  - 尚未在真实 OpenAI OAuth 生产账号上做端到端抓包或真机升级验证（已通过本地模拟 TLS/HTTP/WS 黄金测试与完整回归测试）。
- **版本与交付物**：
  - `main-z` 分支已更新至 `0.2.31-z.1` 并完成本地提交，待确认推送 `origin` 与打 `v0.2.31-z.1` tag 发版。

---

## 2026-12-21 · 初始化 `sub2api-z` 独立二开仓库（基于官方 `v0.2.31`）与文档规范体系

- **需求**：新建独立二开仓库 `sub2api-z`，拉取官方 `Wei-Shaw/sub2api` 最新 `v0.2.31` 版本（含进程级蓝绿热重载），建立 `AGENTS.md` 开发约定与可无缝跨对话接续的开发记录体系。
- **具体改动与涉及文件**：
  - 仓库与分支初始化（`sub2api-z/`）：
    - 克隆并从 `https://github.com/Wei-Shaw/sub2api.git` 拉取最新提交与全部 tag，将官方远端命名为 `upstream` 并禁用其 push URL 防误推；
    - 绑定 `origin` 至 `https://github.com/ZluxYao/sub2api-z.git`（Public 独立仓库，后续可随时一键转 Private）；
    - `main` 分支快进至 `upstream/main`（`eb78a3370`，tag `v0.2.31`，`backend/cmd/server/VERSION` 为 `0.2.31`，含 PR #9589 `feat/process-level-blue-green-reload`）；
    - 从 `main` 切出二开主分支 `main-z`。
  - 新增 `sub2api-z` 专属规范与交接文档（均位于官方无冲突路径）：
    - `AGENTS.md`：明确新开对话必读顺序、单上游与分支隔离铁律、最小侵入原则、UI/i18n 红线、Wire/Ent/pnpm 工程规范与日志真实性要求；
    - `docs/z/PROJECT.md`：记录当前基线版本、仓库结构、二开改动总清单与同步/构建命令；
    - `docs/z/TASKS.md`：记录当前快照、已完成里程碑与下一步接续待办；
    - `docs/z/DEVELOPMENT_LOG.md`：初始化开发日志（本文件）。
  - 同步更新 `.gitignore`：官方默认忽略 `AGENTS.md` 与 `docs/*`，在末尾追加 `!AGENTS.md`、`!docs/z/`、`!docs/z/**` 白名单以便正常版本跟踪；
  - 同步更新外层工作区根目录 `AGENTS.md`：将 `sub2api-z/` 纳入工作区三个独立产品仓库列表与开发记录/交付约定中，确保在工作区根目录或 `sub2api-z/` 下新开对话均能自动加载规矩并立即衔接。
- **验证方法与结果**：
  - `git remote -v`、`git branch -vv`、`git log -n 3 --oneline --decorate` 确认 `main` 指向官方 `v0.2.31`（`eb78a3370`），`main-z` 仅含本次文档初始化提交；
  - 检查新建文档路径、Markdown 相对链接与工作区根目录 `AGENTS.md` 引用一致无断链；
  - 纯仓库初始化与文档变更，未修改任何源码，无需运行前后端构建或测试。
- **已知限制**：
  - 尚未确定二开版本号格式（`v0.2.31-z.1` 标准 SemVer 或 `v0.2.31.1` 四段式）与 CI 自动发版配置；
  - 尚未在 `sub2api-z` 中运行本地开发服务与前后端依赖安装（待确定首个功能需求后按需启动）。
- **版本与交付物**：
  - 基线版本：`v0.2.31`（上游 `eb78a3370`），二开分支 `main-z` 已完成初始化提交。
