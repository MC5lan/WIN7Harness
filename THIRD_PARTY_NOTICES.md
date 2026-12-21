# 第三方组件与许可 / Third-Party Notices

WIN7 Harness 使用 Go 模块构建。发布二进制时，下列组件的代码会被静态链接进 exe。
源码仓库的 `go.mod` / `go.sum` 固定了版本；完整许可文本可在对应上游仓库或
Go module cache（`$(go env GOMODCACHE)`）中查看。

## 直接依赖

| 模块 | 版本 | 许可 |
|---|---|---|
| `github.com/alexbrainman/sspi` | v0.0.0-20250919150558-7d374ff0d59e | BSD-3-Clause |
| `github.com/jchv/go-webview2` | v0.0.0-20260205173254-56598839c808（本地 fork） | MIT |
| `github.com/richardlehane/mscfb` | v1.0.4 | Apache-2.0 |
| `github.com/tetratelabs/wazero` | v1.7.3 | Apache-2.0 |
| `github.com/xuri/excelize/v2` | v2.9.0 | BSD-3-Clause |
| `go.etcd.io/bbolt` | v1.3.8 | MIT |
| `golang.org/x/image` | v0.18.0 | BSD-3-Clause |
| `golang.org/x/net` | v0.35.0 | BSD-3-Clause |
| `golang.org/x/sys` | v0.30.0 | BSD-3-Clause |
| `golang.org/x/text` | v0.22.0 | BSD-3-Clause |

间接依赖（Windows 加载器、测试断言、`x/sys` 等）见 `go.mod` 的 `require` 块；
均为 MIT / BSD 等宽松许可。发布时请保留本文件和上游版权声明。

### WASM 运行时

`github.com/tetratelabs/wazero` v1.7.3（Apache-2.0）用于 `internal/pluginwasm` 的纯 Go WASM 沙箱。
它是静态链接进 exe 的 Go 模块，不随包分发外部运行时，也不使用 CGO。
选型见 `docs/decisions.md` ADR-014。

### WebView2 Fixed Version 109

- 由 `scripts/fetch_webview2.ps1` 下载并随安装包分发，不提交到源码仓库。
- 运行时来自 NuGet `WebView2.Runtime.X64` / `WebView2.Runtime.X86`
  `109.0.1518.78`，内部是 Microsoft WebView2 Fixed Version 运行时。
- 每个运行时目录保留 Microsoft 的 `LICENSE.txt`；发布包还必须保留
  `third_party/webview2/README.md` 和本通知。
- `github.com/jchv/go-winloader`（ISC）随 go-webview2 静态链接。
- 109 已停止安全更新；它只用于本地 UI 渲染，不用于打开外部网页。

### Chromium 109 独立运行时

- 由 `scripts/fetch_chromium109.ps1` 下载并随安装包分发，不提交到源码仓库
  （`/third_party/chromium109/runtime/` 已 gitignore）。
- 来源：Chromium 官方快照桶 `chromium-browser-snapshots`（`Win_x64`），
  revision `1070054`，实测版本 `109.0.5414.0`；zip SHA256
  `21796533e57b51ed8c6d20918a8735b2c0c794522255a1e34183e2d48ed9e19d`。
- 许可：BSD-3-Clause。随包必须保留 `third_party/chromium109/LICENSE` 与本通知。
- **官方快照桶没有 32 位 Windows 构建**（`Win_x86` 前缀为空），因此 32 位 Win7
  不提供 Chromium，走 WebView2 x86（ADR-008）。
- 109 是最后支持 Win7 SP1 的里程碑，已停止安全更新；只能作为本地自动化引擎，
  不用于浏览不可信站点。

## 内置 tokenizer

### DeepSeek V4.1 BPE tokenizer

- `internal/tokenizer/deepseek/` 下的 tokenizer 实现与词表来自
  `github.com/dandandujie/dsr-go`（MIT），上游词表来自 DeepSeek（MIT）。
- 代码随仓库分发，**不新增 `go.mod` 依赖**；词表以 `tokenizer.json.gz`（约 1.8 MB，
  解压后 6.37 MB）通过 `go:embed` 编入 exe，运行时只解压一次。
- 保留 `UPSTREAM_LICENSE` 与 `UPSTREAM_NOTICE`；发布包必须保留本通知文件。
- 仅在检测到 DeepSeek V4.1 模型时启用；其它模型仍使用 CJK/ASCII 估算。

## 构建工具

- **Inno Setup 6.7.x**：用于生成 Windows 安装包，不随源码包分发。
  Copyright (C) 1997-2026 Jordan Russell；Portions Copyright (C) 2000-2026 Martijn Laan。
  许可见 <https://jrsoftware.org/isinfo.php>。
- **简体中文语言文件** `build/installer-lang/ChineseSimplified.isl`：
  来自 Inno Setup 官方翻译（维护者 Zhenghan Yang），随安装器构建使用。
- **rsrc**：把图标嵌入 PE 的构建工具，不随源码包分发。
- **Go 1.20.14**：构建工具链，不随源码包分发；Go 自身使用 BSD-3-Clause。

## 根证书

`internal/llm` 内置的根证书是公开 CA 的根证书，用于 Win7 老系统 TLS 兜底；
证书本身不是代码，版权/使用条款归各 CA 所有。

## MIT License 文本

```text
Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## BSD-3-Clause 文本

```text
Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of the copyright holder nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```
