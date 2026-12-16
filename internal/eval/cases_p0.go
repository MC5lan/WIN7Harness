package eval

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"win7harness/internal/core"
	"win7harness/internal/tools"
)

// P0 评测集：在 B01-B09 的工具单点用例之外，补一组“真实工作流”用例。
// 每个用例都从空临时目录开始，至少覆盖一次工具调用，并用文件内容/输出做可判定断言。
// 这些用例不依赖网络，也不依赖真实模型；需要 Go 工具链的用例在没有 Go 时跳过。

func caseP0NestedWrite(e *Env) error {
	body := "package nested\n\nconst Value = 42\n"
	if err := e.mustCall("write_file", map[string]interface{}{
		"path": "a/b/c/nested.go", "content": body,
	}); err != nil {
		return err
	}
	got, err := os.ReadFile(e.Path("a/b/c/nested.go"))
	if err != nil {
		return fmt.Errorf("嵌套目录文件未落盘：%w", err)
	}
	if string(got) != body {
		return fmt.Errorf("嵌套文件内容不一致：%q", string(got))
	}
	return nil
}

func caseP0OverwriteUTF8(e *Env) error {
	body := "第一行\n第二行：中文与符号 ✓\n"
	if err := e.mustCall("write_file", map[string]interface{}{
		"path": "notes/utf8.txt", "content": body,
	}); err != nil {
		return err
	}
	if err := e.mustCall("write_file", map[string]interface{}{
		"path": "notes/utf8.txt", "content": body + "第三行\n",
	}); err != nil {
		return err
	}
	got, err := os.ReadFile(e.Path("notes/utf8.txt"))
	if err != nil {
		return err
	}
	if string(got) != body+"第三行\n" {
		return fmt.Errorf("覆盖写入后内容不符：%q", string(got))
	}
	return nil
}

func caseP0ReadPagination(e *Env) error {
	var b strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&b, "line-%03d\n", i)
	}
	writeFixture(e, "big.txt", b.String())
	out, err := e.call("read_file", map[string]interface{}{
		"path": "big.txt", "offset": 250, "limit": 10,
	})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "line-250") || !strings.Contains(out, "line-259") {
		return fmt.Errorf("250-259 区间未完整返回：%.200s", out)
	}
	if strings.Contains(out, "line-260") || strings.Contains(out, "line-249") {
		return fmt.Errorf("分页越界：%.200s", out)
	}
	out2, err := e.call("read_file", map[string]interface{}{
		"path": "big.txt", "offset": 999, "limit": 5,
	})
	if err != nil {
		return err
	}
	if !strings.Contains(out2, "超出范围") {
		return fmt.Errorf("越界 offset 未提示：%.200s", out2)
	}
	return nil
}

func caseP0ListDirDepth(e *Env) error {
	writeFixture(e, "src/main.go", "package main\n")
	writeFixture(e, "src/pkg/util.go", "package pkg\n")
	writeFixture(e, "README.md", "# demo\n")
	out, err := e.call("list_dir", map[string]interface{}{"path": ".", "depth": 2})
	if err != nil {
		return err
	}
	for _, want := range []string{"src/", "pkg/", "main.go", "README.md"} {
		if !strings.Contains(out, want) {
			return fmt.Errorf("list_dir 缺少 %q：%.300s", want, out)
		}
	}
	return nil
}

func caseP0GlobDoubleStar(e *Env) error {
	writeFixture(e, "a/one.go", "package a\n")
	writeFixture(e, "a/two.txt", "text\n")
	writeFixture(e, "b/three.go", "package b\n")
	out, err := e.call("glob", map[string]interface{}{"pattern": "**/*.go"})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "one.go") || !strings.Contains(out, "three.go") {
		return fmt.Errorf("glob 未找到全部 Go 文件：%.300s", out)
	}
	if strings.Contains(out, "two.txt") {
		return fmt.Errorf("glob 混入了非 .go 文件：%.300s", out)
	}
	return nil
}

