# 文档索引 / Docs

当前产品行为以根目录 [README.md](../README.md)、[ARCHITECTURE.md](ARCHITECTURE.md)、[COMPATIBILITY.md](COMPATIBILITY.md) 为准；插件包/清单/索引契约以 [plugin-spec.md](plugin-spec.md) 为准。

## 当前文档

| 文档 | 内容 |
| :--- | :--- |
| [../README.md](../README.md) | 下载、安装、快速开始、评测基线 |
| [../GUIDE.md](../GUIDE.md) | **完整用户指南：每个功能怎么用、参数、限制、CLI、排障** |
| [ARCHITECTURE.md](ARCHITECTURE.md) | 分层、Agent 状态机、工具/权限、数据目录、更新 |
| [COMPATIBILITY.md](COMPATIBILITY.md) | Win7/Go/WebView2、安全沙箱、已知限制、验证 |
| [使用说明.txt](使用说明.txt) | v3.6.0 历史手册；当前功能以 GUIDE.md 为准 |
| [webview2-ui.md](webview2-ui.md) | WebView2 页面、CSP、Win7 打包 |
| [requirements.md](requirements.md) | 插件系统需求、范围、验收与里程碑 |
| [plugin-spec.md](plugin-spec.md) | 插件包、清单、签名、索引和生命周期规范 |
| [plugin-development.md](plugin-development.md) | 插件作者打包/签名/上架指南 |
| [plugin-review-checklist.md](plugin-review-checklist.md) | 插件上架审核清单 |
| [decisions.md](decisions.md) | 插件架构决策记录（ADR） |
| [specs/index.md](specs/index.md) | 插件市场 14 张 SPEC 与实现状态 |
| [examples/README.md](examples/README.md) | 示例插件、签名索引与本地校验 |
| [../registry/README.md](../registry/README.md) | 官方签名索引、信任根、构建/签名/上架流程 |
| [win7-plugin-validation-20261210.md](win7-plugin-validation-20261210.md) | **Win7 SP1 x64 VM：插件双架构自检/UI/生命周期/评测实测** |
| [release-process.md](release-process.md) | 版本、tag、签名、Gitee 镜像与分片 |
| [threat-model.md](threat-model.md) | 信任边界、攻击者能力与缓解 |
| [known-limitations.md](known-limitations.md) | 沙箱、插件、远程台、MCP、更新与 UI 当前缺口 |
| [token-budget.md](token-budget.md) | token 估算、真实 usage 校准，以及不内嵌 BPE 词表的原因 |
| [win7-validation.md](win7-validation.md) | 真机/VM 判定口径、脚本与证据 |
| [win7-validation-20261204.md](win7-validation-20261204.md) | 2026-12-04 汇总：v3.2.0–v3.5.0 自检 75/0/2 ×2；host UI 124–130；Win7 UI 123/123 |
| [win7-validation-20261206-v360.md](win7-validation-20261206-v360.md) | **v3.6.0 Win7 SP1 VM：自检 75/0/2 ×2；UI 探针 215/215 ×2** |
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
- 原 `win7-validation-20261204-v320/v330/v340/v341/v350.md` 已合并进
  [win7-validation-20261204.md](win7-validation-20261204.md)；单版本原文见 git 历史

需要追溯旧决策时再看这些文件；新增设计请优先更新 ARCHITECTURE / COMPATIBILITY，避免继续堆版本化文档。
