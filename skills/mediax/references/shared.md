# 接入 MediaX

- MCP Server 随 Desktop 运行，使用本机 Streamable HTTP；Skill 本身无需 CLI。
- 连接文件为 `~/.mediax/agent/mcp.json`，包含 MCP URL 与 bearer token；`MEDIAX_HOME` 可覆盖产品根目录。
- 将 URL 与 Authorization bearer 配置到支持本机 HTTP MCP 的宿主；凭据只用于本机连接，不输出到聊天或日志。
- 地址和凭据在 Desktop 重启后保留。删除连接文件并重启 Desktop 可重新生成；随后更新宿主配置。
- Desktop 未运行时工具不可用；云端宿主无法直接访问本机 loopback。
- CLI 仍可用于终端脚本，其安装与命令见仓库文档；不作为 Skill 的必需执行入口。
