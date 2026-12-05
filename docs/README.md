# 文档索引 / Docs

当前行为以根目录 [README.md](../README.md)、[ARCHITECTURE.md](ARCHITECTURE.md)、[COMPATIBILITY.md](COMPATIBILITY.md) 为准。

## 当前文档

| 文档 | 内容 |
| :--- | :--- |
| [../README.md](../README.md) | 下载、安装、快速开始、评测基线 |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 分层、Agent 状态机、工具/权限、数据目录、更新 |
| [COMPATIBILITY.md](COMPATIBILITY.md) | Win7/Go/WebView2、安全沙箱、已知限制、验证 |
| [使用说明.txt](使用说明.txt) | 命令、配置、安装与常见问题 |
| [webview2-ui.md](webview2-ui.md) | WebView2 页面、CSP、Win7 打包 |
| [release-process.md](release-process.md) | 版本、tag、签名、Gitee 镜像与分片 |
| [threat-model.md](threat-model.md) | 信任边界、攻击者能力与缓解 |
| [known-limitations.md](known-limitations.md) | 沙箱、远程台、MCP、更新与 UI 当前缺口 |
| [token-budget.md](token-budget.md) | token 估算、真实 usage 校准，以及不内嵌 BPE 词表的原因 |
| [win7-validation.md](win7-validation.md) | 真机/VM 判定口径、脚本与证据 |
| [win7-validation-20261204.md](win7-validation-20261204.md) | 2026-12-04 统一验证：自检 75/0/2 ×2，UI 123/123 ×2 |
| [win7-validation-20261204-v320.md](win7-validation-20261204-v320.md) | v3.2.0 Win7 自检：amd64/386 均为 75/0/2 |
| [win7-validation-20261204-v330.md](win7-validation-20261204-v330.md) | v3.3.0 Win7 自检 + 附件拖拽 UI smoke |
| [win7-validation-20261204-v340.md](win7-validation-20261204-v340.md) | v3.4.0 Win7 自检 + Agent eval |
| [win7-validation-20261204-v341.md](win7-validation-20261204-v341.md) | v3.4.1 Win7 自检 + Markdown UI smoke |
| [win7-validation-20261204-v350.md](win7-validation-20261204-v350.md) | v3.5.0 Win7 自检 + MCP/沙箱 |
| [deps-audit.md](deps-audit.md) | 依赖与许可证 |
| [../SECURITY.md](../SECURITY.md) | 漏洞报告与数据处理 |

## 历史文档

以下版本化设计/审计/压测文档保留作历史记录，**不再作为当前行为依据**：

- `迭代说明-v*.md`、`功能对比与迭代规划-v1.1.md`
- `redesign-v1.30.0.md`、`交互与UI改进方案-v1.31.0.md`、`UI重设计-v1.40.1.md`
- `性能与稳定性审计-v1.31.1.md`、`审计-忽略错误-v1.29.0.md`
- `bench-baseline-*.md/json`、`压测结果-v1.40.1.md`、`对标harness压测方案-v1.40.1.md`
- `rsi-v1.32.md`、`realrepo-refactor-v1.35.0.md`
- `win7-cross-version-roadmap-v1.36.md`、`win7-enterprise-network-v1.36.md`
- `installer-v1.37.md`、`update-signing-v1.36.md`、`canvas-render.md`、`ui-performance.md`、`win32-api-notes.md`
- `webui-probe-report-*.md/json`、`win7-validation-20261130.md` 及其日志/JSON

需要追溯旧决策时再看这些文件；新增设计请优先更新 ARCHITECTURE / COMPATIBILITY，避免继续堆版本化文档。
