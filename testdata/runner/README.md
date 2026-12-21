# M7 Runner 场景示例（20 个）

这些 YAML 场景由 `internal/runner` 解析执行，并在 `internal/browser/m7_e2e_test.go`
的真实 Chromium 109.0.5414.0 E2E 中串行（workers=1）与并行（workers=4）运行。

## 运行

```powershell
go build -o dist/browser-run.exe ./cmd/browser_run
dist/browser-run.exe testdata/runner/01_navigate_expect.yaml `
  --var base_url=http://127.0.0.1:18080 `
  --allow-host 127.0.0.1 --mode interactive --workers 2 --report out
```

内置变量：`${scenario.name}`、`${scenario.dir}`、`${report.dir}`（`--report` 目录）；
场景自定义变量用 `fixture` / `vars` / `--var KEY=VALUE`（优先级 fixture < vars < --var）。
E2E 额外注入 `upload_file` / `upload_file2` 两个白名单内本地文件。

## 场景清单

| 文件 | 覆盖 |
| --- | --- |
| `01_navigate_expect.yaml` | goto、url/visible/attached/count/hidden/detached/text 断言 |
| `02_fill_value.yaml` | fill、value/attribute 断言、受控输入 |
| `03_click_effect.yaml` | click 后动态事件日志 |
| `04_select_option.yaml` | select 的 value/label/index 三种方式 + value 断言 |
| `05_check_uncheck.yaml` | check/uncheck 与事件日志 |
| `06_press_key.yaml` | focus/type/press + value/text 断言 |
| `07_hover_scroll.yaml` | hover 菜单可见性、scroll 与视口外点击 |
| `08_shadow_open_closed.yaml` | open/closed shadow root 元素动作与断言 |
| `09_oopif_frame.yaml` | 跨域 iframe/OOPIF（`frame` 字段）文本、填表、提交 |
| `10_upload.yaml` | 单/多文件上传与页面 fetch 上传回显 |
| `11_download.yaml` | 点击触发下载、文件名校验与受控下载目录 |
| `12_pdf.yaml` | PDF 导出（A4、背景、页码范围） |
| `13_mock_route.yaml` | mock 路由拦截 `/api/data` + mock_clear |
| `14_storage_local.yaml` | localStorage 设置/断言/删除 |
| `15_storage_session.yaml` | sessionStorage 设置/断言/清空 |
| `16_wait_soft_expect.yaml` | setup/teardown、expect 超时、wait 定位器、wait_ms、软断言 |
| `17_dialog_and_blocked.yaml` | 默认 dismiss 弹窗、遮挡层移除后点击 |
| `18_context_options.yaml` | locale/timezone/viewport/color_scheme/reduced_motion 上下文仿真 |
| `19_tags_vars_fixture.yaml` | fixture/vars/内建变量递归展开 |
| `20_trace_flow.yaml` | trace fixture 点击、console/fetch 与状态断言 |

## 失败证据与报告

`--report out` 会写入 `out/report.html`、`out/junit.xml`、`out/report.json`；失败场景在
`out/artifacts/<scenario>-<hash>/` 下自动保存 `screenshot.png`、`trace.zip`、`har.har`
（`--video` 且录到帧时另有 `video.zip`）。报告目录会自动加入 `AllowedLocalPaths` 以允许
浏览器核心白名单校验通过；`trace.zip`/`har.har` 均在生成时脱敏。
