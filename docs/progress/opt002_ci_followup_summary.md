# OPT-002 CI 跟进摘要（可用于新对话续接）

## 任务范围

- 仓库：`C:\Users\zarak\Desktop\harness`
- PR：[zarakane1337-arch/WIN7Harness#8](https://github.com/zarakane1337-arch/WIN7Harness/pull/8)
- 当前分支：`opt-002-lifecycle`
- 目标：修复 Windows 386 CI 中的阻断问题，并重新验证完整 CI。

## 已完成并已推送的修改

### 1. Windows 386 finishing-hook 测试去除 PowerShell 依赖

提交：`83414d11bc0f0cece3fbb90f8e8423e9166952a8`

文件：`internal/agent/engine_lifecycle_test.go`

改动：

- Windows hook fixture 从 `powershell.exe` 改为 `cmd.exe` 可用的：
  `echo started > hook.started & ping -n 31 127.0.0.1 >nul`；
- 增加 `finishingHookCommand()`；
- 增加 `TestFinishingHookCommandWindowsDoesNotRequirePowerShell`。

本地 Windows 386 定向测试已通过：

```powershell
$env:GOARCH = '386'
$env:CGO_ENABLED = '0'
go test ./internal/agent `
  -run '^Test(StopCancelsFinishingHookWithoutReclassifyingTurn|FinishingHookCommandWindowsDoesNotRequirePowerShell)$' `
  -count=1 -timeout 15m -v
```

### 2. 修复 selftest ST57

提交：`1b6c24d1c9d89d3bf42cd5a94727b378a06cf1c6`

文件：`internal/selftest/cases_v127.go`

根因：PR 合并到更新后的 `main` 后，`remote.Server` 的 `SetSubmit` callback 模式改为“直接交付、不再写入 pull queue”。ST57 仍然要求 `srv.Pending() >= 1`，所以 CI 报：

```text
队列未记录指令
Pending=0
```

修复：ST57 以 `SetSubmit` callback 是否收到并交付指令为验收依据，不再错误地要求 callback 模式保留 pull queue 项；pull queue 行为由 remote 包测试负责。

## CI 运行结果

### CI run 23（提交 `83414d1`）

[CI run 23](https://github.com/zarakane1337-arch/WIN7Harness/actions/runs/51872139900)

- Windows 全量测试前的 selftest 曾因 ST57 失败；
- Windows 386 步骤因此被跳过；
- 随后重跑 Windows job，ST57 仍失败。

### CI run 24（提交 `1b6c24d`）

[CI run 24](https://github.com/zarakane1337-arch/WIN7Harness/actions/runs/51875428026)

关键结果：

- `selftest (windows)`：**success**；日志显示 `[通过] ST57 手机指挥台鉴权`；
- `单测（Windows 全量）`：**success**；
- `bench fixture 校验`：**success**；
- `bench 基线结构与任务集`：**success**；
- Windows 386 定向步骤已实际执行，不再被 ST57 阻断；
- `internal/core`、`internal/tools`、`internal/agent`、`internal/webchat`、`internal/selftest`：均通过；
- Windows 386 步骤最终因另一个 UIA 测试失败：

```text
--- FAIL: TestUiaGetPropertyStringClearsVariant
    uia_test.go:72: uiaGetPropertyString = "", false
FAIL win7harness/internal/win32
```

失败 job：[test (windows-2022)](https://github.com/zarakane1337-arch/WIN7Harness/actions/runs/51875428026/job/160382146582)

因此，ST57 已经确认修复；当前 CI 的下一阻断点是 `internal/win32` 的 `TestUiaGetPropertyStringClearsVariant`。

## UIA 失败当前分析

### 失败测试来源

`internal/win32/uia_test.go` 是更新后的 `main` 合并进 PR 时引入的测试文件，测试通过伪造 vtable 和 `syscall.NewCallback` 模拟 `IUIAutomationElement::GetCurrentPropertyValue`：

- callback 接收 `propID=30045`；
- callback 分配 BSTR `hello-uia`；
- callback 将 `uiaVariant.VT=VT_BSTR`、`Val=BSTR` 写入输出指针；
- `uiaGetPropertyString` 应返回 `("hello-uia", true)`。

### 已做的本地 386 复现

曾创建临时 repro 测试（现已删除，没有留下临时文件），在本地 Windows 386 下复现同样结果：

```text
uiaGetPropertyString = "", false
```

调试观察：

- callback 确实执行；
- `propID` 正确；
- callback 内看到 `VT=8` 和有效 BSTR 指针；
- 但 `comCall` 返回后，调用方的 `uiaVariant` 仍为零值（`VT=0`, `Val=0`）。

这表明问题高度疑似是 **Windows 386 下 `syscall.SyscallN` 调用伪造 Go callback/vtable 时的 ABI/输出指针模拟限制**，而不是 ST57 类似的业务逻辑错误。当前还没有足够证据证明真实的原生 UI Automation COM 调用失败。

曾尝试把 `uiaGetPropertyString` 的局部 `uiaVariant` 改成堆分配 `new(uiaVariant)`，但本地 386 repro 仍然失败；该实验修改已经恢复，未提交、未推送。

### 当前未完成

- 尚未提交任何 UIA 修复；
- 尚未修改 `internal/win32/uia_test.go`（该文件来自合并后的 `main`，当前工作分支文件树中不存在）；
- 尚未重新运行 CI 25；
- 需要决定下一步是：
  1. 修改测试，使 386 不使用无法验证输出参数的伪造 Go callback，并改为测试可验证的纯 Go 变体处理；或
  2. 为 386 的 COM 调用增加架构专用调用路径，验证 `comCall` 是否需要避开 `SyscallN`；
  3. 不能简单把 UIA 逻辑改成吞掉失败，也不能把测试直接标记为通过而不说明未验证的 native COM 行为。

## 当前工作树注意事项

当前分支已推送到：

```text
opt-002-lifecycle...origin/opt-002-lifecycle
```

工作区还存在用户/其他任务已有的未提交修改，包含但不限于：

- `internal/agent/compact.go`
- `internal/agent/engine.go`
- `internal/agent/engine_model_turn.go`
- `internal/agent/goal_engine.go`
- `internal/agent/loop_state.go`
- `internal/llm/*`
- `internal/session/*`
- `internal/tools/bgtask.go`
- `internal/webchat/web/app.js`
- 多个未跟踪的 `docs/performance/opt-*`、测试和脚本文件

不要使用整仓 `git restore`、`git reset --hard` 或 `git clean`。后续提交只能显式暂存 UIA 相关目标文件，继续保留这些已有改动。

## 下一对话建议入口

1. 先检查 `git diff -- internal/win32/uia.go`，确认没有实验改动；
2. 从合并 ref `d2d29f04296f0b7905285ccb918bcd7723bde950` 读取 `internal/win32/uia_test.go` 和 `uia.go`，保持与 CI 合并结果一致；
3. 设计并本地运行 Windows 386 的 UIA 定向测试；
4. 只提交 UIA 修复文件；
5. 推送后重新运行完整 CI，并重点确认 Windows 386 步骤。
