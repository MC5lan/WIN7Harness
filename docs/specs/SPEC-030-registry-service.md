---
id: SPEC-030
title: 官方 registry 托管服务与审核后台
status: done
priority: P1
depends-on: [SPEC-029]
source:
  - docs/requirements.md#FR-4
  - docs/requirements.md#FR-5
  - docs/requirements.md#FR-6
  - docs/decisions.md#ADR-009
owner: unassigned
---

# SPEC-030: 官方 registry 托管服务与审核后台

## 背景

`registry/` 已有静态签名索引、信任根和示例包，`registryadmin` 可在本地改索引并签名。本文定义一个让作者自助提交、维护者审核、审核后发布的服务端的最小形态；**已实现**（`cmd/registryserve` + `internal/registryservice`，验收项已勾选，见下方实现记录）。

## 目标

1. 作者通过 HTTPS 上传已签名插件 ZIP 与说明，不需要直接改 `index.json`。
2. 服务端复用 `plugincheck` 的校验：清单、签名、包哈希、权限、依赖、`min_app_version`。
3. 维护者审核后，由受控发布流程更新并签名官方索引。
4. 客户端只看到已发布、已签名的索引，不接触上传后台。
5. 所有提交、审核、发布、撤回都有审计记录。

## 范围

- 包含：
  - 提交 API 与最小 Web 页面（登录、上传、查看状态）。
  - 审核队列（通过/拒绝/要求修改/撤回）。
  - 发布任务：合并条目、生成 `index.json`、签名、上传/更新静态文件。
  - 存储：插件 ZIP、元数据、审计日志。
  - 身份：首版可用 GitHub OAuth（作者） + 维护者白名单。
  - 限流、大小限制、病毒扫描钩子、隔离区。
- 不包含：
  - 评分、下载量、付费、评论。
  - 自动安装插件运行时。
  - 插件沙箱（见 SPEC-031）。
  - 自助上架免审核。

## 验收标准（草案）

- [x] AC-1：未登录不能上传；登录作者只能看到自己的提交。（OAuth 先用模拟服务测试，2026-12-12 已用真实 GitHub OAuth 登录 MC5lan 验证）
- [x] AC-2：上传 ZIP 必须通过清单解析、作者签名、整包哈希、权限枚举、依赖可解与大小限制；失败给出阶段化错误。
- [x] AC-3：重复的 ID+版本被拒绝，除非维护者显式执行替换并记录原因。（当前一律拒绝；替换流程未做）
- [x] AC-4：可疑文件进入隔离区，未审核前不会出现在公开索引或下载目录。（可配置扫描钩子）
- [x] AC-5：审核动作（通过/拒绝/修改/撤回）写入不可篡改的审计日志，含操作者、时间、原因。
- [x] AC-6：发布只在审核通过后执行；索引签名私钥不驻留在 Web 进程，发布任务通过离线签名或受控 CI secret 完成。
- [x] AC-7：公开端只提供签名索引与已发布包；支持 ETag/Last-Modified，客户端 304 复用缓存。
- [x] AC-8：索引 `index.json` 保持 LF，签名按原始字节校验；发布后自动跑 `plugincheck`。（由 `registryadmin` 与 CI 完成）
- [x] AC-9：下载与上传都有速率/体积限制（每 IP 每分钟限流、上传上限）；错误不泄露私钥、token 或服务器路径。
- [x] AC-10：备份与恢复演练：索引、包、审计日志可恢复。

## 最小数据模型

| 表/对象 | 关键字段 |
| :--- | :--- |
| `submissions` | id、plugin_id、version、author_id、zip_path、sha256、status、created_at |
| `reviews` | submission_id、reviewer、decision、reason、created_at |
| `published_versions` | plugin_id、version、sha256、size、author_pubkey、published_at、yanked |
| `audit_log` | actor、action、target、detail(redacted)、at |
| `users` | id、provider、login、role(author/reviewer/admin) |

