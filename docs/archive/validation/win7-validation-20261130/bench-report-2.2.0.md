# Agent Bench 报告

- 时间：2026-11-30 16:04:24
- 通过：22 / 22
- 总耗时：295.2s
- 版本：2.2.0
- 模型：deepseek-flash

| 任务 | 结果 | 耗时 | token | 说明 |
| --- | --- | --- | --- | --- |
| argsfix | pass | 12.3s | 73046 | 测试通过。 /  / 改了什么：在 `args.go` 的 `Parse` 中新增 `strings.HasPrefix(a, "--timeout=")` 分支，用 `parseSeconds` 解析等号右侧的值，原来的 `--timeout 90` 分支保持不变。未修改任何测试文件、go.mod 或 go.sum；… |
| slug | pass | 11.9s | 57874 | 测试通过。 /  / 改动：`slug.go` 中 `Slug` 由 `strings.ReplaceAll(strings.ToLower(s), " ", "-")` 改为 `strings.Join(strings.Fields(strings.ToLower(s)), "-")`，用 `strings.Fiel… |
| dedupe | pass | 9.6s | 57215 | 测试通过。首次报错只是 `go` 不在 PATH，改用 `C:\go1.20\bin\go.exe` 后运行正常。 /  / 改了什么：在 `dedupe.go` 的循环里加上 `if seen[s] { continue }`，先查重再记录并追加，使 `Unique` 真正去重并保留首次出现顺序。 |
| jsonfield | pass | 10.1s | 57304 | 把 `user.go` 中 `User.Email` 的 JSON 标签从 `json:"email_address,omitempty"` 改为 `json:"email,omitempty"`，`go test ./...` 现已通过（2 个用例，退出码 0）。 |
| multifile | pass | 12.8s | 79979 | `go test ./...` 全部通过（client、config 两个包均 ok）。 /  / 改动（只动了非测试源码）： / - `config/config.go`：`Normalize` 中 `Retries <= 0` 时置为 1（原来是 `< 0` 置 0），`TimeoutSec <= 0` 仍置 30… |
| runerev | pass | 11.1s | 57090 | 改动：`rev.go` 中 `Reverse` 把 `[]byte(s)` 改为 `[]rune(s)`，按 Unicode 字符而非字节反转，`go vet` 与 `go test ./...` 均通过。 |
| avgfloat | pass | 21.7s | 66646 | 把 `mean.go` 第 11 行由 `float64(sum / len(xs))` 改为 `float64(sum) / float64(len(xs))`，先转浮点再相除；`go vet` 与 `go test ./...` 均通过（注：本机 `go` 不在 PATH，需先 `set PATH=C:\go1.2… |
| clamp | pass | 10.3s | 56967 | `go test ./...` 已通过。补充说明：`go` 不在 PATH 中，我使用的是 `C:\go1.20\bin\go.exe`。 /  / 我在 `clamp.go` 的 `Clamp` 函数中新增了 `if v > hi { return hi }` 分支，使函数同时处理下界和上界，因此 `Clamp(10… |
| parsebool | pass | 10.6s | 57976 | 在 `parse.go` 的 `Parse` 分支中，我把 `yes`/`on` 归入 true、`no`/`off` 归入 false（原有 `strings.ToLower(strings.TrimSpace(...))` 保证大小写不敏感，非法值仍返回 `errors.New("invalid bool")`）；… |
| mapmerge | pass | 11.7s | 57684 | `go test ./...` 已通过（`ok mapmerge`）。顺便说明：`go` 不在 PATH 上，需要用 `C:\go1.20\bin\go.exe`。 /  / 改动（`config.go` 中的 `Merge`）：不再向 `base.Values` 原地写入，改为新建 map，先复制 base 的全部键… |
| svcmiss | pass | 11.9s | 67762 | 已修复：`service/service.go` 的 `Lookup` 改为检查 `s.Get` 的 `ok` 返回值，取不到 id 时返回 `fmt.Errorf("service: id %q not found", id)` 而非静默返回空串（只改了这一个非测试文件）。验证：`go vet ./...` 与 `g… |
| http404 | pass | 16.8s | 103547 | 测试已通过（`go test ./...` → ok http404）。 /  / 改动：`handler.go` 中改用 `name, ok := db[id]` 判断记录是否存在，不存在时调用 `http.Error(w, ..., http.StatusNotFound)` 返回 404，不再输出 200 + 空… |
| paging | pass | 9.1s | 56510 | 改好了：把 `page.go` 里的偏移计算从 `page * size` 改为 `(page - 1) * size`，这样第 1 页偏移为 0，第 3 页按每页 10 条计算时偏移为 20（`go test ./...` 已通过）。 |
| retrymax | pass | 12.1s | 66072 | 已修复：`retry.go` 中 `MaxAttempts` 去掉了 `n-1` 的偏移，直接返回 `n`（`n<=0` 仍返回 0）。因 go 不在 PATH，用 `C:\go1.20\bin\go` 运行 `go test ./...`，结果 `ok retrymax`。 |
| ttlcache | pass | 16.5s | 90601 | 测试已通过。 /  / 改动：在 `cache.go` 的 `Get` 中增加过期判断 — 当 `now` 不早于 `e.Expires`（即 `now >= Expires`，用 `!now.Before(...)` 判断）时直接返回 `("", false)`，未改动任何测试文件、`go.mod` 或 `go.su… |
| errwrap | pass | 11.4s | 67105 | 已修复：把 `errs.go` 中 `Wrap` 的格式动词从 `%v` 改为 `%w`，使错误链保留 `ErrNotFound`，`errors.Is` 成立；`go test ./...` 与 `go vet ./...` 均通过，未改动测试文件与模块文件。 |
| pathjoin | pass | 23.0s | 84009 | 测试已通过。 /  / - 改动：`path.go` 中的 `Join` 原本用 `strings.Join(parts, "/")` 直接拼接；现在改为调用 `filepath.Join(parts...)`，因此会使用平台路径分隔符（Windows 下为 `\`），并自动清理多余分隔符、忽略空片段。 / - 验证：… |
| stablesort | pass | 10.4s | 65592 | 我把 `sort.go` 里的 `sort.Slice` 换成了 `sort.SliceStable`，这样 Key 相同时会保持原始顺序；运行 `go test ./...` 后验证通过。 |
| cancel | pass | 13.3s | 81963 | `go test ./...` 现已通过，`go vet` 没有告警。 /  / 改动只涉及 `worker.go`：在每次调用 `fn(i)` 前，用非阻塞的 `select` 检查 `ctx.Done()`；如果 ctx 已取消，就直接返回，不再继续循环。测试文件与 go.mod 均未改动。 /  / 验证：`C:… |
| csvparse | pass | 17.3s | 72920 | 改完了：`parse.go` 中的 `Parse` 不再用 `strings.Split`，而改为逐字符扫描，按引号状态区分字段内外的逗号并剥离引号（支持 `""` 转义），`go test ./...` 已通过，未改动任何测试文件与 `go.mod`/`go.sum`。 /  / 改了什么：把 `Parse` 从直接… |
| longhorizon | pass | 14.1s | 84359 | `go test ./...` 已全部通过。各包原有的 `func Value() int { return 0 }` 都被改成返回 p01~p10 各自的编号 1~10；只改动了这 10 个非测试源文件，没有改动任何 `*_test.go`、`go.mod` 或 `go.sum`。 |
| refactor | pass | 17.2s | 97639 | 已将 `calc/calc.go` 中的 `Old` 重命名为 `Compute`，并把 `use01.go` 至 `use10.go` 里的 10 处调用全部更新为 `Compute`，没有改动测试文件、go.mod 和 go.sum。之后运行 `go test ./...` 并通过（`ok refactor/cal… |
