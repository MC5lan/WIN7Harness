---
id: SPEC-073
title: M7 场景格式与解析：最小 YAML/JSON、严格校验、变量与标签/分片
status: done
priority: P1
depends-on: [SPEC-072]
source:
  - docs/browser-core-m7-plan.md
  - docs/browser-core-requirements.md#FR-7.1
  - docs/browser-playwright-core-construction.md#M7-01
  - docs/browser-playwright-core-construction.md#M7-03
owner: unassigned
---

# SPEC-073: M7 场景格式与解析：最小 YAML/JSON、严格校验、变量与标签/分片

## 背景

FR-7.1/M7-01 要求 YAML/JSON 场景格式覆盖 goto/locator/action/expect/wait/upload/download/pdf/mock/storage，M7-03 要求变量、fixture、setup/teardown、标签/分片。仓库无可用第三方 YAML 依赖且要求离线可构建，因此在 `internal/runner` 实现最小 YAML 子集解析器与 JSON 解析，并产出严格校验后的 `Scenario` 模型。

## 范围

- 包含：
  - `internal/runner/yaml.go`：最小 YAML 子集解析（块映射/序列、`- key: value`、行内 `[]`/`{}`、普通/单双引号标量、布尔/整数/浮点/null、注释、`|`/`>` 块标量）；拒绝制表符缩进、锚点/别名/标签/多文档；语法错误带行号。
  - `internal/runner/scenario.go`：`Scenario`、`Step`、`ContextSpec`、`Parse/Load/LoadFile/Validate`；YAML/JSON 自动识别（首个非空白字符 `{`/`[` 走 JSON；顶层必须对象）；严格未知字段拒绝；步骤类型与字段组合校验（goto/action/wait/wait_ms/expect/upload/download/pdf/mock/mock_clear/storage/expect_storage 互斥规则；`soft` 仅断言步骤；必需 locator/value/attribute/path/files 等）。
  - `internal/runner/vars.go`：变量合并（fixture < vars < Options.Vars，内建 `scenario.dir`/`scenario.name`/`report.dir`）、`${name}` 递归展开（深度上限/循环/未定义报 `invalid_scenario`，不回显值）。
  - `internal/runner/filter.go`：标签包含/排除、`ShardIndex/ShardTotal`（1 基、按输入稳定顺序）。
  - 测试：`yaml_test.go`、`scenario_test.go`、`vars_test.go`、`filter_test.go`，覆盖正反例与错误行号。
- 不包含：
  - 场景执行、断言求值、报告/CLI（SPEC-074/075）。

## 验收标准

- [x] AC-1：YAML 子集与 JSON 能解析完整 20 场景文件；映射/序列/嵌套/引号/转义/注释/行内集合/块标量/布尔数值 null 均有测试；非法 YAML/JSON、未知字段、重复键、非法步骤组合返回 `invalid_scenario`。
- [x] AC-2：ContextSpec 覆盖 viewport/locale/timezone/user_agent/accept_language/platform/color_scheme/reduced_motion/permissions/geolocation/cpu_throttling_rate/storage_state（路径相对场景目录或内联对象），校验复用 core 规则或给出 `invalid_scenario`。
- [x] AC-3：变量优先级、内建变量、递归展开、未定义/循环/深度超限错误正确，错误文本不泄漏变量值。
- [x] AC-4：标签过滤与分片稳定可测；`--shard 1/3`…`3/3` 覆盖全部场景且互不重叠。
- [x] AC-5：`gofmt` 干净，`go test ./internal/runner -count=1` 通过；386 构建通过。

## 技术说明

- 场景模型 `Scenario` 保留 `SourcePath`/`BaseDir` 供变量与 storage_state 文件解析；`Step` 解析时保留原始行号用于错误报告。
- 支持简写：`goto: "url"`；`wait: 100`（sleep 毫秒）；`action: click` + `locator`；`expect: visible` + `locator`；`mock: {pattern, ...}`；`mock_clear: true`；`storage: {...}`；`expect_storage: {local, session, absent_local, absent_session}`。
- 断言字段：`expect`（类型）、`locator`（url 之外必填）、`nth`（可选）、`value`（期望文本）、`attribute`（attribute 断言名）、`count`（count 断言期望整数）、`match`（exact/contains/regex，默认 exact）、`timeout_ms`、`soft`。
- 步骤动作字段：`action`、`locator`、`value`/`text`、`option`/`select_by`、`key`、`direction`、`amount`、`state`、`force`、`button`、`click_count`、`files`/`file`、`file_name`/`size`/`directory`、`path`（PDF/视觉? PDF 仅）与 PDF 选项、mock 选项；未知键拒绝。

## 验证方式

```powershell
go test ./internal/runner -run 'TestYAML|TestScenario|TestVars|TestFilter' -count=1
```

## 实现记录

- 日期：2026-12-21；状态：**done**
- 代码改动：`internal/runner/yaml.go`（最小 YAML 子集解析器：块映射/序列、行内集合、引号/普通标量、注释、块标量、行号错误与拒绝锚点/别名/标签/多文档/制表符）、`internal/runner/scenario.go`（Scenario/Step/ContextSpec/MockSpec/Storage 类型、YAML/JSON 严格解码与字段校验、`Load/LoadFile/Parse`）、`internal/runner/validate.go`（步骤互斥/动作/断言/上下文/PDF/soft/frame 校验）、`internal/runner/vars.go`（fixture<vars<Options.Vars、内建变量、`${name}` 递归展开/循环深度检测/`$${` 转义）、`internal/runner/filter.go`（标签 include/exclude、1 基 shard 稳定过滤）。
- 测试：`internal/runner/scenario_test.go`（YAML/JSON/负例/变量/过滤）、`testdata_test.go`（20 场景全加载 + 全步骤/断言覆盖检查）在 CI 两个 test job 通过。