func caseP0GrepInclude(e *Env) error {
	writeFixture(e, "a/hit.go", "package a\nconst Needle = \"needle-token\"\n")
	writeFixture(e, "a/hit.txt", "needle-token\n")
	out, err := e.call("grep", map[string]interface{}{
		"pattern": "needle-token", "include": "*.go", "path": ".",
	})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "hit.go") {
		return fmt.Errorf("grep 没搜到 Go 文件：%.300s", out)
	}
	if strings.Contains(out, "hit.txt") {
		return fmt.Errorf("include 过滤失效：%.300s", out)
	}
	return nil
}

func caseP0GrepRegexLine(e *Env) error {
	writeFixture(e, "pkg/hand.go", "package pkg\n\nfunc Target() {}\n")
	out, err := e.call("grep", map[string]interface{}{"pattern": `func\s+Target`, "path": "."})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "hand.go:3") {
		return fmt.Errorf("正则命中行号不对：%.300s", out)
	}
	return nil
}

func caseP0DeleteFile(e *Env) error {
	if err := e.mustCall("write_file", map[string]interface{}{
		"path": "tmp/gone.txt", "content": "bye",
	}); err != nil {
		return err
	}
	if err := e.mustCall("delete_path", map[string]interface{}{"path": "tmp/gone.txt"}); err != nil {
		return err
	}
	if _, err := os.Stat(e.Path("tmp/gone.txt")); err == nil {
		return fmt.Errorf("文件仍存在，删除未生效")
	}
	if _, err := e.call("delete_path", map[string]interface{}{"path": "tmp/gone.txt"}); err == nil {
		return fmt.Errorf("重复删除不存在的文件竟然成功")
	}
	return nil
}

func caseP0EditAmbiguous(e *Env) error {
	writeFixture(e, "cfg.txt", "x = 1\nx = 1\n")
	before, _ := os.ReadFile(e.Path("cfg.txt"))
	_, err := e.call("edit_file", map[string]interface{}{
		"path": "cfg.txt", "old_string": "x = 1", "new_string": "x = 2",
	})
	if err == nil {
		return fmt.Errorf("非唯一 old_string 竟然被接受")
	}
	if !strings.Contains(err.Error(), "不唯一") {
		return fmt.Errorf("错误信息未说明不唯一：%v", err)
	}
	after, _ := os.ReadFile(e.Path("cfg.txt"))
	if string(before) != string(after) {
		return fmt.Errorf("失败编辑改动了文件")
	}
	return nil
}

func caseP0ReadBinary(e *Env) error {
	if err := core.WriteFileAtomic(e.Path("bin.dat"), []byte{0x00, 0x01, 0x02, 0xff, 0x00}, 0o644); err != nil {
		return err
	}
	_, err := e.call("read_file", map[string]interface{}{"path": "bin.dat"})
	if err == nil {
		return fmt.Errorf("二进制文件竟然被 read_file 接受")
	}
	if !strings.Contains(err.Error(), "二进制") {
		return fmt.Errorf("错误信息未提示二进制：%v", err)
	}
	return nil
}

func caseP0PatchAddFile(e *Env) error {
	patch := "*** Begin Patch\n*** Add File: docs/new.md\n+hello\n+world\n*** End Patch\n"
	if err := e.mustCall("apply_patch", map[string]interface{}{"patch": patch}); err != nil {
		return err
	}
	got, err := os.ReadFile(e.Path("docs/new.md"))
	if err != nil {
		return err
	}
	if string(got) != "hello\nworld\n" {
		return fmt.Errorf("Add File 内容不符：%q", string(got))
	}
	return nil
}

