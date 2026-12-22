# 发布流程

## 0. 发布节奏

- **常规 minor：每两周一个窗口**（周五构建、周末 Win7 真机/VM 验证、周一发布）。
- 窗口内只接受：回归修复、安全修复、文档/构建修复；新功能进入下一个窗口，避免零散提交把发布面越滚越大。
- 安全漏洞、严重崩溃、更新链路故障走 **hotfix**，不受两周窗口限制；hotfix 仍需 `go test ./...` + `-selftest` + Win7 UI 探针。
- 每个版本必须保留：`CHANGELOG.md`、`docs/win7-validation-<date>.md`、`SHA256SUMS.txt`；不覆盖历史验证证据。

标签推送后由 GitHub Actions 自动构建并发布。发布链路的产物：

- `WIN7Harness-v<ver>-amd64-Setup.exe`：64 位安装包（只带 amd64 exe + x64 WebView2）
- `WIN7Harness-v<ver>-386-Setup.exe`：32 位安装包（只带 386 exe + x86 WebView2）
- `WIN7Harness-v<ver>-amd64-win7.zip`：64 位便携包（amd64 exe + x64 WebView2 + 说明文件）
- `WIN7Harness-v<ver>-386-win7.zip`：32 位便携包（386 exe + x86 WebView2 + 说明文件）
- `WIN7Harness-Downloader.exe`：约 5 MB 小分发包（386 构建，x64 走 WOW64）；自动识别系统架构，从多线镜像站下载对应 Setup 并校验注入的 SHA-256，失败回退 GitHub 直连，界面与主程序同风格
- `latest.json`：自更新清单（Ed25519 签名）
- `SHA256SUMS.txt`：所有产物的 SHA256

两个安装包共用同一个 `AppId`，所以 32/64 位之间不会被 Windows 当成两个不同软件；
用户只需按系统位数下载其中一个，避免以前单包同时塞入两套 WebView2。发布链路
不再生成同时包含双架构的合并 ZIP，每个 ZIP 也只带对应架构的 exe 和 WebView2。

## 1. 改版本号

只改一处：`internal/core/config.go` 的

```go
const Version = "1.40.0"
```

`build.sh`、Release workflow 与 `-version` 输出都从这一行提取。不要改成
`const Version  = ...` 或分组 const，`sed` 规则会失效。

同时更新 `CHANGELOG.md` 的对应版本条目。

## 2. 本地自检

```bash
GO=/path/to/go1.20.14/bin/go ./build.sh
./dist/WIN7Harness-amd64.exe -selftest --offline
go test ./... -count=1
```

有 Windows 环境时再跑一遍：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\installer_regression.ps1
```

### bench 基线

bench 是真实模型端到端门（22 个 Go fixture）。公开 CI 没有凭据时只跑
`-check-baseline`，校验基线结构与任务集；它会提示版本漂移，但不会把 warning 当成失败：

```powershell
go run ./cmd/bench -check-baseline -baseline docs/bench-baseline-v1.0.0-win7.json
```

发布前若配置了 `BENCH_BASE_URL` / `BENCH_API_KEY`，应重跑并刷新基线：

```powershell
$env:BENCH_BASE_URL = "https://your-endpoint/v1"
$env:BENCH_API_KEY  = "..."   # 只放环境变量，不要写进命令行或仓库
go run ./cmd/bench `
  -model deepseek-flash `
  -baseline docs/bench-baseline-v1.0.0-win7.json `
  -gate -out bench-out `
  -write-baseline docs/bench-baseline-v<新版本>-win7.json
