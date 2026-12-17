---
id: SPEC-045
title: 支持按参数打印 PDF 并落盘
status: done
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

- [x] AC-1：定稿的打印选项可复现地透传到 `Page.printToPDF`：纸张、边距、`printBackground`、`displayHeaderFooter`、页眉/页脚模板与页码范围均有协议级断言。
- [x] AC-2：真实 Chromium 109 生成的文件以 `%PDF-` 开头且可被测试用 PDF 读取辅助验证；多页 fixture 的总页数与页码范围筛选后的页数均符合预期。
- [x] AC-3：不同纸张尺寸在输出 PDF 页面盒中可区分；页眉/页脚模板中的可识别文本与打印背景开关在生成内容或渲染检查中可验证。
- [x] AC-4：`transferMode=ReturnAsStream` 的多个分块被完整拼接并正确关闭流；模拟分块读取失败时不发布最终文件，也不返回成功记录。
- [x] AC-5：成功结果的绝对路径、实际字节数、SHA256 与实际落盘文件一致；目标是白名单外或经符号链接/目录联接逃逸时，在调用 `Page.printToPDF` 前拒绝。
- [x] AC-6：只读模式或未声明对应 M3 能力的引擎拒绝打印且无文件副作用；允许、拒绝和失败写结构化审计（动作、耗时、错误码、target/page/frame）。
- [x] AC-7：用户 PDF 不受失败产物保留天数清理；`testFailureArtifacts` 等现有策略回归不退化，amd64/386 构建通过。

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

## 实现记录

