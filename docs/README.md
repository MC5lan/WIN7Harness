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
| [specs/index.md](specs/index.md) | 插件市场 15 张 SPEC 与实现状态 |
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

版本化设计/审计/压测/验证文档已移入 [`archive/`](archive/README.md)，**不再作为当前行为依据**：

- [`archive/iteration-notes/`](archive/iteration-notes/)：迭代说明 v1.7–v1.29、功能对比、UI 重设计、审计与压测记录、Win7 roadmap/enterprise、installer/update-signing、canvas/ui-performance 等
- [`archive/validation/`](archive/validation/)：2026-11-30 的 Win7 验证日志与报告、WebUI 探针报告

仍留在 `docs/`、但属于历史或工具链引用的文件：

- `使用说明.txt`：v3.6.0 历史手册，随发布包分发
- `bench-baseline-v1.34.0.*`、`bench-baseline-v2.1.0-win7.json`、`rsi-v1.32.md`：被 Go 测试直接读取
- `win32-api-notes.md`：CONTRIBUTING / ARCHITECTURE 仍作为 Win32 API 参考

原 `win7-validation-20261204-v320/v330/v340/v341/v350.md` 已合并进
[win7-validation-20261204.md](win7-validation-20261204.md)；单版本原文见 git 历史。

需要追溯旧决策时看归档；新增设计请优先更新 ARCHITECTURE / COMPATIBILITY，避免继续堆版本化文档。
