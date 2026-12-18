package tools

import (
	"fmt"
	"strings"

	"win7harness/internal/core"
)

// 长期记忆：项目级 <工作区>/.harness/memory.md + 用户级 <本机数据目录>/user-memory.md。
//
// 与上下文里的临时笔记不同，这里的条目会跨会话保留，并在每次启动时
// 以摘要形式注入系统提示。写入门槛必须高——记错一条，后面每个会话都会被它带偏。

func init() {
	register(Tool{
		Name: "memory_save",
		Desc: "把下次还会用到的事实写进长期记忆。scope=project（默认）写入当前工作区 .harness/memory.md；" +
			"scope=user 写入用户级记忆（跨会话/跨工作区共享），适合用户偏好、长期约定、跨项目事实。" +
			"适合：构建/测试命令、目录约定、外部服务地址、反复踩过的坑及其解法。" +
			"不适合：一次性的临时信息（本次改了哪个文件、某个会话的中间结论）、从代码里随时能读到的内容、密钥/密码/令牌。",
		Schema: `{
  "type":"object",
  "properties":{
    "text":{"type":"string","description":"一条记忆，写成一句可独立理解的陈述，如：构建用 GOOS=windows GOARCH=386 ./build.sh，产物在 output/"},
    "tag":{"type":"string","description":"分类标签，如 build / test / env / gotcha / pref，默认 note"},
    "scope":{"type":"string","enum":["project","user"],"description":"project（默认）仅当前项目；user 跨会话与工作区共享"}
  },
  "required":["text"]
}`,
		Run: runMemorySave,
	})
	register(Tool{
		Name: "memory_search",
		Desc: "在长期记忆里按关键词检索，返回命中的条目。动手前先查一下，避免重复踩坑或重复问用户；" +
			"默认同时检索用户级与项目级记忆，可用 scope 限定。",
		Schema: `{
  "type":"object",
  "properties":{
    "query":{"type":"string","description":"关键词，多个用空格分隔；全部命中优先，未全中时按部分命中返回"},
    "limit":{"type":"integer","description":"最多返回条数，默认 10"},
    "scope":{"type":"string","enum":["all","project","user"],"description":"检索范围：all（默认）、project 或 user"}
  },
  "required":["query"]
}`,
		Run: runMemorySearch,
	})
	register(Tool{
		Name: "memory_list",
		Desc: "列出长期记忆的条目（按时间倒序）。默认同时列出用户级与项目级记忆，可用 scope 限定。",
		Schema: `{
  "type":"object",
  "properties":{
    "limit":{"type":"integer","description":"最多返回条数，默认 50"},
    "scope":{"type":"string","enum":["all","project","user"],"description":"列出范围：all（默认）、project 或 user"}
  }
}`,
		Run: runMemoryList,
	})
}

func memoryScopeFromArgs(args map[string]interface{}, def string) (string, error) {
	raw := strings.TrimSpace(Get(args, "scope"))
	if raw == "" {
		return def, nil
	}
	sc := core.NormalizeMemoryScope(raw)
	if sc == "" {
		return "", fmt.Errorf("scope 只能是 all、project 或 user")
	}
	return sc, nil
}

func memoryScopeTitle(scope string) string {
	switch core.NormalizeMemoryScope(scope) {
	case core.MemoryScopeUser:
		return "用户级长期记忆"
	case core.MemoryScopeProject:
		return "项目长期记忆"
	default:
		return "长期记忆"
	}
}

func memoryEntryPrefix(e core.MemEntry) string {
	label := core.MemoryScopeLabel(e.Scope)
	if label == "" {
		label = "项目"
	}
	prefix := "[" + label + "]"
	if e.Tag != "" {
		prefix += "[" + e.Tag + "]"
	}
	return prefix
}