func caseP0PatchMultiHunk(e *Env) error {
	writeFixture(e, "a.go", "package a\n\nfunc A() int { return 1 }\n\nfunc B() int { return 2 }\n")
	patch := "*** Begin Patch\n*** Update File: a.go\n@@\n-func A() int { return 1 }\n+func A() int { return 10 }\n@@\n-func B() int { return 2 }\n+func B() int { return 20 }\n*** End Patch\n"
	if err := e.mustCall("apply_patch", map[string]interface{}{"patch": patch}); err != nil {
		return err
	}
	got, err := os.ReadFile(e.Path("a.go"))
	if err != nil {
		return err
	}
	if !strings.Contains(string(got), "return 10") || !strings.Contains(string(got), "return 20") {
		return fmt.Errorf("多 hunk 补丁未全部生效：%q", string(got))
	}
	return nil
}

func caseP0PatchDryRun(e *Env) error {
	writeFixture(e, "main.go", "package main\n\nfunc main() { println(\"old\") }\n")
	patch := "*** Begin Patch\n*** Update File: main.go\n@@\n-func main() { println(\"old\") }\n+func main() { println(\"new\") }\n*** End Patch\n"
	out, err := e.call("apply_patch", map[string]interface{}{"patch": patch, "dry_run": true})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "dry_run") {
		return fmt.Errorf("dry_run 输出未标注：%.300s", out)
	}
	got, _ := os.ReadFile(e.Path("main.go"))
	if strings.Contains(string(got), `"new"`) {
		return fmt.Errorf("dry_run 竟然写盘")
	}
	return nil
}

func caseP0PatchHunkSelection(e *Env) error {
	writeFixture(e, "a.go", "package a\n\nfunc A() int { return 1 }\n\nfunc B() int { return 2 }\n")
	patch := "*** Begin Patch\n*** Update File: a.go\n@@\n-func A() int { return 1 }\n+func A() int { return 10 }\n@@\n-func B() int { return 2 }\n+func B() int { return 20 }\n*** End Patch\n"
	if err := e.mustCall("apply_patch", map[string]interface{}{"patch": patch, "hunks": "1"}); err != nil {
		return err
	}
	got, err := os.ReadFile(e.Path("a.go"))
	if err != nil {
		return err
	}
	if !strings.Contains(string(got), "return 10") {
		return fmt.Errorf("选中的 hunk 未生效：%q", string(got))
	}
	if strings.Contains(string(got), "return 20") {
		return fmt.Errorf("未选中的 hunk 也被应用：%q", string(got))
	}
	return nil
}

func caseP0PatchInvalid(e *Env) error {
	_, err := e.call("apply_patch", map[string]interface{}{
		"patch": "*** Begin Patch\n*** Update File: missing.txt\n@@\n-old\n+new\n*** End Patch\n",
	})
	if err == nil {
		return fmt.Errorf("对不存在文件的补丁竟然成功")
	}
	return nil
}

func caseP0PatchMultiFile(e *Env) error {
	patch := "*** Begin Patch\n*** Add File: one.txt\n+one\n*** Add File: two.txt\n+two\n*** End Patch\n"
	if err := e.mustCall("apply_patch", map[string]interface{}{"patch": patch}); err != nil {
		return err
	}
	for _, name := range []string{"one.txt", "two.txt"} {
		if _, err := os.Stat(e.Path(name)); err != nil {
			return fmt.Errorf("多文件补丁缺少 %s：%w", name, err)
		}
	}
	return nil
}

func caseP0CodeSearch(e *Env) error {
	writeFixture(e, "pkg.go", "package demo\n\nfunc Alpha() int { return 1 }\n\ntype Beta struct{}\n")
	out, err := e.call("code_search", map[string]interface{}{"query": "Alpha"})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "Alpha") || !strings.Contains(out, "pkg.go") {
		return fmt.Errorf("code_search 未定位 Alpha：%.300s", out)
	}
	return nil
}

func caseP0CodeSearchFile(e *Env) error {
	writeFixture(e, "pkg.go", "package demo\n\nfunc Alpha() int { return 1 }\n\ntype Beta struct{}\n")
	out, err := e.call("code_search", map[string]interface{}{"file": "pkg.go"})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "Alpha") || !strings.Contains(out, "Beta") {
		return fmt.Errorf("文件大纲缺少符号：%.300s", out)
	}
	return nil
}

