# Agent Bench 报告

- 时间：2026-11-30 15:08:56
- 通过：22 / 22
- 总耗时：264.4s
- 版本：2.1.0
- 模型：deepseek-flash

| 任务 | 结果 | 耗时 | token | 说明 |
| --- | --- | --- | --- | --- |
| argsfix | pass | 13.2s | 71322 | 做完了： /  / - 改动：`args.go` 的 `Parse` 新增一个分支 `case strings.HasPrefix(a, "--timeout=")`，用 `a[len("--timeout="):]` 取出数值交给原有 `parseSeconds`；原有的 `--timeout 90` 分支未动，测试… |
| slug | pass | 9.6s | 57324 | 测试已通过（`ok slug 0.017s`）。 /  / 改动：`slug.go` 中 `Slug` 由 `strings.ReplaceAll(..., " ", "-")` 改为 `strings.ToLower(strings.Join(strings.Fields(s), "-"))`，即先按任意空白切分丢弃… |
| dedupe | pass | 16.0s | 110361 | 测试通过。 /  / 改了什么：在 `dedupe.go` 的 `Unique` 循环里先用 `seen` 判重（已出现就 `continue`），只在首次出现时标记并追加，从而真正去重并保留首次出现顺序。 /  / 验证：`go test ./...` 全部通过（`ok dedupe`），`go vet ./...`… |
| jsonfield | pass | 10.6s | 58414 | 已通过（`go test ./...` 全部 ok，`go vet` 无问题）。 /  / 改动：`user.go:8` 的 JSON tag 由 `json:"email_address,omitempty"` 改为 `json:"email,omitempty"`，字段名变为 `email`，`omitempty`… |
| multifile | pass | 10.6s | 68093 | 测试已通过（两个包均 ok）。改动：`config.Config.Normalize` 把 `Retries <= 0` 修正为 1，`client.New` 在构造时改用 `cfg.Normalize()`。未触碰任何测试文件、go.mod 和 go.sum。 |
| runerev | pass | 9.9s | 56590 | `go test ./...` 原先失败，原因是 `Reverse("你好ab")` 按字节反转，破坏了 UTF-8 多字节序列；我已把 `rev.go` 中反转的字节切片 `[]byte(s)` 改为 rune 切片 `[]rune(s)`，再按字符位置交换，测试现已通过。 |
| avgfloat | pass | 8.9s | 56107 | 已修改 `mean.go`：把 `float64(sum / len(xs))` 改为 `float64(sum) / float64(len(xs))`，先做浮点除法，而不是先做整数除法；`go test ./...` 已通过（注意本机 go 不在 PATH，需用 `C:\go1.20\bin\go.exe`）。 |
| clamp | pass | 8.6s | 56338 | `go test ./...` 已通过（ok clamp）。只改了 `clamp.go`：在原有下界判断之后补上 `v > hi` 时返回 `hi` 的上界判断，使 `Clamp` 同时钳制上下界；未触碰任何测试文件与 go.mod/go.sum。 |
| parsebool | pass | 9.9s | 58406 | 测试通过（`ok parsebool`）。 /  / 改动：在 `parse.go` 的 `Parse` 中，把 `yes`/`on` 归入返回 true 的分支、`no`/`off` 归入返回 false 的分支（原有的 `strings.ToLower(strings.TrimSpace(...))` 保证了大小写… |
| mapmerge | pass | 9.3s | 56911 | 已通过测试（`go test ./...` → ok）。改动：`config.go` 的 `Merge` 改为新建 `map`，先复制 base 再覆盖 override 的同名键，返回 `Config{Values: out}`，不再修改传入的 base。注意：`go` 未在 PATH 中，需用 `C:\go1.20… |
| svcmiss | pass | 14.5s | 79390 | `go test ./...` 已通过（`go vet` 也无告警）。 /  / 改动只在 `service/service.go`：`Lookup` 不再丢弃 `Store.Get` 的 `ok` 标志，缺失 id 时返回新增的 `ErrNotFound` 错误而非静默返回空串；未触碰任何 `_test.go`、`g… |
| http404 | pass | 12.4s | 66731 | `go test ./...` 已通过（同时 `go vet` 无告警）。 /  / 改动（只改 `handler.go`）：查表改为 `name, ok := db[id]`，当 `ok` 为 false 时先 `w.WriteHeader(http.StatusNotFound)` 再返回 JSON 错误体，不再输… |
| paging | pass | 8.1s | 56419 | 修好了。失败原因是 `Offset` 原来按 0-based 计算（`page*size`），第 1 页返回 10 而不是 0；我在 `page.go` 里改为 `return (page - 1) * size`，`go test ./...` 现已通过。 |
| retrymax | pass | 9.2s | 56082 | 测试已通过。需要说明的是：本机 `go` 不在 PATH 中，需用完整路径 `C:\go1.20\bin\go.exe` 执行。 /  / 改了什么：把 `retry.go` 中 `MaxAttempts` 的返回值由 `n - 1` 改为 `n`，使 `MaxAttempts(3)` 返回 3，且 `n <= 0` … |
| ttlcache | pass | 12.1s | 68523 | 在 `cache.go` 的 `Get` 方法中增加了过期判断：当 `!now.Before(e.Expires)` 时返回未命中；`go test ./...` 现已通过。 |
| errwrap | pass | 10.2s | 57545 | 测试已通过。 /  / - 改动：`errs.go:11` 的 `fmt.Errorf("load: %v", ErrNotFound)` 改为 `%w`，保留错误链，使 `errors.Is(Wrap(), ErrNotFound)` 成立；未触碰测试文件与 go.mod。 / - 验证：`go test ./...… |
| pathjoin | pass | 17.9s | 81449 | 将 `path.go` 的 `Join` 改为委托 `filepath.Join`，从而使用平台分隔符并清理多余分隔符，未改动任何测试文件，`go test ./...` 已通过。 |
| stablesort | pass | 12.6s | 68927 | 把 `sort.go` 里的 `sort.Slice` 换成了 `sort.SliceStable`，使 Key 相同的元素保持原始顺序；`go test ./...` 已通过（ok stablesort 0.021s）。 |
| cancel | pass | 17.6s | 91590 | `go test ./...` 已通过（ok cancel）。 /  / 改了什么：在 `worker.go` 的循环里，每次调用 `fn(i)` 前先用 `ctx.Err() != nil` 判断是否已取消，已取消就立即 `return`，因此不再继续调用 `fn`。未改动测试文件、`go.mod`、`go.sum`… |
| csvparse | pass | 16.0s | 59472 | 测试通过（`go vet` 无输出，`go test ./...` 返回 ok）。 /  / 改了什么：把 `parse.go` 中 `Parse` 的 `strings.Split` 换成逐字符扫描，遇到双引号进入/退出引号状态、引号内的逗号不切分且引号被剥除，同时支持 `""` 表示字面引号。 /  / 验证方式：… |
| longhorizon | pass | 13.2s | 71040 | 把 p01~p10 各包的 pNN.go 里 `Value()` 的返回值从 0 改成对应编号（1~10），`go test ./...` 全部通过，测试文件未改动。 |
| refactor | pass | 14.0s | 78397 | `go test ./...` 已通过（`ok refactor/calc`）。 /  / 改动：把 `calc/calc.go` 里的 `Old` 重命名为 `Compute`，并同步更新 `use01.go`～`use10.go` 中全部 10 处调用点；测试文件、`go.mod`、`go.sum` 未动（现仅测试… |
