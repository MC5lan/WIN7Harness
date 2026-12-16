---
id: SPEC-002
title: 安全安装与卸载本地插件包
status: done
priority: P1
depends-on: [SPEC-001]
source:
  - docs/requirements.md#FR-3
  - docs/requirements.md#FR-12
  - docs/requirements.md#NFR-4
  - docs/requirements.md#NFR-9
owner: unassigned
---

# SPEC-002: 安全安装与卸载本地插件包

## 背景

用户需要从本地 ZIP 安装插件。ZIP 是不可信输入，必须在落盘前完成路径、类型和大小校验，并保证失败不破坏已安装版本。

## 范围

- 包含：
  - `internal/plugin/install.go`：本地 ZIP 校验、解压到临时目录、二次校验、原子重命名。
  - `internal/plugin/lifecycle.go`：卸载文件与配置记录（进程停止配合 SPEC-003/004）。
  - 安装失败清理、配置保存失败回滚。
- 不包含：
  - 下载（SPEC-008）、签名（SPEC-006）、依赖（SPEC-009）、升级/回滚（SPEC-011）。

## 验收标准

- [x] AC-1：合法 ZIP 安装到 `plugins/<id>/<version>/`，清单可再次解析，配置文件出现 `plugins` 记录且默认 `enabled=false`。
- [x] AC-2：ZIP 含绝对路径、盘符、UNC、`..`、符号链接、硬链接或非常规文件时拒绝，最终目录不产生文件。
- [x] AC-3：根目录无清单、多个清单或清单在子目录时拒绝。
- [x] AC-4：文件数 > 2000、单文件 > 64 MB、解压总量 > 256 MB、压缩比 > 200:1 时拒绝。
- [x] AC-5：解压中途失败时 `.tmp` 目录被清理，已有版本目录不变。
- [x] AC-6：目标 `<id>/<version>` 已存在时拒绝覆盖（升级走 SPEC-011）。
- [x] AC-7：配置保存失败时删除刚安装的版本目录，配置无残留记录，返回可读错误。
- [x] AC-8：卸载删除插件目录与配置记录，不修改 `mcp_servers`、技能或命令。
- [x] AC-9：卸载时目录被占用导致删除失败，返回错误并恢复配置记录，不留下“配置已删但文件还在”的状态。
- [x] AC-10：所有拒绝路径都返回阶段化错误（校验/解压/落盘/配置），便于 UI 展示。

## 技术说明

- 安装根目录：`filepath.Join(core.LocalDataDir(), "plugins")`。
- 临时目录：`plugins/.tmp/<id>-<random>`，与目标同卷，保证 `os.Rename` 原子。
- ZIP 条目校验必须在写入前基于 `zip.File.FileInfo()` 判断；解压时再次确认实际类型。
- 路径归一化后使用 `filepath.Rel(target, dest)`，结果以 `..` 开头即拒绝。
- 配置写入复用 `core.Save`（或现有保存函数）；失败时回滚目录。
- 卸载顺序：确认未被依赖（SPEC-009）→ 停止 MCP（SPEC-003）→ 重命名为回收目录 → 保存配置 → 删除回收目录。
- 运行中是否允许卸载由 SPEC-004 决定；本票提供底层函数，不直接弹 UI。

## 依赖与风险

- 依赖：SPEC-001（清单与配置）。
- 风险：Windows 文件锁导致删除失败；必须保留回滚路径。
- 风险：压缩炸弹；除大小限制外记录拒绝日志。

## 验证方式

```powershell
go test ./internal/plugin -run "Install|Uninstall|Zip"
```

测试用临时目录构造：正常包、路径穿越包、符号链接包、超大包、重复安装、失败清理、卸载占用。

## 未决问题

- [ ] Q5：卸载是否保留插件数据目录？影响 AC-8 的默认行为。
- [ ] Q8：插件包最大体积是否就是 64 MB？当前按 NFR-4。

## 实现记录（2026-12-09）

- 新增 `internal/plugin/install.go`：根清单唯一性、路径/盘符/UNC/`..`/符号链接/非常规文件拒绝、文件数与大小上限、压缩比限制、临时目录 + 原子重命名、配置保存失败清理（含空父目录）。
- 卸载：目录先移到回收目录，配置保存失败回滚目录与记录。
- 验证：`go test ./internal/plugin` 通过；覆盖正常安装、路径穿越、符号链接、缺清单、子目录清单忽略、目标已存在、压缩炸弹、文件数超限、临时目录清理、重复安装、配置保存失败回滚、卸载回滚。
- 说明：ZIP 内同名根清单会在打包层被覆盖，无法构造“两个根清单”输入；代码按“唯一根清单”判定。
