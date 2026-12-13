---
id: SPEC-019
title: 增加 Win7 浏览器冒烟验证入口
status: done
priority: P2
depends-on: [SPEC-015, SPEC-017]
source:
  - docs/browser-core-requirements.md#FR-0.6
  - docs/browser-core-decisions.md#ADR-006
owner: unassigned
---

# SPEC-019: 增加 Win7 浏览器冒烟验证入口

## 背景

`scripts/win7_validation.ps1` 现在只验产品 exe、selftest、bench，没有浏览器条目。由于开发侧无 Win7 环境（ADR-006），浏览器兼容只能在发布前由用户侧执行，因此脚本必须能独立跑一段浏览器冒烟并产出可归档结论。

## 范围

- 包含：
  - `scripts/win7_validation.ps1` 新增 `-BrowserSmoke` 开关
  - 冒烟内容：`chromium109\chrome.exe --version` 输出解析；以 headless 打开本地 fixture 页并截图；校验截图非空且尺寸 > 0
  - 报告新增字段 `browser_smoke: pass|fail|skip`，附版本号、截图路径、耗时
  - `docs/win7-validation.md` 增加"浏览器冒烟"章节：如何准备 fixture、如何判读、`-AllowNonWin7` 时的语义
- 不包含：跑完整 fixture 套件（那是 dev gate，在 CI/开发机跑）、真机自动化调度

## 验收标准

- [x] AC-1：不带 `-BrowserSmoke` 时行为与现在完全一致（报告字段不新增或为 `skip`）
- [x] AC-2：在 Win10/11 上 `-AllowNonWin7 -BrowserSmoke` 得到 `browser_smoke: pass` 且 `smoke_ok: true`
- [x] AC-3：Chromium 目录缺失时 `browser_smoke: fail`，报告写明缺失路径，且不使整份报告崩溃
- [x] AC-4：报告 JSON 通过现有 `ConvertTo-Json` 替代路径（脚本避开 cmdlet 的既有约束）生成，字段可被 `Get-Content | ConvertFrom-Json` 读取
- [x] AC-5：文档章节包含"无 Win7 环境时本开关只能证明脚本可用，不能替代 Win7 证据"的明确说明

## 技术说明

- 沿用脚本既有约束：不依赖 `Get-FileHash` / `ConvertTo-Json`（见 `docs/win7-validation.md` 准备章节）。
- 截图用 `--headless --screenshot=<path> --window-size=1280,800 <url>`，避免引入 CDP 依赖。
- fixture 页默认取 `testdata/browsersite/form.html` 经 `cmd/browsersite` 提供；连接失败/超时标 `skip` + 原因，站点已启动但页面非 200 标 `fail`。请求了 `-BrowserSmoke` 时 `skip` 不算通过（`smoke_ok`/`win7_verified` 均为 false）。
- `chrome.exe` 按产品顺序解析：`-Chromium` > `WIN7H_CHROMIUM109_DIR` > 产品 exe 同级 `chromium109\x64` > `dist\chromium109\x64` > `third_party\chromium109\runtime`。32 位 Win7 按 ADR-008 记 `skip` + 不适用说明，不提示运行 x86 fetch。

## 依赖与风险

- 依赖：SPEC-015（exe 与目录约定）、SPEC-017（可打开的 fixture 页）
- 风险：Chromium 109 的 `--screenshot` 参数在 headless 旧模式下行为差异；截图可能为空白但仍非零字节，需要尺寸校验兜底

## 验证方式

```powershell
go build -trimpath -o dist\selftest_run.exe .\cmd\selftest_run
# 另开窗口保持 fixture 站运行：go run ./cmd/browsersite
powershell -ExecutionPolicy Bypass -File scripts\win7_validation.ps1 -AllowNonWin7 -BrowserSmoke -OutDir .\win7val
# 检查报告
Get-Content .\win7val\win7-validation.json | Select-String -Pattern 'browser_smoke'
```

## 未决问题

- [x] 冒烟截图是否需要在报告里内联 base64（体积 vs 可追溯）— 已决定只存路径，报告记录 `browser_smoke_screenshot`。

## 实现记录

### 改动

