# sub2api-z · 任务与交接清单

维护时区：Asia/Shanghai。最后更新：2026-12-21。
开发约定见 [AGENTS.md](../../AGENTS.md)，项目全景与二开索引见 [PROJECT.md](PROJECT.md)，完整开发与验证日志见 [DEVELOPMENT_LOG.md](DEVELOPMENT_LOG.md)。

> 本文件供新开对话窗口快速接续，**严禁写入密码、API Key、DSN 凭据或真实敏感内容**。

---

## 1. 当前快照

- **所在分支**：`main-z`（与官方 `main` 基线一致，仅含二开规范与文档初始化提交）
- **官方基线**：`v0.2.31`（commit `eb78a3370`，含进程级蓝绿热重载 PR #9589）
- **远端配置**：`origin` 已绑定 `https://github.com/ZluxYao/sub2api-z.git`；`upstream` 已绑定 `https://github.com/Wei-Shaw/sub2api.git`（已禁用 push 防误推）
- **当前阶段**：基线与规范就绪，等待确定第一个二开需求并搭建本地热重载开发环境

---

## 2. 已完成里程碑

- [x] **2026-12-21 · 初始化 `sub2api-z` 仓库与开发规范**：从官方最新 `v0.2.31` 拉取建立独立仓库，分离 `main`（官方镜像）与 `main-z`（二开主分支），落地 `AGENTS.md` 与 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md` 并同步工作区根目录 `AGENTS.md`。
- [x] **2026-12-21 · 绑定并推送至 `ZluxYao/sub2api-z`**：绑定 `origin`、禁用 `upstream` 误推，推送 `main` 与 `main-z` 分支。

---

## 3. 进行中 / 下一步待办

- [ ] **确定第一个二开功能需求与版本号格式**：确认采用标准 SemVer（如 `v0.2.31-z.1`）或四段式（如 `v0.2.31.1`），并确定首个要落地的功能。
- [ ] **搭建本地热重载开发环境（按需）**：复用本地 Docker PostgreSQL 18 + Redis 8（仅映射 `127.0.0.1:5432/6379`），宿主机直跑 `go run ./cmd/server` 与 `pnpm dev`。

---

## 4. 后续备选池

- （待补充：后续收集的二开需求、同步官方新版计划、CI 自动发版流水线等均记在此处）
