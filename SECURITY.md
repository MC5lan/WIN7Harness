# 安全策略 / Security Policy

## 报告问题

请不要在公开 Issue 里贴 API Key、会话正文、代理凭据或完整配置。

请通过 GitHub Security Advisories 私下报告：

https://github.com/MC5lan/WIN7Harness/security/advisories/new

如果该入口不可用，再开一个不包含敏感细节的 Issue，说明“需要私下联系”。

## 威胁模型与已知限制

- [威胁模型](docs/threat-model.md)：资产、信任边界、攻击者能力、现有缓解与非目标。
- [已知限制](docs/known-limitations.md)：沙箱、远程台、MCP、更新、UI、评测等当前缺口。

## 本项目会处理的数据

- 模型 API Key（标准模式 DPAPI，便携模式 U 盘密码 + AES-256-GCM）
- 会话、附件、快照、日志、代码索引
- 插件代码、插件配置记录、索引公钥与 `browser-profile` 登录态
- 可选的远程指挥台配对 token、MCP 凭据

## 命令执行

- `auto` 模式只自动放行只读白名单（如 `dir`、`type`、`where`、`git status`、`go version`）；未知命令和写命令默认询问用户。
- 删除/覆盖/提权类命令（`del /s`、`rd /s`、`robocopy /MIR`、`takeown`、`sdelete`、`cipher /w`、`icacls /grant` 等）按高危处理。
- `run_command` 的工作区外 `cwd`、全盘递归搜索、UNC 路径都会先确认或直接拒绝；无法确认时 fail-closed。

## 插件与浏览器自动化

- 插件以当前用户权限运行，`permissions` 只是告知，不是沙箱；只安装可信来源。
- 清单签名只覆盖 `harness-plugin.json`；整包代码依赖索引 SHA256、市场审核和用户判断。本地无索引安装会标记“整包未校验”。
- 市场索引必须带 `index.sig.json`；私有源公钥要显式导入。官方默认索引尚未上线。
- 浏览器自动化使用独立 `browser-profile` 和域名白名单；登录态/下载文件仍可能含敏感信息，不要公开回传整个目录。

## 建议

- 不要在公共仓库提交 `config.json`、`data/`、`sessions/`、`keys/`、更新私钥。
- 分享诊断包前先打开 `config.redacted.json` 检查；支持包会清空 Key/密文，但不保证
  会话正文和路径完全脱敏。
- U 盘丢失风险请用 BitLocker To Go / VeraCrypt 保护整个盘；U 盘密码只保护 API Key。
- 在不可信项目里运行工具前，先看确认弹窗和命令参数；高危操作默认需要确认。