| 文件 | 说明 |
| :--- | :--- |
| `scripts/win7_validation.ps1` | 新增 `-BrowserSmoke` 与 `-Chromium`。`chrome.exe` 按产品顺序解析：`-Chromium` > `WIN7H_CHROMIUM109_DIR` > `<产品 exe 目录>\chromium109\x64` > `dist\chromium109\x64` > `third_party\chromium109\runtime`；32 位按 ADR-008 记 `skip` + 不适用说明。版本用 `--headless --version` 输出优先，Windows GUI 程序无 stdout 时回退文件版本信息。fixture 连接失败/超时记 `skip`，站点已启动但页面非 200 记 `fail`。`--headless --screenshot=<OutDir>\browser-smoke.png --window-size=1280,800` 截图；直接解析 PNG IHDR 校验签名与宽高；30s 超时后 `taskkill /T`。报告新增 `browser_smoke`、`browser_smoke_requested`、`browser_smoke_version`、`browser_smoke_version_source`、`browser_smoke_screenshot`、`browser_smoke_elapsed_ms`、`browser_smoke_detail`；截图字段只在文件实际存在时写入，`-OutDir` 固化为绝对路径。请求了 `-BrowserSmoke` 时只有 `pass` 才满足 `smoke_ok`/`win7_verified`；未请求时 `skip` 不影响。成功路径也显式 `exit 0`。 |
| `docs/win7-validation.md` | 新增「浏览器冒烟（`-BrowserSmoke`）」章节：Chromium 解析顺序、fixture 准备、Win7/开发机命令、字段与判读、32 位限制、截图人工复核；更新覆盖范围、报告示例、判定口径与发版顺序。示例不再对真实 Win7 夹带 `-AllowNonWin7`。 |
| `.github/workflows/ci.yml` | `e2e-browser` job 新增「Win7 验证脚本浏览器冒烟（非 Win7，只验证脚本链路）」步骤：构建 selftest/browsersite、stage Chromium、启动 fixture 站、跑 `-AllowNonWin7 -BrowserSmoke`，断言 `browser_smoke=pass`、`smoke_ok=true`、`browser_smoke_version=109.*`、截图存在、脚本退出码 0；步骤加 `if: always()`，E2E 变红时仍能暴露脚本链路问题；失败产物增加 `dist/win7val/**`。不新增 job，不改既有 job 名。 |

### 验证

本机为 Windows 10 Pro 10.0.26300（AMD64），Chromium `109.0.5414.0`，`cmd/browsersite` 监听 `127.0.0.1:18080/18081`。

| 场景 | 命令/条件 | 结果 |
| :--- | :--- | :--- |
| AC-1 | 不带 `-BrowserSmoke`，stub selftest | `browser_smoke=skip`、`browser_smoke_requested=false`、`smoke_ok=true`、退出码 0；version/screenshot 为空，detail 为“未请求…”，不影响既有门禁 |
| AC-2（真实链路） | `-AllowNonWin7 -BrowserSmoke` + 真实 selftest + 运行中的 fixture | `browser_smoke=pass`，`version=109.0.5414.0`，`version_source=file_version`，`elapsed=624ms`，截图 PNG `1280x800`、29385 字节；`smoke_ok=false` 仅因本机 selftest 预置失败（见下） |
| AC-2（隔离 wiring） | 同上，`-Selftest` 换成只打印 `PASS=1 FAIL=0 SKIP=0 TOTAL=1` 的临时 stub | `browser_smoke=pass`、`smoke_ok=true`、退出码 0 |
| AC-3 | `-Repo <空目录> -BrowserSmoke`（Chromium 路径不存在） | `browser_smoke=fail`，detail 列出 `<空目录>\dist\chromium109\x64` 等所有尝试路径；JSON 完整、脚本未崩溃，退出码 1 |
| skip 分支（复审后） | 停掉 fixture 站后 `-BrowserSmoke` | `browser_smoke=skip`、`browser_smoke_requested=true`、`smoke_ok=false`、`win7_verified=false`、退出码 1；detail 写明连接失败；不生成截图 |
| 版本/无效截图 | 用临时 chrome.exe 打印 `Chromium 109.0.5414.0` 并写非 PNG 文件 | `version_source=headless_version`；`browser_smoke=fail`，detail 为「截图不是有效 PNG」；截图字段记录实际存在的文件；JSON 完整 |
| fixture 非 200（复审后） | 用静态服务器占用 18080，`/form.html` 返回 404 | `browser_smoke=fail`、detail 为「fixture 站点返回 HTTP 404」、`smoke_ok=false`、退出码 1 |
| 路径解析（复审后） | `-Repo <空目录> -Chromium <真实 chromium109\x64>`；只用 `WIN7H_CHROMIUM109_DIR`；产品 exe 同级 `<exe 目录>\chromium109\x64` | 三者均 `browser_smoke=pass`、`smoke_ok=true`；缺省时 detail 列出所有尝试路径 |
| 截图字段（复审后） | 假 chrome 写非 PNG / 空文件 / 不写文件 | 前两者记录截图路径（文件存在），不写文件时字段为空；`-OutDir` 为相对路径时报告记录绝对路径 |
| 32 位（复审后） | 模拟 `PROCESSOR_ARCHITECTURE=x86` + `-BrowserSmoke` | `browser_smoke=skip`、detail 为 ADR-008 不适用、`smoke_ok=false`、退出码 1；不尝试启动浏览器 |
| 进程内退出码（复审后） | `& .\scripts\win7_validation.ps1 ...`，pass 与 no-flag 两条 | 成功路径均 `$LASTEXITCODE=0`，不再继承 `taskkill` 等子进程的残留码 |
| AC-4 | 对 pass/fail/skip 三份报告执行 `Get-Content win7-validation.json -Raw \| ConvertFrom-Json` | 全部解析成功 |
| 静态检查 | `python scripts/check.py` | `forbidden 检查通过`；其余为非阻断的既有 review 项 |
| CI 本地校验 | PyYAML `safe_load(.github/workflows/ci.yml)` | YAML 可解析，jobs=`build,vet,meta,selftest,test,e2e-browser`；本机无 `actionlint`，未在 GitHub 上实际运行 |