```

刷新后同步三处引用，再用 `-strict-baseline` 确认版本已对齐：

- `.github/workflows/bench.yml` 的 `-baseline`
- `.github/workflows/ci.yml` 的 `-baseline`
- `internal/bench/compare_test.go` 的基线路径列表

没有模型凭据时，验证文档必须明确写“bench 未在 v<新版本> 重跑”，不能拿旧基线冒充
新版本成绩。

### 插件相关改动

插件功能改动至少额外跑：

```powershell
go test ./pkg/plugin ./internal/webchat -count=1
```

Win7 发布前还应在完整包上跑双架构自检、UI 探针和插件生命周期/离线用例，并归档到
`docs/win7-plugin-validation-<date>.md`；模板和 AC 对照见 `docs/specs/SPEC-014-win7-validation.md`。

插件源码、官方签名索引（`registry/index.json` / `index.sig.json`）、信任根与发布工具已迁至独立官方插件仓库
`zarakane1337-arch/WIN7Harness-Official-Plugins`，索引重建/签名/校验在那里进行，不再属于本仓库发布流程。

如果本次改动涉及官方索引密钥轮换，必须同步更新本仓库 `pkg/plugin/index.go` 的 `OfficialIndexPubkey`（以及必要的
`DefaultIndexURL`）；`go test ./pkg/plugin -run TestOfficial` 会兜底校验内置公钥为合法 32 字节 Ed25519 公钥、
默认索引地址指向官方插件仓库。

## 3. 打 tag

```bash
git tag v1.40.0
git push origin v1.40.0
```

tag 必须与 `const Version` 完全一致，否则 workflow 第一步就会失败。

## 4. 等待 workflow

`.github/workflows/release.yml` 会：

1. 校验 tag 与源码版本
2. 跑 `cmd/depguard`
3. 在 Windows runner 上安装 `rsrc` 与 Inno Setup 6.7.x
4. 用 `build-release.ps1 -WebView2 -WebView2Slim` 编译双架构 exe + 两个分架构安装包，并在安装包生成后构建小分发包 `WIN7Harness-Downloader.exe`（自动识别架构 + 镜像站下载 + SHA-256 校验），通过 `UPDATE_PUBKEY` 注入验签公钥；`stage_webview2.ps1 -Slim` 默认走 `conservative` 档（仅保留 `en-US`/`zh-CN`，去掉 Widevine/PDF），`full` 档须先通过 Win7 SP1 真机回归后才能切换
5. 用 `UPDATE_PRIVATE_KEY` 生成并签名 `latest.json`
6. 分别打包两个分架构 zip，生成 `SHA256SUMS.txt`
7. 上传两个 zip / 两个 Setup / `WIN7Harness-Downloader.exe` / `latest.json` / `SHA256SUMS.txt` 到 Release

安装器回归可分别指定安装包：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\installer_regression.ps1 -Arch amd64
powershell -ExecutionPolicy Bypass -File scripts\installer_regression.ps1 -Arch 386
```

`latest.json` 默认带 180 天有效期 `not_after`、按版本号生成的 `sequence`，并同时签
v1 `signature` 与 v2 `signature_v2`。正式构建（注入公钥）的 v2.1+ 客户端把
`signature_v2` 当作必需项，v1-only 清单一律拒绝；v1 签名只供 v2.0.x 及更老客户端
完成第一次升级使用。需要限制最低可升级版本时，在 workflow 的 `make_manifest`
命令加 `-min-version`。

缺少 `UPDATE_PUBKEY` 或 `UPDATE_PRIVATE_KEY` 时构建会**故意失败**，
不要通过删除 `REQUIRE_SIGNED` 或跳过签名来绕过。

## 5. 镜像站（github.akams.cn 代理列表）

本仓库已全面弃用 Gitee（同步工作流、分片脚本与 Gitee 引导下载器均已移除），国内下载统一改走
GitHub 前缀镜像。当前客户端内置以下候选（域名来自 `github.akams.cn` 导航站列出的可用代理），
按顺序尝试，全部失败后回退 GitHub 直连：

1. `https://github.tbap.top/`
2. `https://gh.dpik.top/`
3. `https://github-proxy.memory-echoes.cn/`
4. `https://gh-proxy.com/`（保留为最后备用）

用法：把原始 GitHub 地址直接接在前缀后面，例如
`https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/download/v<ver>/WIN7Harness-amd64.exe`。
注意 `github.akams.cn` 本身是代理导航站（页面里列出的平台名才是可用前缀代理），直接拼接 GitHub 路径会返回 404。
清华 TUNA、中科大、南大、SJTUG 等国内高校镜像站主要镜像发行版软件包 / PyPI / npm 等，不代理任意 GitHub Release/raw 仓库；
本项目发布资产未被高校镜像收录，因此不适合作为更新/插件下载源。

