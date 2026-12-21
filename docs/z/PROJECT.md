# sub2api-z · 项目说明

本文件描述 `sub2api-z` 当前状态与二开改动全景，供新开对话窗口快速接续。维护日期：2026-12-21。
开发约定见 [AGENTS.md](../../AGENTS.md)，任务与待办见 [TASKS.md](TASKS.md)，完整变更与验证日志见 [DEVELOPMENT_LOG.md](DEVELOPMENT_LOG.md)。

---

## 1. 仓库与上游基线

| 项目 | 说明 |
|------|------|
| **仓库目录** | `sub2api-z/`（独立 Git 仓库） |
| **上游仓库 (`upstream`)** | `https://github.com/Wei-Shaw/sub2api.git`（已禁用 push 防误推） |
| **远端仓库 (`origin`)** | `https://github.com/ZluxYao/sub2api-z.git`（当前 Public，未来可随时一键切 Private 转内部） |
| **当前上游基线版本** | **`v0.2.31`**（commit `eb78a3370`，含进程级蓝绿热重载 PR #9589） |
| **当前二开版本** | **`v0.2.31-z.1`**（遵循 `v<官方版>-z.<序号>` 标准 SemVer，0 改动兼容官方 Release Actions） |
| **官方镜像分支** | `main`（严格只快进同步 `upstream/main`，禁止直接提交二开） |
| **二开主分支** | `main-z`（当前开发分支，基于 `v0.2.31` 切出） |
| **参考仓库（只读）** | `../sub2api-zuchengchen`（`zuchengchen/sub2api`，仅按需参考不直接合并） |

---

## 2. 技术栈与目录结构

- **后端**（`backend/`）：Go `1.27.5` + Gin + Ent ORM + Google Wire + PostgreSQL 18 + Redis 8
  - `backend/cmd/server/`：服务入口与版本文件 `VERSION`
  - `backend/internal/handler/`：HTTP / Admin / Gateway 接口层
  - `backend/internal/service/`：核心业务、调度、计费、上游转发与协议适配
  - `backend/internal/repository/` + `backend/ent/schema/` + `backend/migrations/`：数据模型与 SQL 迁移（基线最新迁移号：`253_group_image_price_8k.sql`）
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