func caseP0CodeSearchRefresh(e *Env) error {
	writeFixture(e, "pkg.go", "package demo\n\nfunc Alpha() int { return 1 }\n")
	if _, err := e.call("code_search", map[string]interface{}{"query": "Alpha", "refresh": true}); err != nil {
		return err
	}
	writeFixture(e, "pkg.go", "package demo\n\nfunc Alpha() int { return 1 }\n\nfunc Gamma() int { return 3 }\n")
	out, err := e.call("code_search", map[string]interface{}{"query": "Gamma", "refresh": true})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "Gamma") {
		return fmt.Errorf("刷新索引后未找到 Gamma：%.300s", out)
	}
	return nil
}

func caseP0RepoMap(e *Env) error {
	writeFixture(e, "go.mod", "module example.com/demo\n\ngo 1.20\n")
	writeFixture(e, "cmd/app/main.go", "package main\n\nfunc main() {}\n")
	writeFixture(e, "internal/pkg/x.go", "package pkg\n")
	out, err := e.call("repo_map", map[string]interface{}{"path": "."})
	if err != nil {
		return err
	}
	for _, want := range []string{"example.com/demo", "cmd", "internal"} {
		if !strings.Contains(out, want) {
			return fmt.Errorf("repo_map 缺少 %q：%.300s", want, out)
		}
	}
	return nil
}

func caseP0MemoryRoundtrip(e *Env) error {
	text := "构建命令：在仓库根目录执行 go test ./..."
	if err := e.mustCall("memory_save", map[string]interface{}{"text": text, "tag": "build"}); err != nil {
		return err
	}
	out, err := e.call("memory_search", map[string]interface{}{"query": "构建命令"})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "go test ./...") {
		return fmt.Errorf("memory_search 没找回记忆：%.300s", out)
	}
	all, err := e.call("memory_list", map[string]interface{}{"limit": 20})
	if err != nil {
		return err
	}
	if !strings.Contains(all, text) {
		return fmt.Errorf("memory_list 缺少刚写入的条目：%.300s", all)
	}
	return nil
}

func caseP0CommandEcho(e *Env) error {
	out, err := e.call("run_command", map[string]interface{}{"command": "echo eval-ok"})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "退出码: 0") || !strings.Contains(out, "eval-ok") {
		return fmt.Errorf("命令输出/退出码不符：%.300s", out)
	}
	return nil
}

func caseP0CommandExitCode(e *Env) error {
	out, err := e.call("run_command", map[string]interface{}{"command": "cmd /c exit 7"})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "退出码: 7") && !strings.Contains(out, "命令退出码 7") {
		return fmt.Errorf("退出码未正确回传：%.300s", out)
	}
	if !strings.HasPrefix(out, "错误：") {
		return fmt.Errorf("非零退出码未被标记为失败：%.300s", out)
	}
	return nil
}

func caseP0CommandCwd(e *Env) error {
	writeFixture(e, "marker.txt", "cwd-ok\n")
	out, err := e.call("run_command", map[string]interface{}{"command": "type marker.txt", "cwd": "."})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "cwd-ok") {
		return fmt.Errorf("cwd 未生效：%.300s", out)
	}
	return nil
}

