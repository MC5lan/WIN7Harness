---
id: SPEC-046
title: 支持全页/元素截图并校验 DPR 尺寸
status: draft
priority: P1
depends-on: [SPEC-042]
source:
  - docs/browser-core-requirements.md#FR-3.3
  - docs/browser-core-requirements.md#NFR-8
  - docs/browser-core-implementation-path.md
  - docs/browser-playwright-core-construction.md
owner: unassigned
---

# SPEC-046: 支持全页/元素截图并校验 DPR 尺寸

## 背景

现有 `Page.Screenshot` 只处理格式与质量，仍固定截当前视口，`FullPage`、`Clip` 和缩放语义尚未落实。M3 需要支持全页、元素区域、PNG/JPEG、质量与 scale，并验证设备像素比下的实际图像尺寸，同时保留 `SPEC-027` 失败截图行为。

## 范围

- 包含：
  - 在现有 `ScreenshotOptions`/`Clip` 契约上补齐参数校验与实现；实现放 `internal/browser/page/screenshot.go`，不改变既有 `Screenshot(ctx, opt) ([]byte, error)` 签名。
  - 全页截图覆盖完整滚动区域；元素区域通过元素边界构造 clip 截图。
  - PNG/JPEG 格式、JPEG 质量、scale 的参数校验与 `Page.captureScreenshot` 透传。
  - 截图结果可写入白名单目录并生成统一产物记录（绝对路径、字节数、SHA256）。
  - 图像宽高校验覆盖 viewport、全页 `scrollHeight × DPR`、clip 尺寸与 scale。
  - 截图写盘复用路径白名单、只读策略与审计；用户截图不参与失败产物自动清理。
- 不包含：
  - 图像差异比较、baseline、审批或视觉回归（属于 M6）。
  - 视频/录屏（属于 M6）。
  - 操作系统级窗口截图或跨窗口拼接。
  - 新面向模型的工具及 M5 设备仿真 API；测试可临时通过 CDP 设置 DPR，但不把该测试夹具当作 M5 产品能力。
  - 改变失败产物默认当前视口 PNG 的脱敏与回退行为。

## 验收标准

- [ ] AC-1：`Format=png/jpeg` 输出对应真实文件签名；JPEG `Quality` 被校验并透传，PNG 不传无效质量参数；非法格式、质量或非正/非有限 scale 在调用 CDP 前返回结构化错误。
- [ ] AC-2：全页截图在 Chromium 109 上覆盖完整滚动内容；固定 fixture 的像素高度等于 `scrollHeight × DPR`，且能从输出 PNG/JPEG 头部读到一致宽高。
- [ ] AC-3：按元素边界构造 clip 后，输出图像只包含该区域，宽高与元素边界及 scale 的乘积一致，不被 roll 包装转换为无像素。
- [ ] AC-4：scale 同时适用于全页与 clip 路径，并在 fake 协议测试和真实 Chromium E2E 中断言 `Page.captureScreenshot` 的 clip/captureBeyondViewport 等参数。
- [ ] AC-5：截图落盘只允许白名单目录；成功产物记录的绝对路径、实际字节数和 SHA256 与磁盘文件一致；只读模式或越界目标不产生文件。
- [ ] AC-6：截图写盘产生结构化审计（动作、耗时、错误码、target/page/frame）；用户截图不受失败产物保留策略清理。
- [ ] AC-7：默认当前视口失败截图在未声明 M3 增强能力的引擎上仍按 `SPEC-027` 可用；M3 全页/缩放等新能力未声明时 fail closed。`SPEC-027` 回归、`-race` 单测与 amd64/386 构建通过。

## 技术说明

- 当前 `ScreenshotOptions` 已含 `FullPage/Format/Quality/Clip`，`Clip` 含 `X/Y/Width/Height/Scale`；只允许新增字段或扩展方法，不能改变既有签名。若全页也需要独立 scale 字段，以新增字段表达并保持旧调用兼容。
- 真实尺寸测试可在测试辅助中设置固定 viewport 与 DPR（1、2），fixture 高度取可整除值，避免 subpixel 取整歧义；不要伪造或放宽需求。
- `SPEC-042` 统一产物保存用于显式落盘；`Page.Screenshot` 的 bytes 返回语义继续保留给现有失败产物和调用方。
- 能力声明只限制 M3 增强选项，不能一刀切关闭 WebView2 上依赖现有默认截图的失败产物路径。

## 依赖与风险

- 依赖：`SPEC-042` 的产物记录、路径白名单、只读策略与审计契约。
- 风险：页面存在滚动条、DPR 为小数或元素坐标为小数时图像会取整；验收 fixture 使用稳定整数尺寸，生产实现记录并按约定取整。
- 风险：全页截图的 `captureBeyondViewport` 与动画/固定定位元素可能产生差异，测试应禁用动画并验证尺寸与内容区域，不依赖脆弱像素哈希。
- 风险：JPEG 输出并不会按 PNG 失败签名解析；尺寸校验辅助需同时支持两种格式。

## 验证方式

```powershell
go test ./internal/browser/page ./internal/browser/core -run 'TestScreenshot' -race -count=1
go test ./internal/browser -run 'TestM3E2EScreenshot' -count=1 -v
go test ./internal/browser/page -run 'TestFailureArtifacts' -count=1
go build ./...
$env:GOARCH="386"; go build ./...; Remove-Item Env:GOARCH
```

fixture 提供高于视口、可确定元素边界与固定背景/文字区域的页面；解析 PNG/JPEG 头部比较宽高，并独立读取落盘文件比对大小和 SHA256。

## 未决问题

- 无阻断问题。用户请求截图已确认不参与失败产物自动清理；M5 仿真和 M6 视觉回归不进入本票。