客户端已全链路适配，发布侧无需额外上传：

1. **软件更新**：`internal/core.GitHubMirrorCandidates` 为 GitHub 地址生成多镜像候选链，`internal/update` 对清单、GitHub API、`SHA256SUMS.txt`、`latest.json` 与更新包按“多镜像优先、GitHub 直连兜底”逐个尝试；`api.github.com` 因部分代理共享出口触发匿名 API 限流，优先尝试实测可用的 `gh-proxy.com`。
2. **更新清单**：`tools/make_manifest` 生成 `latest.json` 时默认把资产 URL 写成首选镜像 `github.tbap.top` 前缀；Release workflow 的签名清单步骤不需要改动。客户端校验 Ed25519 签名与 SHA256，不依赖镜像站可信。
3. **插件市场**：官方插件索引与插件包（`raw.githubusercontent.com/zarakane1337-arch/WIN7Harness-Official-Plugins/...` 与同仓库 Release 资产）默认按同一组镜像顺序尝试、直连兜底；插件整包 SHA256、`index.sig.json` 与作者公钥校验不变。私有源地址不会发往镜像站。
4. **小分发包**：`WIN7Harness-Downloader.exe` 内置同一组镜像前缀，按顺序下载对应架构 Setup，全部失败回退 GitHub 直连。
5. **README / 更新卡**：下载表与更新卡提供镜像链接 / 「镜像站」外链。

注意：镜像站是第三方前缀代理，可用性与速度不受本仓库控制；官方源仍是 GitHub Release，镜像故障时
客户端会自动回退下一个镜像或 GitHub 直连，必要时也可在设置里手动填写清单/索引地址或导入本地更新包。

## 6. 验证 `/update`

在 Win7/Win10 机器上启动已注入公钥的版本，执行：

```text
/update
```

应能拉取 `latest.json`、通过 Ed25519 验签、下载对应架构并校验 SHA256。
也可以直接检查地址（镜像优先）：

```bash
curl -sI https://github.tbap.top/https://github.com/MC5lan/WIN7Harness/releases/latest/download/latest.json
curl -sI https://github.com/MC5lan/WIN7Harness/releases/latest/download/latest.json
```

## 密钥保管与轮换

- `UPDATE_PRIVATE_KEY` 只存放在 GitHub Actions secrets 与离线备份中，绝不提交。
- 本地生成密钥：

  ```bash
  go run ./cmd/updatesign -gen -dir keys
  # keys/update_private.key 私钥，离线保管
  # keys/update_public.key  公钥，注入构建
  ```

- 公钥通过环境变量注入：

  ```bash
  UPDATE_PUBKEY=$(cat keys/update_public.key) ./build.sh
  ```

- 轮换步骤：生成新密钥对 → 更新 `UPDATE_PUBKEY` / `UPDATE_PRIVATE_KEY` secrets →
  用新公钥重新构建并发布一个版本。旧版本无法验证新清单，这是 Ed25519 的预期行为；
  轮换前在 Release notes 里说明“需要先升级到 vX.Y.Z”。
- 私钥只能通过环境变量传给 `tools/make_manifest`（`-key-from-env`），不要写进命令行参数、
  文件或日志。

## 常见问题

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| workflow 在“校验 tag”失败 | tag 与 `const Version` 不一致 | 改版本号或删 tag 重打 |
| workflow 在“构建”失败 | 未配置 `UPDATE_PUBKEY` | 配置 secret；这是有意设计 |
| workflow 在“生成更新清单”失败 | 未配置 `UPDATE_PRIVATE_KEY`，或私钥不是 64 字节 base64 | 配置 secret；用 `cmd/updatesign -gen` 重新生成 |
| `/update` 提示验签失败 | 客户端公钥与清单私钥不匹配，或清单被改 | 用同一对密钥重新构建/发布 |
| `/update` 404 | Release 还没有 `latest.json` asset | 等 workflow 完成，或检查 assets 列表 |
