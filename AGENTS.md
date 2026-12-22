# sub2api-z 二开开发约定（AGENTS.md）

本仓库 `sub2api-z` 是基于官方 `Wei-Shaw/sub2api` 的独立二开仓库，长期跟随官方主线版本演进。
后续每次新开对话、开发、修复、上游同步、评审与交付均须严格遵守本约定；用户的新要求优先。

> **新开对话第一步（强制）**：动手改代码前，先按顺序阅读以下三份文档，再检查对应源码实现，不得凭猜测或旧对话推断当前状态：
> 1. [docs/z/PROJECT.md](docs/z/PROJECT.md) — 当前上游基线版本、技术栈与全部二开改动索引
> 2. [docs/z/TASKS.md](docs/z/TASKS.md) — 当前任务状态、待办与下一步接续清单
> 3. [docs/z/DEVELOPMENT_LOG.md](docs/z/DEVELOPMENT_LOG.md) — 最近开发与验证记录（顶部最新）

---

## 第一章：Git 分支与官方同步铁律（防合并灾难）

1. **单上游原则**
   - `upstream` 固定指向官方仓库 `https://github.com/Wei-Shaw/sub2api.git`，只跟随官方主线同步。
   - 工作区内的 `sub2api-zuchengchen/` 等其他二开仓库仅作**只读参考**；借鉴其中某个能力时按需干净移植，禁止直接 merge 第三方完整分支。
2. **分支隔离**
   - `main`：**官方纯净镜像分支**，严禁在 `main` 上提交任何二开改动；仅在同步官方时执行 `git fetch upstream --tags && git checkout main && git merge --ff-only upstream/main`。
   - `main-z`：**二开主分支**，承载全部 `sub2api-z` 定制代码与文档；大改动建议从 `main-z` 拉 `feat/<name>` / `fix/<name>` 分支验证后合并回 `main-z`。
   - 同步官方新版时：先快进 `main`，再在 `main-z` 执行 `git merge main`，处理完冲突并验证通过后更新 `docs/z/PROJECT.md` 与 `docs/z/DEVELOPMENT_LOG.md`。
3. **最小侵入原则（优先新增文件，少改原版文件）**
   - 二开文档统一放在 `docs/z/` 与根目录 `AGENTS.md`，避免与官方既有文档发生合并冲突。
   - 二开代码优先拆分为独立文件（如独立 handler/service/Vue 组件），在原版文件中仅保留最少挂载点，并在改动处加简明 `// sub2api-z: <用途>` 注释，方便合并上游时一眼识别。
   - 不做与当前任务无关的格式化、重命名或顺手重构。
   - 新增 SQL 迁移文件前必须先检查 `backend/migrations/` 最新编号，并在 `docs/z/PROJECT.md` 中登记，避免后续同步官方时撞号。
4. **产品边界**
   - 工作区中独立维护的 `account-monitor`（`.s2plugin` 插件）与 `audit-gateway`（前置审计网关）保持各自独立仓库与解耦部署，不擅自破坏原版 `sub2api/` 目录，也不擅自将它们硬塞进 `sub2api-z`。

---

## 第二章：简洁、好用、好看、简单明了（体验与界面红线）

- 沿用 `sub2api` 官方简洁视觉风格与现有 Tailwind / 组件样式，保持字体字号、层级、配色、间距、圆角、暗黑模式和控件尺寸一致，不临时拼凑风格割裂的界面。
- 信息密度适中，主次分明；从用户完成任务的完整路径设计入口、反馈与保存交互，默认值和生效状态必须清晰可见。
- 表单取消应丢弃草稿，保存失败应保留草稿并明确报错；危险或删除操作须提示影响范围与确认。
- 前端文案必须使用一致的中文与英文，**中英双语 i18n key 必须完全一一对应**（`frontend/src/i18n/locales/zh/` 与 `en/`），通过 `pnpm run check:i18n`。
- 涉及 UI 的改动，交付前须实际打开页面检查桌面与窄屏渲染、关键交互、保存重开、空态与错误反馈；若环境受限无法实测，必须如实写明未验证项。

---

## 第三章：每次开发必须留下真实记录（无缝交接）

- 每次工作结束前，**必须同步更新**：
  - [docs/z/DEVELOPMENT_LOG.md](docs/z/DEVELOPMENT_LOG.md)（新记录置于顶部）：记录日期（`Asia/Shanghai`）、需求/问题、具体改动与涉及文件、验证方法与结果、已知限制、版本/交付物（如有）。
  - [docs/z/TASKS.md](docs/z/TASKS.md)：更新任务勾选状态、进行中事项与下一步计划。
  - 若上游基线版本、二开改动清单、目录结构或构建部署方式发生变化，同步更新 [docs/z/PROJECT.md](docs/z/PROJECT.md)。
- 坚持真实记录：明确区分自动化测试、本地热跑、Docker/浏览器实测、交叉编译与真机生产验证；未执行的验证不得写「通过」。
- **安全红线**：任何文档与日志中严禁写入真实密码、API Key、JWT Secret、TOTP 密钥、数据库 DSN 凭据、真实账号邮箱或敏感上游响应。

---

## 第四章：工程规范与交付质量

- 动手前读清上下游代码，修正根因，保证前端展示、后端执行与配置持久化完全一致。
- **后端约束**：
  - Go 版本严格遵循 `backend/go.mod`（当前 `1.27.5`）；
  - 新增/变更 Service、Handler、Repository 后必须同步更新 Wire 注入并重新生成 `wire_gen.go`；
  - 修改数据库结构必须同步更新 `backend/ent/schema/`、重新生成 Ent 代码并补齐幂等迁移 SQL。
- **前端约束**：
  - 包管理器统一使用 `pnpm`，依赖变更必须同步提交 `frontend/pnpm-lock.yaml`；
  - 提交前须通过 `pnpm run check:i18n` 与 `vue-tsc -b`（或完整 `pnpm run build`）。
- **版本号与发版规范**：
  - 统一采用标准 SemVer 格式 `v<官方三段版本>-z.<二开序号>`（如 `v0.2.31-z.1`、`v0.2.31-z.2`），0 改动兼容官方 `.github/workflows/release.yml` 与 GoReleaser；
  - 同步官方新版（如 `v0.2.32`）并合入 `main-z` 时，**`-z.<二开序号>` 保持不变、不归 1**（延续累计二开序号，例如 `v0.2.31-z.13` 同步 `v0.2.32` 后为 `v0.2.32-z.13`；后续新增二开改动或修复时再递增为 `z.14`）；
  - 每次发版前先更新 `backend/cmd/server/VERSION`（不带 `v` 前缀，如 `0.2.32-z.13`）并提交，再在对应 commit 上打 annotated tag `v0.2.32-z.13` 推送至 `origin`。
- **构建与交付**：
  - 本地开发推荐「Docker 仅跑 PostgreSQL + Redis，宿主机直跑 `go run ./cmd/server` + `pnpm dev` 热重载」；
  - 线上发版按目标平台构建（如 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags embed` 或 Docker 镜像），区分交叉编译与目标平台实跑，不覆盖已交付的旧版本产物；
  - 禁止擅自改动用户生产服务器、代理或权限配置。
- 完成答复简洁说明：改了什么、怎么用/怎么测、验证结果以及已知限制。
