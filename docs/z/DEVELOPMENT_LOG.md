# sub2api-z · 开发日志

记录时区：Asia/Shanghai。新记录放在顶部。每次工作须记录需求/问题、具体改动与涉及文件、验证方法和结果、已知限制与交付状态；咨询排查、上游同步与纯文档治理也需记录。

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
