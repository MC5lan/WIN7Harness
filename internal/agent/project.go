package agent

import (
	"regexp"
	"strconv"
	"strings"
)

// 工具输出按类型投影：不同工具的长输出有不同“有用行”，
// 统一按头尾截断会把编译错误的文件:行号、grep 命中文件、测试失败用例切掉。
// 这里先做类型化抽取，再交给 tools.SummarizeToolOutput 做通用兜底。

var (
	compileLocRe = regexp.MustCompile(`(?i)^\s*(?:#\s+)?\S+\.(?:go|rs|py|c|cc|cpp|h|hpp|java|ts|tsx|js):\d+`)
	compileErrRe = regexp.MustCompile(`(?i)(error|undefined|cannot|failed|fatal|panic|not found|no such file|错误|失败|退出码)`)
)

func projectToolOutput(name, raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) < 1000 {
		return raw
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "grep":
		if out := projectGrep(raw); out != "" {
			return out
		}
	case "run_tests":
		if out := projectTestReport(raw); out != "" {
			return out
		}
	case "run_command", "diagnostics":
		if out := projectCompileOutput(raw); out != "" {
			return out
		}
	}
	return raw
}

func projectCompileOutput(raw string) string {
	lines := strings.Split(raw, "\n")
	seen := map[string]bool{}
	keep := make([]string, 0, 80)
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || seen[t] {
			continue
		}
		if strings.HasPrefix(t, "# ") || compileLocRe.MatchString(t) || compileErrRe.MatchString(t) {
			seen[t] = true
			keep = append(keep, ln)
		}
	}
	if len(keep) < 1 {
		return ""
	}
	return clipProjected("【编译/命令摘要：保留错误定位与退出信息】", keep, 80)
}

func projectTestReport(raw string) string {
	lines := strings.Split(raw, "\n")
	keep := make([]string, 0, 100)
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" {
			continue
		}
		lower := strings.ToLower(t)
		if strings.Contains(t, "结果:") || strings.Contains(t, "统计:") ||
			strings.Contains(t, "失败用例") || strings.Contains(t, "FAIL") ||
			strings.Contains(t, "PASS") || strings.HasPrefix(t, "ok ") ||
			strings.Contains(lower, "panic") || strings.Contains(lower, "error") {
			keep = append(keep, ln)
		}
	}
	if len(keep) < 3 {
		return ""
	}
	return clipProjected("【测试报表摘要：保留结果、统计与失败用例】", keep, 100)
}

func projectGrep(raw string) string {
	lines := strings.Split(raw, "\n")
	seen := map[string]bool{}
	keep := make([]string, 0, 120)
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || seen[t] {
			continue
		}
		if strings.Count(t, ":") >= 2 {
			seen[t] = true
			keep = append(keep, ln)
		}
	}
	if len(keep) < 3 {
		return ""
	}
	return clipProjected("【grep 摘要：去重后的命中位置】", keep, 120)
}

func clipProjected(header string, lines []string, max int) string {
	if len(lines) > max {
		head := append([]string(nil), lines[:max]...)
		return header + "\n" + strings.Join(head, "\n") + "\n...（已按类型投影，剩余 " + strconv.Itoa(len(lines)-max) + " 行省略）"
	}
	return header + "\n" + strings.Join(lines, "\n")
}
