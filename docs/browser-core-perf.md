# 浏览器核心性能与稳定性基线（SPEC-028）

- 采集日期：2026-12-15
- 范围：SPEC-028 AC-2（20 轮 flake 统计）与 AC-3（click/fill P50/P95/P99）
- 结论：**开发机基线上 P95 < 150ms、flake 0%；Win7 真机待验证（未采集、不伪造）**

## 1. 环境与口径

### 1.1 开发机硬件与运行时

| 项 | 实测值 |
| :--- | :--- |
| 机型 | ASUSTeK COMPUTER INC. TX Gaming FA608PM_FA608PM |
| CPU | AMD Ryzen 9 8940HX with Radeon Graphics（16 核 / 32 逻辑处理器，CIM `MaxClockSpeed=2401MHz`） |
| 内存 | 31.2 GB |
| 操作系统 | Microsoft Windows 11 专业版，10.0.26300，Build 26300（64 位） |
| Go | go1.20.14 windows/amd64，`NumCPU=32`，`GOMAXPROCS=32` |
| 浏览器 | HeadlessChrome/109.0.5414.0（x64，revision `1070054`，运行时 SHA256 与 `scripts/fetch_chromium109.ps1` 固定值一致） |
| 传输层 | SPEC-034 新传输层：`internal/browser/cdp` browser 级单 WebSocket + flatten `sessionId` 路由，经 `Manager.CoreEngine` 进入 page 引擎；不是 M1 的 page 级直连 |

### 1.2 性能统计口径

- 夹具：本地 `testdata/browsersite/form.html`（`httptest`，仅 loopback）。
- 动作：`click #login-btn` 与 `fill #name` 交替执行；每次均经过 `Locator` 的 actionability 检查（含约 50ms 的稳定采样），**不含显式 `wait`**，采样期间不重新导航。
- 预热：导航完成后，click 与 fill 各自先执行并丢弃前 **5** 次；随后各采集 **210** 个有效样本（≥200）。
- 分位数：nearest-rank 法，取升序第 `ceil(p/100 × n)` 个样本（P50/P95/P99）。
- 门禁：click 与 fill 的 P95 均须 `< 150ms`；`TestPerf` 同时断言点击事件数与最终输入值，防止空测。
- 复跑：`go test ./internal/browser/page -run TestPerf -count=1 -v`（`internal/browser/page/perf_test.go`）。

## 2. 性能基线（AC-3）

`go test ./internal/browser/page -run TestPerf -count=1 -v`（`W7H_REQUIRE_BROWSER=1`）实测耗时 28.85s，结果如下：

| 动作 | 有效样本数 | P50 | P95 | P99 | 最小 | 最大 | P95 < 150ms |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | :--- |
| click（`#login-btn`） | 210 | 63.30ms | **68.30ms** | 76.36ms | 59.86ms | 76.81ms | 通过 |
| fill（`#name`） | 210 | 62.27ms | **73.73ms** | 75.28ms | 57.90ms | 75.72ms | 通过 |

说明：两个动作的耗时主体是 actionability 的稳定采样等待（约 50ms）与 CDP 往返；P95 距 150ms 门禁仍有充足余量。该结果只代表上表开发机与固定 Chromium 109 运行时，不代表其它机器。

## 3. Flake 统计（AC-2）

执行命令（每轮独立 `-count=1`，串行，未并行化）：

```powershell
$env:W7H_REQUIRE_BROWSER = "1"
for ($i = 1; $i -le 20; $i++) {
    go test ./internal/browser/page -run TestFixtures -count=1 -timeout 5m
}
```

| 统计项 | 结果 |
| :--- | ---: |
| 执行轮数 | 20 |
| 失败轮数 | **0** |
| 每轮场景数 | 30 |
| 场景执行总数 | 600 |
| 失败场景数 | 0 |
| flake 率 | **0%**（0 / 20 轮） |
| 单轮耗时 | 最小 15.78s，最大 16.92s，平均 16.21s |
| 20 轮总耗时 | 324.27s |

<details>
<summary>逐轮耗时明细</summary>

| 轮次 | 退出码 | 耗时 | 轮次 | 退出码 | 耗时 |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 0 | 16.30s | 11 | 0 | 16.33s |
| 2 | 0 | 15.78s | 12 | 0 | 16.15s |
| 3 | 0 | 16.62s | 13 | 0 | 15.85s |
| 4 | 0 | 16.09s | 14 | 0 | 15.83s |
| 5 | 0 | 16.05s | 15 | 0 | 16.30s |
| 6 | 0 | 16.09s | 16 | 0 | 16.37s |
| 7 | 0 | 16.04s | 17 | 0 | 16.61s |
| 8 | 0 | 16.32s | 18 | 0 | 16.04s |
| 9 | 0 | 16.34s | 19 | 0 | 16.92s |
| 10 | 0 | 16.08s | 20 | 0 | 16.16s |

</details>

## 4. Win7 状态（待验证）

| 环境 | P95 | flake | 状态 |
| :--- | :--- | :--- | :--- |
| 当前开发机（Win11 x64 + Chromium 109） | click 68.30ms / fill 73.73ms | 0%（20/20 轮通过） | 已实测 |
| Win7 SP1 4GB 真机/x86/x64 | — | — | **待验证，未采集**；归 release gate（SPEC-019），本文不伪造 Win7 数据 |
