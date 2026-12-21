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
go test ./pkg/plugin ./internal/webchat ./cmd/plugincheck -count=1
go run ./cmd/plugincheck -index docs\examples\index.json `
  -packages docs\examples -keys docs\examples\keys\index.keys -offline
```

Win7 发布前还应在完整包上跑双架构自检、UI 探针和插件生命周期/离线用例，并归档到
`docs/win7-plugin-validation-<date>.md`；模板和 AC 对照见 `docs/specs/SPEC-014-win7-validation.md`。

如果本次改动涉及 `registry/index.json`、`registry/plugins/` 或官方索引密钥，必须先重建并重签：

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build-registry.ps1 `
  -Go C:\go1.20.14\bin\go.exe
go run ./cmd/plugincheck -index registry\index.json `
  -packages registry\plugins -keys registry\trust\index.keys -offline
```

确认默认索引 URL（`plugin.DefaultIndexURL`）、内置公钥（`OfficialIndexPubkey`）和
`registry/trust/index.pub` 三处一致；`go test ./pkg/plugin -run TestOfficial` 会兜底检查。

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
4. 用 `build-release.ps1 -WebView2 -WebView2Slim` 编译双架构 exe + 两个分架构安装包，并通过 `UPDATE_PUBKEY` 注入验签公钥；`stage_webview2.ps1 -Slim` 默认走 `conservative` 档（仅保留 `en-US`/`zh-CN`，去掉 Widevine/PDF），`full` 档须先通过 Win7 SP1 真机回归后才能切换
5. 用 `UPDATE_PRIVATE_KEY` 生成并签名 `latest.json`
6. 分别打包两个分架构 zip，生成 `SHA256SUMS.txt`
7. 构建并上传 `WIN7Harness-Gitee-Downloader.exe`（自动识别架构、下载 Gitee 分片、校验 SHA-256）
8. 上传两个 zip / 两个 Setup / `latest.json` / `SHA256SUMS.txt` 到 Release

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

## 5. Gitee / 国内镜像（可选）

GitHub 和 Gitee 同时发布，能让访问 GitHub 不稳定的用户直接下载。推荐做法：

1. GitHub 作为主仓库，Gitee 建一个镜像仓库；每次发版后同步 tag 和 Release 资产。
2. 把两个分架构 Setup、两个分架构 ZIP、`SHA256SUMS.txt` 上传到 Gitee Release。
3. 为国内镜像单独生成一份清单，但使用同一把 Ed25519 私钥签名：

   ```bash
   UPDATE_PRIVATE_KEY=... go run ./tools/make_manifest \
     -version 3.0.2 -dist dist -out dist/latest-gitee.json \
     -base-url https://gitee.com/OWNER/REPO/releases/download/v3.0.2 \
     -page-url https://gitee.com/OWNER/REPO/releases/tag/v3.0.2
   ```

4. 在 Gitee 侧把 `latest-gitee.json` 以 `latest.json` 名称发布。客户端在
   “设置 → 网络与证书 → 更新”里把更新源选为“签名清单”，清单地址填 Gitee 的
   `latest.json` 地址即可从镜像更新；签名校验仍然使用同一个内置公钥，不依赖
   下载站是否被信任。
5. 建议在 README 和 Release 说明里同时放 GitHub / Gitee 两个下载入口，并明确标注
   32 位用 `-386-Setup.exe`、64 位用 `-amd64-Setup.exe`。

自动同步可以用 GitHub Actions 的 `GITEE_TOKEN` 调 Gitee API 上传资产；没有配置
token 时仍可手动上传，不影响 GitHub 发布链路。

> **经验：Gitee 大文件上传可能从 GitHub Actions 超时。** 海外 runner 上传 10MB+
> 附件时出现过 3 次 ×15 分钟、0 字节响应的情况，但小文件正常。此时不要反复重跑
> workflow；在能正常访问 Gitee 的本机下载 GitHub Release 资产，然后执行：
>
> ```powershell
> $env:GITEE_TOKEN = '...'
> powershell -File scripts\sync-gitee-release.ps1 -Tag v1.0.0 -AssetsDir release-assets-gitee
> ```
>
> 脚本会复用已创建的 Gitee Release，跳过已存在资产，只补传缺失的 exe / Setup / ZIP
> 分片。上传完成后用 `GITEE-SHA256SUMS.txt` 逐文件核对。

## 6. 验证 `/update`

在 Win7/Win10 机器上启动已注入公钥的版本，执行：

```text
/update
```

应能拉取 `latest.json`、通过 Ed25519 验签、下载对应架构并校验 SHA256。
也可以直接检查地址：

```bash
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
