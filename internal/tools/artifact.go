package tools

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"win7harness/internal/core"
)

func init() {
	register(Tool{
		Name: "read_artifact",
		Desc: "读取工具全文仓库中的输出（超长 run_command / run_tests / grep 等结果会保存到 artifacts）。" +
			"path 用工具结果里给出的完整路径；支持 offset/limit 分段，避免一次读回全文。",
		Schema: `{
  "type":"object",
  "properties":{
    "path":{"type":"string","description":"artifact 完整路径（来自工具结果的“完整输出已保存到 …”）"},
    "offset":{"type":"integer","description":"起始行号（从 1 开始），默认 1"},
    "limit":{"type":"integer","description":"最多读取行数，默认 400，上限 2000"}
  },
  "required":["path"]
}`,
		Run: runReadArtifact,
	})
}

func runReadArtifact(ctx *Context, args map[string]interface{}) (Result, error) {
	raw := strings.TrimSpace(Get(args, "path"))
	if raw == "" {
		return Result{}, fmt.Errorf("path 为空")
	}
	p := core.ResolvePath(ctx.WorkDir, raw)
	root := core.ArtifactsDir()
	// 先解析真实路径再比较：artifacts 目录里若被放入 symlink/junction，
	// 词法上的 filepath.Rel 会把它当成目录内文件，实际却读到工作区外。
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		rootReal = root
	}
	pReal, err := filepath.EvalSymlinks(p)
	if err != nil {
		return Result{}, fmt.Errorf("artifact 不可访问：%s", p)
	}
	rel, err := filepath.Rel(rootReal, pReal)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return Result{}, fmt.Errorf("只允许读取工具全文仓库内的文件：%s", root)
	}
	st, err := os.Stat(pReal)
	if err != nil {
		return Result{}, fmt.Errorf("artifact 不存在：%s", p)
	}
	if st.IsDir() {
		return Result{}, fmt.Errorf("%s 是目录", p)
	}
	if st.Size() > 16<<20 {
		return Result{}, fmt.Errorf("artifact 过大（%s），请用别的工具分段处理", core.HumanSize(st.Size()))
	}

	off := GetInt(args, "offset", 1)
	if off < 1 {
		off = 1
	}
	limit := GetInt(args, "limit", 400)
	if limit <= 0 {
		limit = 400
	}
	if limit > 2000 {
		limit = 2000
	}

	f, err := os.Open(pReal)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)

	var shown []string
	total := 0
	end := off + limit - 1
	for scanner.Scan() {
		total++
		if total >= off && total <= end {
			shown = append(shown, scanner.Text())
		}
	}
	if err := scanner.Err(); err != nil {
		return Result{}, fmt.Errorf("读取 artifact 失败（可能有超长行）：%v", err)
	}
	if total == 0 {
		return Result{Output: fmt.Sprintf("artifact: %s\n行数: 0\n", p), Display: true, Title: "工具全文"}, nil
	}
	if off > total {
		return Result{Output: fmt.Sprintf("artifact: %s\n行数: %d，offset %d 超过末尾\n", p, total, off), Display: true, Title: "工具全文"}, nil
	}
	var b strings.Builder
	showEnd := off + len(shown) - 1
	fmt.Fprintf(&b, "artifact: %s\n行数: %d，显示第 %d-%d 行\n\n", p, total, off, showEnd)
	for i, line := range shown {
		fmt.Fprintf(&b, "%6d\t%s\n", off+i, line)
	}
	if remaining := total - (off + len(shown) - 1); remaining > 0 {
		fmt.Fprintf(&b, "\n…（还有 %d 行，用 offset/limit 继续读取）", remaining)
	}
	return Result{Output: b.String(), Display: true, Title: "工具全文"}, nil
}
