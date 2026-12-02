# WebUI 功能探针报告（2026-12-02）

- 环境：Windows 7 Ultimate SP1 x64 VM（VirtualBox）
- 构建：WIN7 Harness v3.0.2，WebView2 Fixed 109.0.1518.78
- 测试入口：`WIN7H_WEBCHAT_TEST_REPORT=<报告路径>`，页面内嵌 `web/test_probe.js`
- 结果：**84 项检查，0 失败，0 前端异常，70 个可见按钮**
- 离线自检：75 通过 / 0 失败 / 2 跳过
- 原始报告：[webui-probe-report-20261202.json](webui-probe-report-20261202.json)

## 覆盖内容

- 启动与页面绑定、未配置模型状态
- 欢迎引导关闭
- 输入框未配置时仍可编辑；发送/回车引导设置页
- 对话 / 自动化 / 设置三个主入口
- 全部设置分区渲染与控件数量
- 顶部对话 / 用量 / 工作区页签
- `Ctrl+K` 命令面板：打开、过滤、18 条命令、执行、关闭
- 确认弹窗、Diff 审阅弹窗
- 会话右键菜单、重命名弹窗、删除弹窗
- 便携模式密码弹窗打开/关闭
- 浅色/深色主题预览
- 模型/API Key/Base URL 保存并启动引擎
- 设置、状态、用量、工作区、扩展、自动化、通知、比较、远程、MCP 模板、便携状态、诊断等后端绑定
- 新建、重命名、归档、恢复、删除会话
- 全局 UI 错误捕获

## 复现

在装有 Fixed 109 运行时的 Win7 或 Windows 上：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\webui_probe.ps1 `
  -Exe .\dist\WIN7Harness-amd64.exe `
  -Runtime .\dist\WebView2\109.0.1518.78\x64 `
  -Home $env:TEMP\win7h-probe `
  -Report $env:TEMP\win7h-probe\report.json
```

探针使用临时数据目录，会创建一个测试会话并写入测试 API Key；不会接触用户的正式配置。原生文件选择/保存对话框和真实模型网络请求不在自动探针范围内。