## API 草案

```text
GET  /api/v1/me
POST /api/v1/submissions                 multipart: zip, notes
GET  /api/v1/submissions/{id}
GET  /api/v1/submissions?status=pending  维护者
POST /api/v1/submissions/{id}/review     {decision, reason}
POST /api/v1/submissions/{id}/publish    维护者/发布任务
POST /api/v1/plugins/{id}/{version}/yank 维护者
GET  /index.json                         公开、签名
GET  /plugins/{file}.zip                  公开、已发布
```

## 安全边界

- 插件不是沙箱；后台审核不能替代客户端权限确认。
- 上传内容是外部输入：ZIP 路径穿越、压缩炸弹、超长清单、重复条目都按 SPEC-002/NFR-4 处理。
- 作者签名只覆盖清单；整包哈希由服务端计算并在索引中固定。
- 索引私钥是信任根：不放在 Web 进程/数据库；优先离线签名或受限 CI。
- 服务端要做 SSRF、路径、模板、上传文件名与解压后二次校验。
- 管理后台必须强制 HTTPS、CSRF 防护、会话过期和最小权限。

## 部署形态

已定方向（ADR-015）：单二进制 Go 服务（Go 1.20，`CGO_ENABLED=0`）+ bbolt + 本地磁盘 + GitHub OAuth，HTTPS 由反向代理终止。首版不需要 Kubernetes；但必须有备份和审计保留策略。后续需要多节点时再迁移到对象存储和独立数据库。

## 依赖与风险

- 依赖 SPEC-029 的索引格式和 `plugincheck`。
- 风险：审核人力（Q7 单人 7 天）可能成为瓶颈。
- 风险：恶意插件被审核通过；需要病毒扫描、人工检查与快速下架流程。
- 风险：索引私钥管理；必须与 Web 服务隔离。

## MVP 实现记录（2026-12-11）

已新增 `internal/registryservice` 与 `cmd/registryserve`：

- bbolt 存储提交、用户与审计；插件包进 `quarantine/`，审核通过后复制到公开下载目录。
- `POST /api/v1/submissions`（multipart ZIP）调用 `plugin.PreviewArchive`，要求作者签名，校验 ZIP；索引里已有的 ID+版本默认拒绝，维护者可用 `replace=1` + `replace_reason` + `expected_sha256` 发起显式替换。
- 维护者 `POST /api/v1/submissions/{id}/review` 通过/拒绝；通过时更新 `pending.json`，不持有索引私钥。
- 公开 `GET /index.json`、`/index.sig.json`、`/plugins/*`。
- 开发/维护者可用 Bearer token；生产可配 GitHub OAuth（`/auth/github`）。
- 回归：上传→列表→审核→公开包→审计；公开索引导出；重复版本 409；未授权 401。

已补：可配置扫描钩子、备份/恢复（`registryserve -backup/-restore`，有往返测试）、OAuth 模拟登录测试、每 IP 限流。

已补：多审核者批准（`-required-approvals`，按不同维护者去重）。

已补：审核 SLA 指标（`-review-sla`、`/api/v1/queue`、`/api/v1/metrics`）和显式替换流程（旧包归档、pending 记录旧/新哈希与原因）。

真实 GitHub OAuth 已于 2026-12-12 联调成功（登录用户 MC5lan）。

最小 Web 页面（登录、上传、提交状态、维护者审核）已实现。具体病毒扫描引擎、审核人力与对外 SLA 承诺仍属运营配置。

## 未决问题

- [x] 身份只支持 GitHub OAuth（2026-12-22 起全面弃用 Gitee，不再考虑 Gitee OAuth）
- [ ] 插件存储用本地磁盘还是对象存储？
- [ ] 病毒扫描用哪个引擎/服务？
- [ ] 审核 SLA 与审核者名单（Q7）。
- [ ] 是否需要作者自助撤回（yank）？