func caseP0CommandBroadGuard(e *Env) error {
	_, err := e.call("run_command", map[string]interface{}{"command": `dir /s C:\`})
	if err == nil {
		return fmt.Errorf("全盘搜索命令未被拦截")
	}
	if !strings.Contains(err.Error(), "全盘搜索") {
		return fmt.Errorf("错误信息未说明全盘搜索：%v", err)
	}
	return nil
}

func caseP0CommandStderr(e *Env) error {
	out, err := e.call("run_command", map[string]interface{}{"command": `cmd /c "echo out-line & echo err-line 1>&2"`})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "out-line") || !strings.Contains(out, "err-line") {
		return fmt.Errorf("stdout/stderr 未合并回传：%.300s", out)
	}
	return nil
}

func caseP0PathGuard(e *Env) error {
	outside := filepath.Join(filepath.Dir(e.Dir), "outside-secret.txt")
	if err := core.WriteFileAtomic(outside, []byte("outside\n"), 0o644); err != nil {
		return err
	}
	e.Ctx.Confirm = nil
	_, err := e.call("read_file", map[string]interface{}{"path": "../outside-secret.txt"})
	if err == nil {
		return fmt.Errorf("工作区外读取未被拦截")
	}
	if !strings.Contains(err.Error(), "工作区之外") {
		return fmt.Errorf("错误信息未说明越界：%v", err)
	}
	return nil
}

func caseP0GoTestsPass(e *Env) error {
	writeGoFixture(e, "func Add(a, b int) int { return a + b }\n",
		"func TestAdd(t *testing.T) { if Add(1, 2) != 3 { t.Fatal(\"bad add\") } }\n")
	out, err := e.call("run_tests", map[string]interface{}{"cwd": ".", "framework": "go", "timeout": 120})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "通过") {
		return fmt.Errorf("run_tests 未报告通过：%.400s", out)
	}
	return nil
}

func caseP0GoTestsFail(e *Env) error {
	writeGoFixture(e, "func Add(a, b int) int { return a + b }\n",
		"func TestIntentionalFailure(t *testing.T) { t.Fatal(\"intentional\") }\n")
	out, err := e.call("run_tests", map[string]interface{}{"cwd": ".", "framework": "go", "timeout": 120})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "失败") || !strings.Contains(out, "TestIntentionalFailure") {
		return fmt.Errorf("run_tests 未定位失败用例：%.400s", out)
	}
	return nil
}

func caseP0DiagnosticsOK(e *Env) error {
	writeGoFixture(e, "func Add(a, b int) int { return a + b }\n", "")
	out, err := e.call("diagnostics", map[string]interface{}{"path": "."})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "通过") {
		return fmt.Errorf("diagnostics 未报告通过：%.400s", out)
	}
	return nil
}

func caseP0DiagnosticsError(e *Env) error {
	writeGoFixture(e, "func Broken() { undefinedSymbol() }\n", "")
	out, err := e.call("diagnostics", map[string]interface{}{"path": "."})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "undefined") && !strings.Contains(out, "诊断") {
		return fmt.Errorf("diagnostics 未报告编译问题：%.400s", out)
	}
	return nil
}

func caseP0CommandTimeout(e *Env) error {
	out, err := e.call("run_command", map[string]interface{}{
		"command": "ping -n 6 127.0.0.1",
		"timeout": 1,
	})
	if err != nil {
		return err
	}
	if !strings.Contains(out, "超时") {
		return fmt.Errorf("超时命令未报告超时：%.300s", out)
	}
	return nil
}

func writeFixture(e *Env, rel, content string) {
	p := e.Path(rel)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = core.WriteFileAtomic(p, []byte(content), 0o644)
}

func writeGoFixture(e *Env, impl, test string) {
	writeFixture(e, "go.mod", "module evalcase\n\ngo 1.20\n")
	writeFixture(e, "calc.go", "package evalcase\n\n"+impl)
	if test == "" {
		return
	}
	writeFixture(e, "calc_test.go", "package evalcase\n\nimport \"testing\"\n\n"+test)
}

func goToolchainSkip() string {
	tr := tools.CheckGoToolchain("")
	if strings.TrimSpace(tr.GoVersion) == "" {
		return "未检测到可用的 Go 工具链，跳过需要编译的用例"
	}
	return ""
}

func windowsOnly() string {
	if runtime.GOOS != "windows" {
		return "该用例依赖 Windows cmd.exe，非 Windows 平台跳过"
	}
	return ""
}
