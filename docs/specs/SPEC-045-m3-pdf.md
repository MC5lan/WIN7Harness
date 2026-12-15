---
id: SPEC-045
title: 支持按参数打印 PDF 并落盘
status: draft
priority: P1
depends-on: [SPEC-042]
source:
  - docs/browser-core-requirements.md#FR-3.3
  - docs/browser-core-requirements.md#NFR-7
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-045: 支持按参数打印 PDF 并落盘

## 背景

M3 要求把页面打印成可校验的 PDF，并支持纸张、边距、背景、页眉页脚与页码范围。Chromium 109 的能力矩阵已实测 `Page.printToPDF` 及 `transferMode=ReturnAsStream`，因此需要提供稳定的 core 接口、流式落盘、产物元数据和失败清理。

## 范围

- 包含：
  - 扩展 `core` 的 PDF 选项/结果契约；实现放 `internal/browser/page/pdf.go`。
  - 调用 `Page.printToPDF`，支持纸张尺寸、边距、打印背景、显示/隐藏页眉页脚、页眉页脚模板与页码范围。
  - 使用 `transferMode=ReturnAsStream` 分块读取并关闭 CDP 流，组装最终 PDF。
  - 输出必须位于白名单目录，先写临时文件再原子发布，失败不留下伪成功文件。
  - 返回统一产物记录（路径、大小、SHA256）并写允许/拒绝/失败审计；用户 PDF 不参与失败产物自动清理。
- 不包含：
  - PDF 预览器、合并/拆分、OCR、文本抽取服务或应用层导出 UI。
  - M7 面向模型的 `browser_pdf` 工具及交互确认。
  - 浏览器原生对话框打印、打印机设备或云打印。
  - Win7 真机结论（仍归 `SPEC-019` release gate）。

## 验收标准

- [ ] AC-1：定稿的打印选项可复现地透传到 `Page.printToPDF`：纸张、边距、`printBackground`、`displayHeaderFooter`、页眉/页脚模板与页码范围均有协议级断言。
- [ ] AC-2：真实 Chromium 109 生成的文件以 `%PDF-` 开头且可被测试用 PDF 读取辅助验证；多页 fixture 的总页数与页码范围筛选后的页数均符合预期。
- [ ] AC-3：不同纸张尺寸在输出 PDF 页面盒中可区分；页眉/页脚模板中的可识别文本与打印背景开关在生成内容或渲染检查中可验证。
- [ ] AC-4：`transferMode=ReturnAsStream` 的多个分块被完整拼接并正确关闭流；模拟分块读取失败时不发布最终文件，也不返回成功记录。
- [ ] AC-5：成功结果的绝对路径、实际字节数、SHA256 与实际落盘文件一致；目标是白名单外或经符号链接/目录联接逃逸时，在调用 `Page.printToPDF` 前拒绝。
- [ ] AC-6：只读模式或未声明对应 M3 能力的引擎拒绝打印且无文件副作用；允许、拒绝和失败写结构化审计（动作、耗时、错误码、target/page/frame）。
- [ ] AC-7：用户 PDF 不受失败产物保留天数清理；`testFailureArtifacts` 等现有策略回归不退化，amd64/386 构建通过。

## 技术说明

- 能力矩阵（2026-12-11）已记录 Chromium 109 对 `Page.printToPDF` 默认参数与 `transferMode=ReturnAsStream` 均为 supported；M3 复用该事实，不假设 base64 大载荷实现。
- 产物与路径策略复用 `SPEC-042`；`core` 仍禁止依赖 CDP 或 `internal/core`。
- 若 PDF 流读取中断，应关闭流并清理本次临时文件；不得删除同目录已有的用户文件。
- 页眉页脚模板属于调用方输入，写入前沿用已有脱敏/日志边界，不把敏感内容写入审计。

## 依赖与风险

- 依赖：`SPEC-042` 的产物记录、路径白名单、只读策略与审计契约。
- 风险：PDF 内容流常被压缩，验收辅助需解析对象/解压内容或检查页面盒，不能只靠原始字节搜索。
- 风险：`IO.read` 分块大小、EOF 与关闭时机处理不当会截断 PDF；需以多分块 fake 和真实 Chromium 输出双重验证。
- 风险：页眉页脚模板会改变版式，不应让测试依赖非确定性的字体像素结果。

## 验证方式

```powershell
go test ./internal/browser/page ./internal/browser/core -run 'TestPDF' -race -count=1
go test ./internal/browser -run 'TestM3E2EPDF' -count=1 -v
go test ./internal/browser/page -run TestFailureArtifacts -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

fixture 提供固定多页内容、打印背景标记和可分页区块；测试比较 PDF 头、页数、页码范围与页面盒，并以独立文件读取比对大小和 SHA256。

## 未决问题

- 无阻断问题。M3 仅实现需求文档列出的 PDF 与权限边界；交互确认仍由 M7-10 负责。