- 状态：done（2026-12-17）
- 实现摘要：
  - `internal/browser/core/pdf.go`：新增 `PDFOptions`、`PDFResult`、`PDFPrinter`。纸张与边距单位为英寸；`PaperWidth`/`PaperHeight` 为 `0` 时采用默认 Letter（8.5×11），边距 `0` 表示无边距；`Normalize`/`Validate` 拒绝空路径、NUL、负值、NaN/Inf 与非法纸张/边距。`PDFResult.Validate` 先校验完整 `ArtifactRecord`（含拒绝非空 `Upload`），再校验规范绝对路径、正字节数、小写 SHA256 与统一记录一致。
  - `internal/browser/core/engine.go`：新增 `CapabilityPDF`，`CapabilitiesM3 = CapabilityFileUpload | CapabilityPDF`；Chromium 109 适配器声明 M3 能力，其他引擎保持零能力 fail closed。
  - `internal/browser/core/errors.go`：移除合并遗留的重复 `CodePathNotAllowed`/`CodeReadOnly` 常量声明（修复原 HEAD 编译失败）；新增 `invalid_pdf`、`pdf_failed` 错误码及 `NewInvalidPDF`/`NewPDFFailed` 构造器。
  - `internal/browser/page/pdf.go`：`Page.PrintToPDF` 在调用 `Page.printToPDF` 前完成选项、能力、只读、白名单、链接/目录联接逃逸、失败产物保留目录与目标已存在校验；协议参数固定透传 `paperWidth`、`paperHeight`、`marginTop/Bottom/Left/Right`、`printBackground`、`displayHeaderFooter`、`headerTemplate`、`footerTemplate`、`pageRanges` 与 `transferMode=ReturnAsStream`。`IO.read` 以 64KiB 分块读取并支持 base64/原文，循环至 `eof=true`；`IO.close` 使用独立 5 秒清理上下文，成功与失败/取消路径均关闭流；`Page.printToPDF`、流读取和发布前正确区分 `canceled`。创建输出目录前后均复验原始路径，PDF 内容写入目标同目录临时文件，校验 `%PDF-` 头、临时文件大小与 SHA256 后无覆盖原子发布；失败只清理本次临时文件，不删除同目录已有用户文件；审计动作 `pdf` 仅写固定字段，不记录模板、路径或文件内容。
  - `internal/browser/page/pdf_publish_windows.go` / `pdf_publish_other.go`：Windows 将绝对路径规范化为 `\\?\`/`\\?\UNC\` 扩展长度形式后使用 `MoveFileW` 无替换同目录原子移动（覆盖 Win7 长路径）；非 Windows 使用同目录硬链接发布。
  - `testdata/browsersite/pdf.html`：保持 12 个 300px 区块，新增固定高度标题/提示与红色 `PDF-BACKGROUND-045` 打印背景标记，使 A4/Letter 多页分页稳定；`testdata/browsersite/README.md` 同步说明。
  - 新增测试：`internal/browser/core/pdf_test.go`、`internal/browser/page/pdf_test.go`、`internal/browser/page/pdf_publish_windows_test.go`、`internal/browser/pdf_inspect_test.go`、`internal/browser/m3_pdf_e2e_windows_test.go`。
- 验收标准逐条证据：
  - AC-1：`TestPDFOptionsProtocolPassThroughAndStreaming` 断言 `Page.printToPDF` 全部定稿字段与 `transferMode=ReturnAsStream`；`TestPDFOptionsNormalizeDefaultsAndValidation` 覆盖默认纸张、显式值与非法输入。
  - AC-2：`TestM3E2EPDF/full_multi-page_with_options` 在真实 Chromium 109 验证输出以 `%PDF-` 开头，测试辅助解析总页数为 4；`page_ranges` 验证 `pageRanges="2-3"` 输出 2 页。
  - AC-3：`TestM3E2EPDF/different_paper_size` 与 `full_multi-page_with_options` 验证 A4 MediaBox 约 595.4×841.7pt、Letter 约 612×792pt 可区分；`coreutil.ExtractPDFText` 可识别页眉/页脚模板文本 `PDF-HEADER-045`/`PDF-FOOTER-045`；`full_multi-page_with_options` 与 `print_background_disabled` 分别验证 `printBackground=true` 存在红色填充、`false` 不存在，`display_header_footer_disabled` 保留非空模板验证 `displayHeaderFooter=false` 不渲染页眉页脚。
  - AC-4：`TestPDFOptionsProtocolPassThroughAndStreaming` 用 base64/原文/base64 三个分块验证完整拼接与 `IO.close` 一次；`TestPDFStreamFailuresCleanupAndAudit` 覆盖读取失败、base64 解码失败、关闭失败、非法头、空分块、`Page.printToPDF` 期间取消、`IO.close` 期间取消及流中取消等场景，均不发布最终文件、不返回成功记录、正确分类错误、关闭流并仅清理临时文件。
  - AC-5：单测与 `TestM3E2EPDF` 独立 `os.ReadFile` 比对 `Path`/`Size`/`SHA256` 与统一产物记录；`TestPDFPolicyReadOnlyAndCapabilityRejectedBeforeCDP` 与 E2E 白名单外/目录联接逃逸子用例断言 `Page.printToPDF` 前拒绝（fake 端零 CDP 调用），并覆盖打印期间新出现目录联接时建目录前拒绝、白名单外无目录副作用；已存在目标不覆盖。
  - AC-6：`TestPDFPolicyReadOnlyAndCapabilityRejectedBeforeCDP` 验证只读与未声明 `CapabilityPDF` 的引擎零 CDP 调用、无文件并写拒绝审计；`TestPDFOptionsProtocolPassThroughAndStreaming`、`TestPDFInvalidOptionsRejectedBeforeCDP`、`TestPDFStreamFailuresCleanupAndAudit` 覆盖 allowed/denied/failed 审计固定字段，且日志/审计不含页眉页脚模板文本；E2E readonly 子用例验证真实页面无文件副作用。
  - AC-7：`TestPDFUserFileSurvivesFailureArtifactsRetention` 验证失败产物清理后用户 PDF 仍存在；`TestFailureArtifacts` 回归通过；路径策略拒绝 PDF 写入失败产物保留目录；amd64/386 `go build ./...` 通过；`go test ./internal/tools -run TestBrowser -count=1` 通过。
- 验证记录（2026-12-17，Windows amd64，Go 1.20.14，工作目录 `C:\Users\zarak\Desktop\harness`，GOCACHE 指向工作区 `.gocache`；真实 Chromium 用例在非沙箱宿主环境运行，设置 `WIN7H_CHROMIUM109_DIR=third_party\chromium109\runtime\1070054\x64`、`W7H_REQUIRE_BROWSER=1`）：
  - `go test ./internal/browser/page ./internal/browser/core -run 'TestPDF' -race -count=1`：退出码 0。
  - `go test ./internal/browser -run '^TestM3E2EPDF$' -count=1 -v`：退出码 0；A4 多页（4 页）、页码 2-3（2 页）、纸张尺寸、页眉页脚/背景、白名单外/目录联接逃逸、只读子用例通过；符号链接子用例因当前 Windows 账户缺少创建权限按测试约定 skip。
  - `go test ./internal/browser/core ./internal/browser/page -race -count=1`（非沙箱宿主环境，含 TestFixtures/TestPerf）：退出码 0（core 2.253s / page 58.934s）。
  - `go test ./internal/browser -run '^TestM3E2E' -count=1 -v`（非沙箱宿主环境）：退出码 0；上传 12 个子场景、下载两个用例、PDF 用例均通过。
  - `go test ./internal/browser/page -run TestFailureArtifacts -count=1`：退出码 0。
  - `go test ./internal/tools -run TestBrowser -count=1`（非沙箱宿主环境）：退出码 0。
  - `go test ./cmd/browsersite -count=1`：退出码 0。
  - `go build ./...` 与 `$env:GOARCH="386"; go build ./...`：退出码 0。
  - `go vet ./internal/browser/core ./internal/browser/page ./internal/browser`、`gofmt -l`（改动文件）与 `git diff --check`：退出码 0（无格式/空白问题）。
  - 未验证：未在 GitHub Actions 实跑；Win7 真机验证仍归 `SPEC-019` release gate；本机无符号链接创建权限，符号链接路径由目录联接 reparse point 用例及既有 `LocalPathPolicy` 测试覆盖。
- CI 影响：已覆盖
  - 变更：新增 PDF 契约/测试、PDF 页面实现与平台发布文件、真实 Chromium E2E `TestM3E2EPDF` 与测试辅助；修改 fixture `testdata/browsersite/pdf.html`；无新依赖、运行时或服务依赖，`go.mod`/`go.sum` 未修改。
  - 命令与出处：`.github/workflows/ci.yml#e2e-browser` 的 `-run` 正则与 `$required` 已包含 `TestM3E2EPDF`；本地实际执行命令 `$env:WIN7H_CHROMIUM109_DIR='third_party\chromium109\runtime\1070054\x64'; $env:W7H_REQUIRE_BROWSER='1'; go test ./internal/browser -run '^TestM3E2EPDF$' -count=1 -v`，并在非沙箱宿主环境通过。
  - 本地结果：PDF 定向单测（含新增取消、关闭、路径竞态、长路径发布测试）、真实 Chromium 109 PDF E2E、`internal/browser/core` 全量、`TestFailureArtifacts`、amd64/386 构建与静态检查均通过；GitHub Actions 尚未实跑。
  - 影响范围：`.github/workflows/ci.yml`、`internal/browser/**`、`testdata/browsersite/**`。
- 审查修复记录（2026-12-17）：
  - `Page.printToPDF` 调用期间取消改为返回 `canceled`；`IO.close` 固定使用独立 5 秒清理上下文，发布前复核取消。
  - Windows `MoveFileW` 输入增加扩展长度路径规范化，新增 `TestWindowsExtendedPath` 与 `TestPublishPDFTempLongPath`。
  - `PDFResult.Validate` 调用 `ArtifactRecord.Validate` 并完整比较统一产物记录，拒绝非空 `Upload`。
  - E2E 将关闭页眉页脚与关闭打印背景拆分为独立非空断言；移除 fixture 中强制打印背景的 `print-color-adjust: exact`，避免 `printBackground=false` 被 CSS 覆盖。
  - `MkdirAll` 前后均复验原始路径，新增打印期间创建目录联接的竞态测试。
  - `TestM3E2EPDF` 已加入 CI `e2e-browser` 的 `-run` 与 `$required`。
- 阶段交接：M3 尚余 `SPEC-046..048` 为 draft，当前阶段尚未收口；阶段收口时仍建议显式调用 `stage-ci` 复核完整 E2E 门禁；本技能不自动调用。
