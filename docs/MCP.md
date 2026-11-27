# 嵌入式 MCP

## 一、职责与依赖

- 本仓提供 `mediax-agent/mcp` 库、`MediaxBackend` 类型和薄 Skill，不依赖 Electron，不打开 HTTP 监听，不读取 Desktop 数据库或连接文件。
- Desktop 负责 Eventually 阶段动态加载、HTTP 监听、认证、Host / Origin 校验和退出清理。
- MCP 工具调用注入的 backend；Desktop 的 HTTP 与 MCP 入口共用业务操作和发布队列。
- Go CLI 使用同一个经认证的 MCP 地址。安装时预取 `tools/list`，运行时按请求间隔后台刷新。选项来自本地缓存的 `inputSchema`，实际执行走 `tools/call`。
- backend 的参数与返回类型复用 OpenAPI 生成类型；`Wire` 将生成枚举转换为字符串联合，不引入枚举运行时。

## 二、嵌入

```ts
import { handleMediaxMcpRequest, type MediaxBackend } from "mediax-agent/mcp";

// backend 由宿主现有服务实现，formatError 由宿主提供安全提示。
export function createHandler(backend: MediaxBackend, version: string) {
  return (request: Request) =>
    handleMediaxMcpRequest(request, {
      backend,
      version,
      formatError: () => "操作未完成，请检查桌面状态和任务记录后再决定是否重试。",
    });
}
```

- 返回的 handler 挂到宿主已认证的 `/mcp` 路由。
- 使用官方 SDK 的无状态 Streamable HTTP 和 JSON 响应，每个请求独立创建 server / transport 并清理。
- `createMediaxMcp` 可用于内存协议测试或宿主自行管理的传输。
- 工具返回 `{ data: ... }` 结构化结果；业务异常使用 `isError`，默认不返回原始异常。
- `task_create` 创建成功不表示发布成功；后续查询现有任务状态，不另建 MCP 任务系统。

## 三、构建与 Desktop 联调

1. 在本仓执行 `mise exec -- bun install`、`mise exec -- bun run typecheck` 和 `mise exec -- bun test`。
2. 执行 `mise exec -- bun run build:mcp`，输出 ESM、CommonJS 和声明文件；`mise exec -- bun pm pack` 会自动执行该构建。
3. 在 Desktop 仓执行 `mise exec -- pnpm run agent:sync`；默认读取 sibling `../mediax-agent`，也可在命令后传仓库路径。
4. 同步命令生成带内容哈希的 npm 包快照并更新 Desktop 依赖和锁文件；Desktop 构建环境无需 sibling 仓库或 Bun。
5. 同时保留两个仓库的源码变更及 Desktop 的 `vendor/` 快照；无需为开发快照提升版本或正式发版。

## 四、工具与 Skill

- 连接：`health`。
- 平台与核验：`platform_capabilities` 查询支持的发布类型及选项，`publish_target_status` 读取本地目标状态与平台核验结果。
- 账号：`accounts_list`、`account_refresh`。
- 读取创作数据时，在 `accounts_list` 中选择已登录账号，再用 `platform_capabilities` 检查其平台支持的数据集。B 站、知乎、快手和抖音使用 `creator_works` 查询分页作品数据。B 站粉丝画像、知乎访客画像和抖音粉丝概览使用 `creator_audience`。传入本机 `accountId` 和所在平台的枚举值（`bilibili`、`zhihu`、`kuaishou`、`douyin`）。读取 `graphs[].headers` 和 `graphs[].datas`，按 `pagination.hasMore` 翻页。
- 任务：`tasks_list`、`task_get`、`task_create`、`task_reschedule`。
- 日历：`calendar_list`。
- 目标处理：`target_retry`、`target_resume`、`target_verify`。
- Skill 只维护授权、操作顺序、账号与身份选择、状态判定和人工处理规则；参数详情由工具 schema 提供。
- 当前创建操作没有幂等键；超时后先查询任务，禁止自动重复提交。
