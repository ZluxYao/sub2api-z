# sub2api-z · 任务与交接清单

维护时区：Asia/Shanghai。最后更新：2026-12-21。
开发约定见 [AGENTS.md](../../AGENTS.md)，项目全景与二开索引见 [PROJECT.md](PROJECT.md)，完整开发与验证日志见 [DEVELOPMENT_LOG.md](DEVELOPMENT_LOG.md)。

> 本文件供新开对话窗口快速接续，**严禁写入密码、API Key、DSN 凭据或真实敏感内容**。

---

## 1. 当前快照

- **所在分支**：`main-z`（当前版本 `v0.2.31-z.1`）
- **官方基线**：`v0.2.31`（commit `eb78a3370`，含进程级蓝绿热重载 PR #9589）
- **远端配置**：`origin` 已绑定 `https://github.com/ZluxYao/sub2api-z.git`；`upstream` 已绑定 `https://github.com/Wei-Shaw/sub2api.git`（已禁用 push 防误推）
- **当前阶段**：已完成 `v0.2.31-z.1`（Z-01 Codex 底层 TLS / HTTP / WS 传输指纹与 OAuth/Quota 统一通道）整合与后端自动化验证，待确认推送 `main-z` 与打 `v0.2.31-z.1` 标签发版

---

## 2. 已完成里程碑

- [x] **2026-12-21 · 初始化 `sub2api-z` 仓库与开发规范**：从官方最新 `v0.2.31` 拉取建立独立仓库，分离 `main`（官方镜像）与 `main-z`（二开主分支），落地 `AGENTS.md` 与 `docs/z/{PROJECT,TASKS,DEVELOPMENT_LOG}.md` 并同步工作区根目录 `AGENTS.md`。
- [x] **2026-12-21 · 绑定并推送至 `ZluxYao/sub2api-z`**：绑定 `origin`、禁用 `upstream` 误推，推送 `main` 与 `main-z` 分支。
- [x] **2026-12-21 · `v0.2.31-z.1` 整合 Codex 底层 TLS / HTTP / WS 传输指纹（Z-01 / 模块 A）**：确立 `v<官方版>-z.<序号>` 标准 SemVer 规范；从 `zuchengchen/sub2api` (`41863ade5`) 最小侵入移植 `tlsfingerprint`、`codexwire` 及 HTTP/WS/OAuth/Quota/Models 统一 Codex CLI TLS 通道，所有核心单元测试与后端编译通过。

---

## 3. 进行中 / 下一步待办

- [ ] **推送 `main-z` 并按需打 `v0.2.31-z.1` 标签发版**：确认是否执行 `git push origin main-z` 与 `git tag -a v0.2.31-z.1 -m "Release v0.2.31-z.1" && git push origin v0.2.31-z.1` 触发 GitHub Actions 自动构建发布。
- [ ] **实机 / 本地联调验证（按需）**：使用真实或测试 OpenAI OAuth 账号验证 Codex HTTP/1.1 (`openssl36`)、WS (`rustls`)、OAuth Token 刷新与 `wham/usage` 额度查询全链路。
- [ ] **评估是否按需追加其他模块**：如 Codex 设备画像与会话身份收敛（模块 B）、SIWC 或其他定制需求。

---

## 4. 后续备选池

- （待补充：后续收集的二开需求、同步官方新版计划、CI 自动发版流水线等均记在此处）
