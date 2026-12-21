---
id: SPEC-068
title: 实现视觉回归：locator clip 截图、baseline/diff/阈值与审批流程（M6-07..M6-09）
status: done
priority: P1
depends-on: [SPEC-065]
source:
  - docs/browser-core-m6-plan.md
  - docs/browser-core-requirements.md#FR-6.3
  - docs/browser-playwright-core-construction.md#M6-07..M6-09
owner: unassigned
---

# SPEC-068: 实现视觉回归：locator clip 截图、baseline/diff/阈值与审批流程（M6-07..M6-09）

## 背景

M6-07..M6-09 要求按 locator clip 截图、baseline 存储、像素 diff 与阈值、差分图以及 baseline 更新/审批流程。既有 M3 `Page.Screenshot` 已支持 PNG 与文档坐标 Clip；`LocalPathPolicy` 已提供白名单/防覆盖/只读/审计；M6 需要在其上增加元素定位、纯 Go 像素比较与显式审批写入口。

## 范围

- 包含：
  - 已有 `core/visual.go` 契约（SPEC-065）：阈值/选项/结果校验 + `CompareVisualPNG` 纯函数（解码 PNG、RGBA 像素 diff、尺寸不一致、像素上限、差分图 PNG）。
  - `page/visual.go`：Page 实现 `VisualRegression`：
    - `CaptureLocator(ctx, selector)`：按 locator 解析/actionability（复用 `Locator.perform`，含严格模式/iframe/shadow 作用域能力）计算元素在页面文档坐标的整数对齐 clip（视口矩形 + owner/frame 偏移 + 顶层 scroll，宽度/高度取整且 >0），调用 `Screenshot`（PNG+Clip）并解码校验，返回 `LocatorCapture{Selector, Clip, Width, Height, PNG, Bytes, SHA256}`；需要 `CapabilityVisual`（以及既有 `CapabilityScreenshot` 的 clip 检查）。
    - `CompareVisual(ctx, opt)`：校验选项（`invalid_visual`）；`CaptureLocator`；按 `visual_baseline` 读动作解析并读取 baseline 文件（`LocalFilePolicy` 白名单/只读、普通文件、大小上限，审计记录），缺失返回 `visual_failed` 提示先 `ApproveBaseline`；纯 Go 比较；mismatch 且 `DiffPath` 非空时经 `SaveUserArtifact(core.ArtifactDiff, ...)` 写差分图（`visual_diff` 审计，白名单/防覆盖/只读错误原样传播/不改变 matched 语义）；返回 `VisualResult`（含尺寸/像素数/比例/最大通道差/阈值/差异文件/是否匹配）。
    - `ApproveBaseline(ctx, opt)`：校验 selector/baseline 路径/非空 `Approver`（可选 `Note`）；`CaptureLocator`；经 `localPathDecision(visual_baseline, write)` 校验白名单/只读/保留目录后创建父目录、二次解析同路径、同目录临时文件 + `os.Rename` 原子替换（首次创建或更新），回读字节数/SHA256/PNG 尺寸，构造 `ArtifactRecord`（`ArtifactBaseline`），审计 `visual_baseline` 成功/拒绝/失败；返回 `BaselineResult{Path, Size, SHA256, Width, Height, Replaced, PreviousSHA256, Artifact, ApprovedBy, Note}`。compare 永不自动修改 baseline。
  - 测试：`core/visual_test.go`（已在 065 起步，补齐阈值/尺寸/1px/上限/畸形 PNG 差分图）；`page/visual_test.go`（locator clip 参数与尺寸/严格模式/iframe 或 shadow 能力、baseline 创建/匹配/mismatch/差分图/不自动更新/审批替换 `PreviousSHA256`/Approver 校验、缺失/损坏 baseline、只读/白名单/防覆盖/保留目录/审计动作、CaptureLocator 不写盘）；`page/localpath_test.go` 新动作。
- 不包含：
  - 视觉基线云端存储/审批 UI/Runner 集成（M7）。
  - OCR/像素级敏感内容擦除（明确不做；文档记限制）。
  - 新模型工具（M7）。

## 验收标准

- [x] AC-1：`CaptureLocator` 对主文档元素按 locator clip 截图，clip 为整数对齐文档坐标且尺寸与 PNG 解码尺寸一致；多匹配严格模式/隐藏元素/非法选择器返回既有结构化错误；缺能力返回 `unsupported_capability` 且零截图调用。（假传输测试）
- [x] AC-2：纯 Go diff：相同 PNG 匹配（DiffPixels=0）；任意 1px 改动检出（DiffPixels≥1、Matched=false）；尺寸不一致 `DimensionMismatch=true` 且生成差分图；`PixelThreshold`/`MaxDiffPixels`/`MaxDiffRatio` 边界语义正确；畸形/超限 PNG 返回稳定错误。（`core/visual_test.go`）
- [x] AC-3：`CompareVisual` baseline 缺失返回 `visual_failed`；匹配不写 DiffPath；mismatch 写合法 PNG 差分图（`ArtifactDiff`、`visual_diff` 审计）且结果与文件一致；baseline 内容/字节在 compare 前后不变。（假传输+真实 PNG 测试）
- [x] AC-4：`ApproveBaseline` 校验非空 `Approver`（缺省/空白 `invalid_visual`）；首次创建返回 `Replaced=false`，再次审批原子替换并返回 `Replaced=true` 与 `PreviousSHA256`；更新后 CompareVisual 匹配；只读/白名单外/链接逃逸/失败产物保留目录/目录占用路径被拒绝并审计；`visual_baseline` 审计事件字段固定不含 selector/路径/审批人内容。（`page/visual_test.go`）
- [x] AC-5：`gofmt` 干净，双架构构建与 `go test ./internal/browser/core ./internal/browser/page -count=1` 通过；真实 Chromium 109 的 1px 改动/审批路径由 SPEC-070/071 E2E 覆盖。