func runMemorySave(ctx *Context, args map[string]interface{}) (Result, error) {
	text := strings.TrimSpace(Get(args, "text"))
	if text == "" {
		return Result{}, fmt.Errorf("text 不能为空")
	}
	if len([]rune(text)) > 400 {
		return Result{}, fmt.Errorf("单条记忆请控制在 400 字以内（当前 %d 字），过长的内容更适合写进 AGENTS.md", len([]rune(text)))
	}
	scope, err := memoryScopeFromArgs(args, core.MemoryScopeProject)
	if err != nil {
		return Result{}, err
	}
	if scope != core.MemoryScopeProject && scope != core.MemoryScopeUser {
		return Result{}, fmt.Errorf("scope 只能是 project 或 user")
	}
	tag := strings.TrimSpace(Get(args, "tag"))
	if tag == "" {
		tag = "note"
	}
	path, err := core.MemoryScopePath(scope, ctx.WorkDir)
	if err != nil {
		return Result{}, err
	}
	if _, err := core.AppendMemoryScoped(scope, ctx.WorkDir, tag, text); err != nil {
		return Result{}, err
	}
	// 去重提示：同一句话重复写入会让摘要被同类条目占满。
	dups := 0
	if hits, herr := core.SearchMemories(scope, ctx.WorkDir, strings.Fields(text), 20); herr == nil {
		for _, e := range hits {
			if strings.TrimSpace(e.Text) == strings.TrimSpace(text) {
				dups++
			}
		}
	}
	label := "项目记忆"
	if scope == core.MemoryScopeUser {
		label = "用户级长期记忆（跨会话/跨工作区共享）"
	}
	out := "已写入" + label + "：" + text + "\n文件：" + path
	if dups > 1 {
		out += fmt.Sprintf("\n注意：记忆里已有 %d 条相同内容，后续可考虑在「记忆」设置页合并或删除。", dups)
	}
	return Result{Output: out}, nil
}

func runMemorySearch(ctx *Context, args map[string]interface{}) (Result, error) {
	query := strings.TrimSpace(Get(args, "query"))
	if query == "" {
		return Result{}, fmt.Errorf("query 不能为空")
	}
	scope, err := memoryScopeFromArgs(args, core.MemoryScopeAll)
	if err != nil {
		return Result{}, err
	}
	limit := GetInt(args, "limit", 10)
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	hits, err := core.SearchMemories(scope, ctx.WorkDir, strings.Fields(query), limit)
	if err != nil {
		return Result{}, err
	}
	if len(hits) == 0 {
		return Result{Output: memoryScopeTitle(scope) + "里没有匹配「" + query + "」的条目。相关事实可考虑用 memory_save 记下来。"}, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "命中 %d 条%s：\n", len(hits), memoryScopeTitle(scope))
	for _, e := range hits {
		fmt.Fprintf(&b, "- %s %s", memoryEntryPrefix(e), e.Text)
		if e.At != "" {
			fmt.Fprintf(&b, "  （%s）", e.At)
		}
		b.WriteString("\n")
	}
	return Result{Output: strings.TrimRight(b.String(), "\n")}, nil
}

func runMemoryList(ctx *Context, args map[string]interface{}) (Result, error) {
	scope, err := memoryScopeFromArgs(args, core.MemoryScopeAll)
	if err != nil {
		return Result{}, err
	}
	limit := GetInt(args, "limit", 50)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	entries, err := core.LoadMemories(scope, ctx.WorkDir)
	if err != nil {
		return Result{}, err
	}
	if len(entries) == 0 {
		return Result{Output: memoryScopeTitle(scope) + "还没有任何条目。"}, nil
	}
	total := len(entries)
	if len(entries) > limit {
		entries = entries[:limit]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "共 %d 条%s（显示最近 %d 条）：\n", total, memoryScopeTitle(scope), len(entries))
	for i, e := range entries {
		fmt.Fprintf(&b, "%d. %s %s\n", i+1, memoryEntryPrefix(e), e.Text)
	}
	return Result{Output: strings.TrimRight(b.String(), "\n")}, nil
}
