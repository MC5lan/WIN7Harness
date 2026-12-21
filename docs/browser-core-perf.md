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

---

## 5. 稳定性与 1080p/60s 录屏补跑（2026-12-21，CI run `50756251492`）

### 5.1 环境与入口

- **环境**：GitHub Actions `e2e (chromium109, windows)`（Windows runner，08:06:07Z–08:42:08Z）；Chromium `109.0.5414.0`（revision `1070054`，`third_party/chromium109/runtime/1070054/x64/chrome.exe`）；Go `1.20.14`；预装 MinGW `C:\mingw64\bin\gcc.exe`，`CC=gcc`、`CGO_ENABLED=1`、`W7H_REQUIRE_BROWSER=1`。run `50756251492`（run_number 453，head `ca8e803`）8/8 job `success`，同轮既有 E2E 仍为 `E2E 通过：179 个用例，0 skip`、staged selftest `PASS=88 FAIL=0 SKIP=1 TOTAL=89`。
- **入口**：`.github/workflows/ci.yml` 的 `e2e-browser` job 新增条件步骤“稳定性与 1080p/60s 录屏基线”，仅当 push 提交信息包含 `[stability]` 时运行（本次提交 `ca8e803`）；日志写入 `dist/stability/stability.log` 并上传 artifact `stability-report`。
- **20 轮口径**：`go test -race <pkg> -run <regex> -count=20 -timeout <T> -v`；步骤逐项校验退出码 0、`--- SKIP:`/`--- FAIL:` 为 0、代表探针 `--- PASS: <probe> (` 出现 20 次，脚本随后校验 “全部通过” 标记。
- **1080p/60s 口径**：`TestM6LongScreencast1080p60s`（`W7H_LONG_SCREENCAST=1` 门控）在 `1920×1080`、DPR=1 视口打开 `testdata/browsersite/screencast.html`，保持 rAF 动画 60s 后 `StopScreencast` + `ExportScreencast`；分别测默认上限（`MaxFrames=300`/`MaxBytes=64MiB`）与最大上限（`2000`/`256MiB`）。`bytes` 为 recorder 摘要字节数，`zip_bytes` 为落盘 zip 实际大小，`heap_alloc_delta` 为 `runtime.MemStats.HeapAlloc` 观察差值（仅 Go 堆中帧数据，不代表 Chromium 进程 RSS）。

### 5.2 1080p/60s 录屏基线

| 模式 | 捕获帧 | 丢弃帧 | 捕获 FPS（摘要） | 60s 提供帧率（帧+丢弃/时长） | 帧总字节 | 平均帧字节 | 导出 zip | Go HeapAlloc 差值 | 时长 |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 默认上限（300 帧/64MiB） | 300 | 3298 | 5.00 | ≈59.96 fps | 13,613,643 B（12.98 MiB） | 45,378.8 B（44.3 KiB） | 13,670,050 B（13.04 MiB） | +14,840,288 B（14.15 MiB） | 60,009.8 ms |
| 最大上限（2000 帧/256MiB） | 2000 | 1598 | 33.33 | ≈59.96 fps | 90,785,125 B（86.58 MiB） | 45,392.6 B（44.3 KiB） | 91,142,839 B（86.92 MiB） | +70,456,480 B（67.19 MiB） | 60,004.3 ms |

- **解读**：`screencast.html` 在 1080p 下仍以约 60 fps 触发画面更新（`frames+dropped ≈ 3598/60s`）；受有界队列与上限影响，默认配置 60s 实际只保留 300 帧（等效 5 fps，丢弃 3298 帧），导出 zip ≈ 13.04 MiB、Go 堆中帧数据 ≈ 14.15 MiB；调至最大上限后保留 2000 帧（等效 33.33 fps，丢弃 1598 帧），zip ≈ 86.92 MiB、Go 堆帧数据 ≈ 67.19 MiB。即默认上限能保证 1080p/60s 内存与磁盘有界（约 14 MiB Go 堆 / 13 MiB zip），但帧率仅约 5 fps；若需要 60s/更高帧率需提高 `MaxFrames`/`MaxBytes` 并接受约 87 MiB+ 磁盘与相应内存，或增大 `EveryNthFrame` 降低采样率。
- **边界**：以上是**合成 fixture**（大面积纯色背景 + 单个移动色块）在 GitHub Actions Windows runner 上的观察值；真实页面纹理/文字/视频会增加单帧 PNG 体积与 encode 开销，磁盘占用随画面复杂度上升；未测 Chromium 进程总 RSS 与 4GB Win7 内存；WebM 外部 ffmpeg 编码耗时/体积未在本轮测量。

### 5.3 20 轮 `-race` 稳定性结果（真实 Chromium 109.0.5414.0）

| 套件 | 命令（`go test -race ... -count=20`） | 探针测试 | 探针 PASS 次数 | 结果 | 耗时 |
| :--- | :--- | :--- | ---: | :--- | ---: |
| M4 | `./internal/browser -run '^TestM4'` | `TestM4E2EHARPipeline` | 20/20 | 0 skip / 0 fail / 无 race | 634,298 ms（10m34s） |
| M5 | `./internal/browser -run '^TestM5'` | `TestM5E2EStorageStateReuse` | 20/20 | 0 skip / 0 fail / 无 race | 189,160 ms（3m09s） |
| M6 | `./internal/browser -run '^TestM6E2E'` | `TestM6E2ETraceAndViewer` | 20/20 | 0 skip / 0 fail / 无 race | 230,419 ms（3m50s） |
| M7 | `./internal/browser -run '^TestM7'` | `TestM7E2E20ScenariosSerialAndParallel` | 20/20 | 0 skip / 0 fail / 无 race | 755,143 ms（12m35s） |
| M7CLI | `./cmd/browser_run -run '^TestM7CLI'` | `TestM7CLIEndToEnd` | 20/20 | 0 skip / 0 fail / 无 race | 76,460 ms（1m16s） |
| M7Tools | `./internal/tools -run '^TestBrowserM7E2E$'` | `TestBrowserM7E2E` | 20/20 | 0 skip / 0 fail / 无 race | 144,329 ms（2m24s） |

- 合计 `-race -count=20` 实测墙钟 2,029,809 ms（约 33m50s），加上两档 60s 录屏与 gcc/环境校验，稳定性步骤总耗时 36m01s；全程无 race 报告、无失败、无 skip，六个探针各 20 次 PASS。
- 仍**不**等于 NFR-2 的 30-fixture × 20 轮 flake 基线在 Win7 上复验；`TestFixtures` 的 20 轮开发机基线仍是 §3 的 2026-12-15 记录（0% flake）；本轮证明 M4–M7 真机 E2E 在固定 Chromium 109 + `-race` 下连续 20 轮稳定。

### 5.4 仍未验证

- Win7 SP1 x64/x86 真机（`deferred: release gate`，SPEC-019/ADR-006）：本轮环境为 GitHub Actions `windows-2022` runner，不是 Win7，不声称 Win7 4GB 内存目标达标。
- 1080p/60s 指标基于合成 fixture 与 Go 堆观察值，未采集 Chromium 进程 RSS/峰值系统内存，也未测高纹理/视频页面的最坏磁盘占用。
- 60 fps 全量捕获（默认上限仅保留 5 fps）与 WebM 外部 ffmpeg 编码性能未作为通过门禁。
