# AGENTS.md

MediaX 的 Agent 面仓库（GitHub：`csdog/mediax-agent`）。本目录即仓库根；本地可放在外层容器 `mediax/mediax-agent/`，与桌面仓 `mediax-desktop/`（`csdog/mediax`）并列、**独立 git**。

此仓提供独立 Go CLI、薄 Skill 和嵌入 Desktop 的 TypeScript MCP 库。桌面 OpenAPI 是控制面契约。

## 命令

完整流程见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)。使用 mise 管理 Go 和 Bun，TypeScript 与桌面对齐为 **7.0.2**。

```sh
mise install
mise exec -- bun install
mise run format:go
mise run test:go
mise run build:cli
mise exec -- bun run doctor --json
mise exec -- bun run generate:api
mise exec -- bun test
```

`doctor` 在缺少 MCP 配置或MCP 握手失败 时返回 1。Husky 检查 Go 暂存文件的格式。

## 代码位置

- `cli/` 包含 Go CLI、测试和 `go.mod`。命令入口在 `cli/main.go`，MCP 传输在 `cli/mcp.go`，参数解析在 `cli/tool.go`。
- `src/mcp/` 提供嵌入 Desktop 的 MCP handler。`src/lib/api/desktopSchemas.ts` 从 Desktop OpenAPI 生成。
- `skills/mediax/` 和 `skills/mx/` 是完整与短名 Skill。CLI 行为变化时同步更新对应文档。

## 与桌面的边界

| 侧   | 仓库                 | 职责                                                             |
| ---- | -------------------- | ---------------------------------------------------------------- |
| 桌面 | `csdog/mediax`       | Electron；主进程 **Hono + OpenAPI**，写 `mcp.json` 与 `control.json`，业务真源 |
| 本仓 | `csdog/mediax-agent` | Go CLI、Skill、嵌入式 MCP 库                               |

- 连接：`127.0.0.1` + 本地 token；**不要**云中转、不要监听非 loopback。
- 配置优先级：`MEDIAX_MCP_URL` + `MEDIAX_MCP_TOKEN` > `MEDIAX_MCP_CONFIG` / `~/.mediax/agent/mcp.json`。
- 显示名 MediaX；CLI 命令 `mediax-cli` / `mxc`；Skill 名 `mediax` / `mx`。

## Skill

- 唯一源：`skills/mediax/`；短名：`skills/mx/`。
- 本机 Skill 由安装脚本同步，使用 `--skill-only` 可单独更新 Skill。
- Skill 文案必须可执行（真实子命令与 flag）；未实现的能力写明「未实现」，禁止编造命令。
- 有意义的 CLI/契约变更时：更新 `SKILL.md` / `references/`，必要时抬 Skill `version`。

## 版本与发版

日常功能开发、修复、提交、推送和 PR 合并都不升版本号、不打 tag、不创建 Release。只有用户明确要求正式发版时，才统一更新 `package.json`、`cli/version.txt` 和 Skill 版本（含 `skills/mediax/SKILL.md` frontmatter 与 `skills/install.md` 中的 `--ref` 示例），默认经发版 PR 合并进 `main` 后，在 **`main` 上、版本号已对齐的提交** 打并推送同号 `v*` 标签，并验证 Release 与全部构建产物。与桌面 **`csdog/mediax`** 同轮发版时版本号可对齐（如均为 `0.4.0`），但 **本仓 tag 与 Release 独立**，须在本仓库远程操作。不要为重试构建反复升版本号。

完整构建与发版步骤见 [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)。未经用户明确要求，不提交、不推送、不正式发版。

### 标签（tag）

- 本仓库 GitHub 为 **`csdog/mediax-agent`**，与 `mediax-desktop/`（`csdog/mediax`）**独立 git**。打 tag 或 push 前必须 **`git -C <本仓绝对路径>`** 并核对 **`git remote get-url --push origin`**。
- 标签 **`vX.Y.Z`** 与 `package.json` 的 `version` 一致；推送 `v*` 触发 `.github/workflows/release.yml`。推送 tag 后须确认 Actions 与 Release 成功再报告完成。
- 标签错误或推错仓：仅在用户确认后删除对应 Release 与远程 tag，再在 `main` 上正确提交重打同号 tag；不为重试 CI 改版本号。

### 分支清理

- PR 合并进 `main` 后，已合并的 **`feat/*` / `fix/*` 一般可删**（合并时勾选 **Delete branch**；否则 `git fetch -p` 后本地 `git branch -d`，远程 `git push origin --delete <branch>`）。
- 用户要求清理，或合并 / 发版收尾时，仅清理**已合并**分支；勿删未合并分支或 `main`。

## 约束

- 输出：人类可读默认；机器用 `--json`（字段含 `ok` / `action` / `version` / `data`）。更新提醒只写 **stderr**，不要污染 stdout JSON。
- 日志与 JSON **不要**打印完整 token。
- 更新检查：`cli/update.go`；缓存 `~/.mediax/agent/update.json`；默认源为 GitHub Releases；可用 `MEDIAX_NO_UPDATE_CHECK` / `MEDIAX_UPDATE_URL`。
- 本机安装布局：`~/.mediax/agent/{bin,skills,backups,mcp.json}`；Agent/PATH 用软链，见 [install.md](skills/install.md)。
- 不把本仓改成与 `csdog/mediax` 的 monorepo。
- 不在本仓实现桌面主进程 HTTP；契约变更以桌面 OpenAPI 为准，本仓只跑 `generate:api` 消费生成客户端。
- CLI 缓存 MCP `tools/list`，每次运行时按上次请求时间判断是否启动后台刷新，通过 `tools/call` 执行业务命令。刷新间隔与超时见 `cli.json`。认证只用于 HTTP loopback MCP 地址。