补充证据：`-BrowserSmoke` 生成的截图经 PNG 头解析为 `1280x800`，大小 29385 字节；`browser-smoke.stderr.log` 含 `29385 bytes written to file ...`。截图像素抽样有 8 种颜色、23/640 个非白样本，确认不是纯白空图。

### 偏差与环境说明

- **版本读取方式**：票面写的是 `chrome.exe --version` 输出解析。Windows 上 `chrome.exe` 是 GUI 子系统程序，裸 `--version` 不打印且会拉起浏览器进程（实测挂起）；改用 `--headless --version`（立即退出，但 stdout 仍为空），再回退到 `[System.Diagnostics.FileVersionInfo]`。报告用 `browser_smoke_version_source` 区分来源。
- **退出码**：PowerShell 5.1 的 `Start-Process` 在「重定向 + `WaitForExit(timeout)`」组合下 `ExitCode` 为空（selftest 的 `-Wait` 路径不受影响）。截图链路改为以「进程在 30s 内退出 + 截图存在/非空/PNG 可解析」为准，失败时把 stderr 尾部写入 `browser_smoke_detail`。
- **AC-2 的真实 selftest 限制**：本机 selftest 为 `74 PASS / 2 FAIL / 1 SKIP`，失败项是 ST53（本地 DNS 把 `.invalid` 解析成功，报「TCP 通了但 HTTPS 失败」）与 ST64（本机主机名「卡门卡斯特」无法编码为 x509 IA5String），均为既有环境问题（见 `docs/summary/2026-12-09-2221-plugin-m1-handoff.md`），与本次改动无关。因此真实链路的 `smoke_ok` 被这两项拉低；用 stub 隔离 selftest 后 `smoke_ok=true`，证明新逻辑本身满足 AC-2。在 CI/ASCII 主机名的 Win10/11 上应可直接得到 `smoke_ok=true`，但本次未在 GitHub 实跑。
- **未在 Win7 实机运行**：本机无 Win7 环境；`-BrowserSmoke` 的 Win7 证据仍需 release gate 在用户侧执行并归档（ADR-006）。

### 复审修复（2026-12-14）

按代码复审结论收紧：

- **skip 门禁**：请求 `-BrowserSmoke` 后只有 `pass` 满足 `smoke_ok`/`win7_verified`；fixture 连接失败/超时才是 `skip`，站点已启动但页面非 200 归 `fail`；报告新增 `browser_smoke_requested`。32 位按 ADR-008 记 `skip` + 不适用说明，不再提示运行 x86 fetch。
- **Chromium 解析**：新增 `-Chromium`，并支持 `WIN7H_CHROMIUM109_DIR`、产品 exe 同级、`dist`、`third_party` 回退；失败 detail 列出所有尝试路径。
- **CI**：断言 `smoke_ok=true`、`browser_smoke_version=109.*`、截图存在、脚本退出码 0；步骤加 `if: always()`，E2E 变红时仍执行。
- **文档**：真实 Win7 示例移除 `-AllowNonWin7`，另列开发机示例；`browser_smoke_screenshot` 改为“实际生成才记录”；`-OutDir` 固化为绝对路径。
- **退出码**：末尾统一 `exit $exitCode`，成功路径不再继承 `taskkill` 等子进程的残留码。

复审验证（本机 Win10 26300 / PS 5.1 / Chromium 109.0.5414.0）：pass、no-flag、fixture-down、HTTP 404、missing-chromium、`-Chromium`、`WIN7H_CHROMIUM109_DIR`、非 PNG、空文件、未生成截图、30s 超时、32 位模拟均命中预期；相对 `-OutDir` 的报告记录绝对路径；所有报告均可 `ConvertFrom-Json`。`python scripts/check.py` 的 forbidden 检查通过，`ci.yml` 可被 PyYAML 解析。仍未在 GitHub Actions 实跑，也未在 Win7 真机执行。
