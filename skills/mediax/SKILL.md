---
name: mediax
version: 0.4.0
description: "通过 MediaX MCP 查询账号、立即发布、定时排期、查看日历及处理发布任务；实际执行由本机 MediaX 桌面完成。"
metadata:
  category: "productivity"
---

# MediaX

- 使用宿主中已连接的 MediaX MCP 工具。工具可能带宿主添加的前缀，以实际工具列表为准。
- 先调用 `health`，再用 `accounts_list` 获取账号能力与已验证身份；不猜账号或身份 ID。
- 读取创作数据时，在 `accounts_list` 中选择已登录账号，再用 `platform_capabilities` 检查其平台支持的数据集。B 站、知乎、快手和抖音使用 `creator_works` 查询分页作品数据。B 站粉丝画像、知乎访客画像和抖音粉丝概览使用 `creator_audience`。传入本机 `accountId` 和所在平台的枚举值（`bilibili`、`zhihu`、`kuaishou`、`douyin`）。读取 `graphs[].headers` 和 `graphs[].datas`，按 `pagination.hasMore` 翻页。
- 用 `platform_capabilities` 查询平台能力和发布选项。B 站视频专属选项传在 `options.platformOptions.bilibili`。用 `publish_target_status` 查询目标的本地状态和平台核验结果。
- 用户只要求起草或预览时，直接整理内容；明确要求发布或排期时才调用 `task_create`。
- 按账号的 `supportedKinds` 选择内容类型，发布目标取自已验证身份；素材使用本机绝对路径。
- 排期必须提供晚于当前时间、带时区的 `scheduledAt`；省略会立即发布。排期依赖 Desktop 持续运行。
- 创建成功只代表已入队；用 `task_get` 查询目标状态，只有 `verified` 才报告已核验成功。
- 调用超时或断线后先用 `tasks_list` 查询记录，不自动重复创建；当前创建操作没有幂等键。
- `failed` 修复原因后用 `target_retry`；`awaiting_user` 由用户在桌面处理后用 `target_resume`；`submitted` / `unknown` 用 `target_verify`，避免重复发布。
- MCP 不可用时提示启动或连接 MediaX；不自行读取凭据、不修改数据库、不绕过桌面操作浏览器。
- 连接配置见 [接入说明](references/shared.md)；内容与状态规则见 [发布说明](references/publishing.md)。
