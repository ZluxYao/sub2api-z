# sub2api-z · 开发日志

记录时区：Asia/Shanghai。新记录放在顶部。每次工作须记录需求/问题、具体改动与涉及文件、验证方法和结果、已知限制与交付状态；咨询排查、上游同步与纯文档治理也需记录。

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