## 技术说明

- 元素 clip 计算：`Locator.perform` 回调中读取元素视口矩形（`route.centerTarget`/等价），通过 `route.point` 转换 owner/frame 偏移后加上顶层 `window.scrollX/Y`，整数四舍五入；若宽高 ≤0 返回 `visual_failed`；内部 op 不产生用户 trace 步骤（trace 过滤 `visual_*` 内部 op）。
- 读 baseline 使用 `LocalFileVisualBaseline` read 动作（审计记录一次）；缺少文件时在审计中为失败/拒绝结果，返回 `visual_failed`；baseline 文件大小与像素上限防止内存放大。
- `ApproveBaseline` 的更新是显式审批覆盖：同目录临时文件 `0600` → 写/同步/关闭 → `os.Rename` 替换；临时文件失败必须清理；其他用户产物仍保持 `SaveUserArtifact` 的 O_EXCL 防覆盖。
- 审计只记录固定字段（Action/Result/ErrorCode/Duration/Target/Page/Frame），不记录路径、selector、Approver、Note 或图像数据。

## 验证方式

```powershell
go test ./internal/browser/core ./internal/browser/page -run 'TestVisual' -count=1
go test ./internal/browser/core ./internal/browser/page -race -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

## 实现记录

- 日期：2026-12-21
- 状态：**done**
- 代码改动：
  - `internal/browser/core/visual.go`（SPEC-065 交付）：`VisualThreshold`/选项/结果校验与纯 Go `VisualPNGSize`/`CompareVisualPNG`（RGBA 通道差、1px 检出、尺寸不一致最大画布差分图、`PixelThreshold` 通道容忍、`Matched = !DimensionMismatch && (DiffPixels<=MaxDiffPixels || DiffRatio<=MaxDiffRatio)` 默认全 0 精确匹配、4096 维度/32MiB/像素上限）。
  - `internal/browser/page/visual.go`（新增）：Page 实现 `VisualRegression`：`CaptureLocator` 复用 `Locator.perform` 匹配/actionability 与 `Screenshot` clip，clip 为文档坐标整数对齐（owner/frame `point` + 顶层 scroll，宽高>0），PNG 校验/尺寸/SHA256；`CompareVisual` 先经 `visual_baseline` 读动作与白名单读取 baseline（缺失 `visual_failed` 提示审批、损坏/超限结构化错误），比较后 mismatch 且提供 `DiffPath` 时经 `SaveUserArtifact(ArtifactDiff)` 写差分图，匹配不写文件，baseline 不变；`ApproveBaseline` 为唯一创建/更新入口（非空 `Approver` 必填，`visual_baseline` 写动作白名单/只读/保留目录校验，二次解析同路径，同目录临时文件 `0600` + `os.Rename` 原子替换，返回 `Replaced/PreviousSHA256/SHA256/Artifact/ApprovedBy/Note`），审计固定字段不含路径/selector/审批人内容。
  - 测试：`internal/browser/core/visual_test.go`、`internal/browser/page/visual_test.go`（locator clip 参数/PNG 尺寸/严格模式/隐藏元素/缺能力零截图/取消/关闭；baseline 缺失/审批创建/匹配/1px mismatch+差分图/baseline 不变/阈值容忍/无 DiffPath/审批更新与 PreviousSHA256/尺寸不一致/目录目标/白名单外/损坏 baseline/已有 diff 防覆盖/只读/审计固定字段）。
- 验证命令与结果（Windows 开发机，实际执行）：
  - `go test ./internal/browser/core ./internal/browser/page -run 'TestVisual|TestCaptureLocator|TestCompareVisual' -count=1` → 通过；`go test ./internal/browser/core ./internal/browser/page ./internal/browser -count=1` → 通过；`go vet`/双架构构建通过
- 真机 CI 证据：首轮 run `50728137399` 中 ST86 已通过真机视觉回归（locator clip、baseline 审批、内部标记 1px 位移检出与二次审批后重新匹配）；E2E `TestM6E2EVisualRegressionAndFailureArchive` 首轮因测试用相对 baseline/diff 路径的预期路径断言错误失败（实际 Windows `C:\...\runneradmin\...` 主根位于 DownloadsDir，产品行为正确），已在修复提交 `13b66f1` 改为白名单内绝对路径；最终全绿 run `50729138433`（head `13b66f1`）见 SPEC-071/CI 评审。
