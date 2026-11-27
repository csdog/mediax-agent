# 开发与构建

给人 / Agent 改本仓代码时用。产品说明见 [README.md](../README.md)；写代码约定见 [AGENTS.md](../AGENTS.md)。

在 `mediax-agent/` 仓库根执行命令。`mise.toml` 固定 Go 与 Bun 版本。Go 用于 CLI，Bun 用于 TypeScript MCP。

## 本地开发

```sh
mise install
mise exec -- bun install       # 同时启用 Husky pre-commit
mise exec -- bun run mediax-cli --help
mise exec -- bun run doctor --json
mise exec -- bun run mediax-cli tools --json
mise run format:go
mise run test:go
mise exec -- bun run generate:api
mise exec -- bun test
mise exec -- bun run typecheck
```

Go 模块位于 `cli/`。只开发 CLI 时，也可以用 Go 1.23 或更新版本直接执行 `go -C cli test ./...`。根目录的 `mise run format:go` 格式化源码。Husky 只检查 Git 暂存区里的 Go 文件。

`doctor` 默认读取 `~/.mediax/agent/mcp.json`，支持用 `MEDIAX_MCP_CONFIG` 指定文件，或同时设置 `MEDIAX_MCP_URL` 和 `MEDIAX_MCP_TOKEN`。它检查 MCP 握手，并报告本地缓存的工具数量。

安装 CLI 时会尝试预取 `tools/list`。业务命令根据本地缓存的 `inputSchema` 生成选项，再通过 `tools/call` 执行。运行命令时如果距上次请求已达到刷新间隔，CLI 启动后台进程重新获取工具列表。刷新期间及刷新失败后继续使用上次成功的定义。没有缓存时命令立即返回提示，`mxc tools --refresh` 可主动等待一轮刷新。CLI 空闲期间没有定时任务。复杂或嵌套参数可以用 `--file` 或 `--args-json` 传入 JSON 对象。服务端负责完整校验。工具调用失败或连接中断时，CLI 返回失败状态。

### MCP 缓存与超时配置

安装时创建 `~/.mediax/agent/cli.json`，已有配置继续使用。通过 `MEDIAX_CLI_CONFIG` 可以指定其他配置文件。所有值使用 Go duration 字符串。

```json
{
  "toolRefreshInterval": "5m",
  "discoveryTimeout": "3s",
  "connectionTimeout": "3s",
  "doctorTimeout": "1.5s",
  "toolCallTimeout": "0s",
  "sessionCloseTimeout": "1s"
}
```

`discoveryTimeout` 覆盖用于发现工具的 MCP 握手及所有工具列表页。`connectionTimeout` 用于建立连接和业务调用前的握手。`toolCallTimeout` 单独限制工具执行，`0s` 表示不额外限制。`toolRefreshInterval` 设为 `0s` 时关闭后台刷新，仍可手动刷新。缓存记录最近一次请求的开始时间，失败也计入间隔。

### CLI 更新提示

交互终端（stderr 为 TTY）下，正常子命令会读 `$MEDIAX_HOME/agent/update.json`（默认 `~/.mediax/agent/update.json`）；若缓存的最新版本高于当前 CLI 版本，则在 **stderr** 打印提醒（含安装说明链接与一句话安装）。后台最多每 24h 请求一次 GitHub `releases/latest`。设置 `MEDIAX_NO_UPDATE_CHECK=1` 可关闭。`--help` / `--version` 不检查。

安装脚本把 CLI/Skill 写入 `~/.mediax/agent/{bin,skills}`，PATH 与 Agent 目录用软链；桌面 `mcp.json` 同在 `~/.mediax/agent/`；布局自检：`bash scripts/smoke-install-home.sh`。

## 构建与发版

```sh
mise run build:cli  # → dist/mediax-cli、dist/mxc，并复制 skills/ → dist/skills/
```

### 走 PR，再打 tag

GitHub Release 的自动 **What's Changed** 只汇总合并进默认分支的 **PR**。

日常开发不升版本、不打 tag、不发布 Release；仅在用户明确要求正式发版时执行：

1. 汇总本次发版变更，在发版分支统一更新 `package.json`、`cli/version.txt` 和 Skill 版本。
2. 开 PR → Review → **merge 进 `main`**。
3. 在已合并的 `main` 上打并推送与 version 一致的 `v*` 标签（如 `v0.0.2`），创建 [GitHub Release](https://github.com/csdog/mediax-agent/releases)。

```sh
git tag v0.0.2
git push origin v0.0.2
```

打 `v*` 标签后，[Release workflow](../.github/workflows/release.yml) 使用 mise 配置的 Go 版本交叉编译 macOS、Linux 和 Windows 的 amd64/arm64 二进制，并打包 `mediax-skills.zip`。终端用户使用 `skills/install.sh` 或 `skills/install.ps1` 安装预编译版本。npm 包里的命令入口转发到本地构建或已安装的原生 CLI。

仅「提交并推送」不视为正式发版。正式发版默认走 PR 再打 tag；用户明确「直推 / 不要 PR」时才直推，并写清 Release 正文。

## Desktop OpenAPI

- 规约快照见 [control.openapi.json](../openapi/control.openapi.json)。Go CLI 通过 MCP 工具接口调用 Desktop。
- [openapi-codegen.config.ts](../openapi-codegen.config.ts) 从规约生成 MCP 使用的 `src/lib/api/desktopSchemas.ts`。
- 更新规约后运行 `mise exec -- bun run generate:api`。也可以设置 `MEDIAX_OPENAPI_URL` 从运行中的桌面读取 `/doc`。

## Skill

唯一源：[`skills/mediax/`](../skills/mediax/)；短名入口：[`skills/mx/`](../skills/mx/)。有意义的 CLI/契约变更时同步改 `SKILL.md` / `references/`，并视需要抬 Skill frontmatter `version`。拉取或升级后：

```sh
bash skills/install.sh --skills-dir "$HOME/.agents/skills" --skill-only
```

## 嵌入式 MCP 库

- 架构、注入接口、构建与 Desktop 联调见 [MCP.md](MCP.md)。
- `mise exec -- bun run build:mcp` 构建 MCP 库，`mise run build:cli` 构建独立 CLI。
- `mise exec -- bun pm pack` 自动构建 MCP 库；包同时提供 ESM 与 CommonJS 入口及 TypeScript 声明。
- 日常联调由 Desktop 的 `agent:sync` 更新本地包快照，不发布 npm 包或 Release。
