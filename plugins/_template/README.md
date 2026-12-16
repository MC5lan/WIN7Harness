# 插件模板

复制整个目录为新插件，然后：

1. 重命名目录为你的插件 `id`（小写字母、数字、`_`、`-`）。
2. 修改 `harness-plugin.json`：`id`、`name`、`description`、`mcp.command`、`permissions`。
3. 在本目录执行 `go mod init win7harness/plugins/<id>`。
4. 在 `main.go` 的 `tools/list` / `tools/call` 里实现你的工具。
5. 运行 `.\build.ps1` 生成 exe 与 ZIP，在应用「扩展与插件 → 已安装插件」中安装。

详细规范见 [插件开发指南](../../docs/plugin-development.md)。
