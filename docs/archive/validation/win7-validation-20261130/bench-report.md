# Agent Bench 报告

- 时间：2026-11-30 12:23:36
- 通过：22 / 22
- 总耗时：258.2s
- 版本：2.1.0
- 模型：deepseek-flash

| 任务 | 结果 | 耗时 | token | 说明 |
| --- | --- | --- | --- | --- |
| argsfix | pass | 12.1s | 81949 | 测试已通过（`go vet` 与 `go test ./...` 均返回 0）。 /  / 日志备注：本机 `go` 不在 PATH 里，实际位于 `C:\go1.20\bin`，运行时需临时加入 PATH。 /  / 在 `args.go` 的 `Parse` 循环中新增了一个分支：对以 `--timeout=` 开… |
| slug | pass | 12.4s | 57452 | 测试已通过（`ok slug`）。 /  / 改动：`slug.go` 中的 `Slug` 由原来的「只把空格替换成 `-`」改为 `strings.Join(strings.Fields(strings.ToLower(s)), "-")`，即先转小写，再用 `Fields` 顺带完成首尾去空白与连续空白折叠，最后用… |
| dedupe | pass | 9.5s | 57880 | `go test ./...` 已通过（`go vet` 也干净）。注意：需要先把 `C:\go1.20\bin` 加进 PATH，因为 `go` 不在默认 PATH 里。 /  / 我只改了 `dedupe.go`：循环里先判断 `seen[s]`，重复元素直接 `continue`，只有首次出现的元素才登记并 ap… |
| jsonfield | pass | 6.9s | 38283 | 测试通过（退出码 0）。原先失败是因为 `Email` 标签写成了 `json:"email_address,omitempty"`，与期望的键名 `email` 不符。 /  / 只改了 `user.go` 第 8 行：把 `Email` 的标签改为 `json:"email,omitempty"`，保留 `omit… |
| multifile | pass | 9.3s | 59819 | `go test ./...` 全部通过（client、config 两个包 ok），go vet 无告警；只改了两个非测试文件：`config/config.go` 中 `Normalize` 的 `Retries` 分支改为 `<= 0 → 1`，`client/client.go` 中 `New` 改为先调用 `… |
| runerev | pass | 11.0s | 58511 | `go test ./...` 已通过（`ok runerev`），go vet 也无告警。 /  / 改动：只修改了 `rev.go`，把 `Reverse` 中的 `[]byte` 换成 `[]rune`，并按 rune 首尾交换，使 UTF-8 多字节字符不再被拆断。未触碰 `rev_test.go`、`go.m… |
| avgfloat | pass | 10.1s | 69913 | `mean.go` 第 11 行由 `float64(sum / len(xs))` 改为 `float64(sum) / float64(len(xs))`，先转浮点再做除法，`go test ./...` 已通过（ok avgfloat）。 |
| clamp | pass | 11.3s | 67169 | go test 已通过（`ok clamp`），go vet 未报问题。 /  / 改了什么：在 `clamp.go` 的 `Clamp` 中补上上界判断（`v > hi` 时返回 `hi`），使其同时约束下界与上界；未触碰 `clamp_test.go`、`go.mod`、`go.sum`。 |
| parsebool | pass | 9.9s | 57817 | 测试已通过（`go test ./...` 返回 ok，`go vet` 无告警）。 /  / 改动：在 `parse.go` 的 `Parse` 中，把 `yes`/`on` 加入返回 true 的分支，把 `no`/`off` 加入返回 false 的分支；原有 `strings.ToLower` 已保证大小写不敏… |
| mapmerge | pass | 9.2s | 59094 | 测试已通过（`ok mapmerge`）。 /  / 改了什么：`Merge` 现在先新建一个 map，把 `base.Values` 拷进去，再写入 `override.Values`（同名键覆盖），返回 `Config{Values: merged}`，不再修改 base 的 map。`go test ./...`… |
| svcmiss | pass | 15.5s | 89904 | `go test ./...` 现已通过（store 无测试文件，service ok）。 /  / 改动文件：`service/service.go` / - 新增 `ErrNotFound` 哨兵错误； / - `Lookup` 保留 `Store.Get` 的 `ok` 返回值，`ok == false` 时返回… |
| http404 | pass | 12.3s | 56714 | 测试已通过。 /  / 改了什么：`handler.go` 中把 `db[id]` 改为逗号-ok 形式查询，id 不存在时先 `w.WriteHeader(http.StatusNotFound)` 并直接返回，不再输出 200 + 空用户 JSON。 /  / 验证：`C:\go1.20\bin\go.exe te… |
| paging | pass | 15.5s | 88980 | `go test ./...` 通过。 /  / 改了什么：`page.go` 里 `Offset` 的返回值从 `page * size` 改为 `(page - 1) * size`，使页码按 1-based 计算偏移（第 1 页 0，第 3 页 size=10 时为 20）；只动了一个文件，未改测试与 `go.m… |
| retrymax | pass | 12.7s | 68829 | 已将 `retry.go` 中的返回值从 `n - 1` 改为 `n`，即保留 `n <= 0` 返回 0 的分支，使 `MaxAttempts(3)` 返回 3，`go test ./...` 通过。 /  / 注：`go` 不在 PATH 上，实际使用的是 `C:\go1.20\bin\go.exe`。 |
| ttlcache | pass | 11.1s | 57328 | 在 `cache.go` 的 `Get` 里加了过期判断：当 `!now.Before(e.Expires)`（即 now ≥ Expires）时返回 `("", false)`，`go test ./...` 现已通过。 /  / 注：默认 shell 里 `go` 不在 PATH，实际用 `C:\go1.20\bi… |
| errwrap | pass | 11.7s | 75739 | 已修复：`errs.go` 中 `Wrap` 由 `fmt.Errorf("load: %v", ErrNotFound)` 改为用 `%w` 包装，使 `errors.Is(Wrap(), ErrNotFound)` 成立；`go test ./...` 已通过（go 不在 PATH，用 `C:\go1.20\bin… |
| pathjoin | pass | 18.3s | 80616 | 已完成。`Join` 之前用 `strings.Join(parts, "/")` 硬编码了正斜杠，所以在 Windows 上得到 `a/b/c.txt` 而测试期望 `a\b\c.txt`。 /  / 改动：只重写了 `path.go`，让 `Join` 委托给 `filepath.Join`，从而自动使用平台分隔符… |
| stablesort | pass | 6.8s | 47183 | 已把 `sort.go` 中的 `sort.Slice` 改为 `sort.SliceStable`。`go test ./...` 已通过（输出为 ok stablesort）。注意：`go` 不在 PATH，需用 `C:\go1.20\bin\go.exe` 运行。 |
| cancel | pass | 11.2s | 68087 | 测试已通过。 /  / 改动文件：`worker.go`。循环每轮开始前先非阻塞检查 `ctx.Done()`，一旦 ctx 已取消就直接返回，不再调用 `fn`。 /  / 验证：`go vet ./...` 无告警，`go test ./...` 通过（`ok cancel 0.020s`）。仅改动了非测试源文件，… |
| csvparse | pass | 10.2s | 66641 | `go test ./...` 已通过（`go vet` 也干净）。 /  / 只改了 `parse.go`：把 `strings.Split` 换成带引号状态的逐字符扫描，引号内的逗号不再被当分隔符、`""` 视为转义引号、返回时去掉外层引号，因此 `a,"b,c",d` 解析为 `["a", "b,c", "d"]… |
| longhorizon | pass | 16.4s | 84169 | `go test ./...` 全部通过（10/10 包 ok），未改动任何 `*_test.go`、`go.mod`、`go.sum`。 /  / 改动：把 p01~p10 各自的 `pNN.go` 中 `Value()` 的硬编码返回值 `0` 改为该包自身的编号（1~10），与测试期望一致。 /  / 注：本机 … |
| refactor | pass | 15.1s | 115217 | 已把 `calc` 包的 `Old` 重命名为 `Compute`，并同步更新 use01~use10 共 10 处调用；未改动任何测试文件、go.mod 或 go.sum。`go test ./...` 已通过（ok refactor/calc），源码中除测试断言外已无 `Old` 残留。 |
