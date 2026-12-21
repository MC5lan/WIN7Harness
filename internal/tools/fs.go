package tools

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
	"win7harness/internal/session"

	"win7harness/internal/core"
	"win7harness/internal/coreutil"
)

// snapshotFile 按当前工具调用的会话归属保存快照；没有会话 ID 时回落到全局值。
func snapshotFile(ctx *Context, p string) error {
	if ctx != nil {
		if sid := strings.TrimSpace(ctx.SessionID); sid != "" {
			return session.SnapshotFileFor(sid, p)
		}
	}
	return session.SnapshotFile(p)
}

func init() {
	register(Tool{
		Name: "read_file",
		Desc: "读取文本文件内容（也支持直接提取 .docx / .doc / .pptx / .vsdx / .pdf 文本，以及 .xlsx / .xls 表格数据；加密 PDF 可传 password）。返回带行号的文本，便于后续精确编辑。大文件请用 offset/limit 分页读取。",
		Schema: `{
  "type":"object",
  "properties":{
    "path":{"type":"string","description":"文件路径，相对工作目录或绝对路径"},
    "offset":{"type":"integer","description":"起始行号（从 1 开始），默认 1"},
    "limit":{"type":"integer","description":"最多读取行数，默认 800"},
    "password":{"type":"string","description":"可选：加密 PDF 的打开密码（用户密码或 owner 密码，仅本次调用在内存中使用，不落盘、不写日志）"}
  },
  "required":["path"]
}`,
		Run: runReadFile,
	})

	register(Tool{
		Name: "write_file",
		Desc: "创建或完整覆盖写入一个文本文件（自动创建父目录）。修改已有文件请优先用 edit_file，避免覆盖他人改动。",
		Schema: `{
  "type":"object",
  "properties":{
    "path":{"type":"string","description":"文件路径"},
    "content":{"type":"string","description":"完整文件内容"}
  },
  "required":["path","content"]
}`,
		Run: runWriteFile,
	})

	register(Tool{
		Name: "edit_file",
		Desc: "在文件中精确替换一段文本（old_string 必须在文件中唯一出现）。这是修改已有文件的首选方式。",
		Schema: `{
  "type":"object",
  "properties":{
    "path":{"type":"string","description":"文件路径"},
    "old_string":{"type":"string","description":"要被替换的原文（需唯一）"},
    "new_string":{"type":"string","description":"替换后的新内容，传空字符串表示删除"}
  },
  "required":["path","old_string","new_string"]
}`,
		Run: runEditFile,
	})

	register(Tool{
		Name: "list_dir",
		Desc: "列出目录内容（含子目录一层）。返回名称、类型与大小。",
		Schema: `{
  "type":"object",
  "properties":{
    "path":{"type":"string","description":"目录路径，默认工作目录"},
    "depth":{"type":"integer","description":"递归深度，默认 1，最大 3"}
  }
}`,
		Run: runListDir,
	})

	register(Tool{
		Name: "glob",
		Desc: "按通配符查找文件，如 **/*.go、src/**/*.tsx。返回匹配的文件路径列表。",
		Schema: `{
  "type":"object",
  "properties":{
    "pattern":{"type":"string","description":"通配符模式，支持 * 与 **"},
    "path":{"type":"string","description":"搜索根目录，默认工作目录"}
  },
  "required":["pattern"]
}`,
		Run: runGlob,
	})

	register(Tool{
		Name: "grep",
		Desc: "在目录中按正则搜索文件内容，返回 文件:行号:内容。用于快速定位代码。",
		Schema: `{
  "type":"object",
  "properties":{
    "pattern":{"type":"string","description":"正则表达式"},
    "path":{"type":"string","description":"搜索根目录，默认工作目录"},
    "include":{"type":"string","description":"只搜索匹配的文件名通配符，如 *.go，默认全部文本文件"},
    "max_results":{"type":"integer","description":"最多返回条数，默认 80"}
  },
  "required":["pattern"]
}`,
		Run: runGrep,
	})

	register(Tool{
		Name: "delete_path",
		Desc: "删除文件或空目录。删除前会请求用户确认，属于危险操作。",
		Schema: `{
  "type":"object",
  "properties":{
    "path":{"type":"string","description":"要删除的路径"}
  },
  "required":["path"]
}`,
		Run: runDelete,
	})

	register(Tool{
		Name: "todo_write",
		Desc: "维护当前任务清单（规划/进度）。传入完整清单会整体替换旧清单，用于让用户看到你的执行计划。",
		Schema: `{
  "type":"object",
  "properties":{
    "items":{
      "type":"array",
      "description":"任务清单，按顺序",
      "items":{
        "type":"object",
        "properties":{
          "text":{"type":"string"},
          "status":{"type":"string","enum":["pending","doing","done"]}
        },
        "required":["text","status"]
      }
    }
  },
  "required":["items"]
}`,
		Run: runTodoWrite,
	})
}

func runReadFile(ctx *Context, args map[string]interface{}) (Result, error) {
	p := core.ResolvePath(ctx.WorkDir, Get(args, "path"))
	if err := core.ValidateWindowsPathSyntax(p); err != nil {
		return Result{}, err
	}
	if err := guardRead(ctx, p, "读取"); err != nil {
		return Result{}, err
	}
	st, err := os.Stat(p)
	if err != nil {
		return Result{}, fmt.Errorf("文件不存在: %s", p)
	}
	if st.IsDir() {
		return Result{}, fmt.Errorf("%s 是目录，请用 list_dir", p)
	}
	ext := strings.ToLower(filepath.Ext(p))
	var text, label string
	switch ext {
	case ".xlsx", ".xls":
		tbl, sheets, terr := coreutil.LoadTableSheet(p, "")
		if terr != nil {
			return Result{}, terr
		}
		text = tbl.TSV()
		label = fmt.Sprintf("%s 表格数据（工作表：%s；只读值，不计算公式）", strings.TrimPrefix(ext, "."), strings.Join(sheets, " / "))
	case ".pdf":
		if st.Size() > 25<<20 {
			return Result{}, fmt.Errorf("PDF 文件过大（%s），上限 25 MB", core.HumanSize(st.Size()))
		}
		raw, rerr := os.ReadFile(p)
		if rerr != nil {
			return Result{}, rerr
		}
		text, err = coreutil.ExtractPDFTextWithPassword(raw, Get(args, "password"))
		if err != nil {
			return Result{}, err
		}
		if strings.TrimSpace(text) == "" {
			text = "（未提取到文本：可能是扫描件或纯图片 PDF，需要 OCR）"
		}
		label = "PDF 文本层提取；扫描件需要 OCR"
	case ".docx", ".doc", ".pptx", ".vsdx":
		if st.Size() > 16<<20 {
			return Result{}, fmt.Errorf("Office 文件过大（%s），超过 16 MB 上限", core.HumanSize(st.Size()))
		}
		raw, rerr := os.ReadFile(p)
		if rerr != nil {
			return Result{}, rerr
		}
		switch ext {
		case ".docx":
			text, err = coreutil.ExtractDOCXText(raw)
			label = "DOCX 提取正文；编辑或生成请用 word_doc 工具"
		case ".doc":
			text, err = coreutil.ExtractDOCText(raw)
			label = "DOC（Word 97-2003）文本提取；编辑或生成请用 word_doc 工具"
		case ".pptx":
			text, err = coreutil.ExtractPPTXText(raw)
			label = "PPTX 提取文本"
		case ".vsdx":
			text, err = coreutil.ExtractVSDXText(raw)
			label = "Visio VSDX 提取结构；修改或画图请用 visio_draw 工具"
		}
		if err != nil {
			return Result{}, err
		}
	default:
		if st.Size() > 8<<20 {
			return Result{}, fmt.Errorf("文件过大（%s），请用 offset/limit 分段读取", core.HumanSize(st.Size()))
		}
		t, meta, rerr := readTextFile(p)
		if rerr != nil {
			if errors.Is(rerr, errBinaryText) {
				return Result{}, fmt.Errorf("%s 看起来是二进制文件，read_file 只读取文本；如需查看请用系统工具打开", filepath.Base(p))
			}
			return Result{}, rerr
		}
		text = t
		label = meta.label()
		// 记录完整文件的读取基线（不是 offset/limit 切片）：
		// 后续 write/edit/patch 用它判断“模型读到之后文件是否被外部改过”。
		noteRead(ctx, p)
	}
	// 展示层统一用 LF：模型不需要看到 \r，edit_file 的 old_string 也就能直接用 \n。
	text = normalizeForMatch(text)
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	offset := GetInt(args, "offset", 1)
	if offset < 1 {
		offset = 1
	}
	limit := GetInt(args, "limit", 800)
	if limit <= 0 {
		limit = 800
	}
	if limit > 4000 {
		limit = 4000
	}

	var b strings.Builder
	total := len(lines)
	printed := 0
	for i, line := range lines {
		n := i + 1
		if n < offset {
			continue
		}
		if printed >= limit {
			continue
		}
		fmt.Fprintf(&b, "%5d  %s\n", n, line)
		printed++
	}
	if total == 0 {
		return Result{Output: "（空文件）"}, nil
	}
	var header string
	if printed == 0 {
		header = fmt.Sprintf("%s（%s；共 %d 行，offset=%d 超出范围，未显示任何内容）\n", filepath.Base(p), label, total, offset)
	} else {
		header = fmt.Sprintf("%s（%s；共 %d 行，显示第 %d-%d 行）\n", filepath.Base(p), label, total, offset, offset+printed-1)
	}
	out := header + b.String()
	if offset+printed <= total {
		out += fmt.Sprintf("\n... 还有 %d 行未显示，可用 offset=%d 继续读取\n", total-(offset+printed-1), offset+printed)
	}
	return Result{Output: out}, nil
}

// guardUNC 在访问 UNC 网络路径前要求用户确认。
// 必须在任何 os.Stat/ReadDir/EvalSymlinks 之前调用：Windows 在建立 SMB
// 连接时就会发起认证，等弹确认框时凭据已经可能泄露。
func guardUNC(ctx *Context, p, action string) error {
	if !core.IsUNCPath(p) {
		return nil
	}
	if cfg := core.Get(); cfg != nil && isTrustedUNC(p, cfg.TrustedUNC) {
		return nil
	}
	if ctx.Confirm == nil {
		return fmt.Errorf("%s 指向 UNC 网络路径，当前没有确认通道（子代理/无人值守），已拒绝：%s", action, p)
	}
	if !ctx.Confirm("访问 UNC 网络路径", fmt.Sprintf("%s 指向网络共享：\n%s\n\n访问可能触发 SMB/NTLM 认证，是否继续？", action, p)) {
		return fmt.Errorf("用户拒绝%s UNC 路径 %s", action, p)
	}
	return nil
}

func isTrustedUNC(p string, prefixes []string) bool {
	norm := strings.ToLower(strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(p), "/", `\`), `\`))
	for _, raw := range prefixes {
		pre := strings.ToLower(strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(raw), "/", `\`), `\`))
		if pre == "" || !core.IsUNCPath(pre) {
			continue
		}
		if norm == pre || strings.HasPrefix(norm, pre+`\`) {
			return true
		}
	}
	return false
}

// guardEscapes 在路径越出工作区时请求用户确认。
// 没有确认回调（如子代理、无人值守）就拒绝，避免 agent 用 ../ 静默改到工作区之外。
func guardEscapes(ctx *Context, p, action string) error {
	if err := guardUNC(ctx, p, action); err != nil {
		return err
	}
	if !core.EscapesWorkDir(ctx.WorkDir, p) {
		return nil
	}
	if ctx.Confirm == nil {
		return fmt.Errorf("%s 指向工作区之外，需用户确认：%s", action, p)
	}
	if !ctx.Confirm("工作区之外的路径", fmt.Sprintf("%s 指向工作区之外：\n%s\n是否继续？", action, p)) {
		return fmt.Errorf("用户拒绝%s工作区之外的 %s", action, p)
	}
	return nil
}

// guardRead 是守住读路径的越界防线（与写路径对称）。
// 读外部路径在交互场景下属于正常需求（用户自己说“读一下 C:\x”），
// 所以能弹确认就弹；无回调（子代理/无人值守）时拒绝——
// “模型被网页注入后读 ~/.ssh/config 再发出去”的链路由此截断。
func guardRead(ctx *Context, p, action string) error {
	if err := guardUNC(ctx, p, action); err != nil {
		return err
	}
	if !core.EscapesWorkDir(ctx.WorkDir, p) {
		return nil
	}
	if ctx.Confirm == nil {
		return fmt.Errorf("%s 指向工作区之外，需用户确认：%s", action, p)
	}
	if !ctx.Confirm("读取工作区外的路径", fmt.Sprintf("%s 指向工作区之外：\n%s\n是否继续？", action, p)) {
		return fmt.Errorf("用户拒绝%s工作区之外的 %s", action, p)
	}
	return nil
}

func runWriteFile(ctx *Context, args map[string]interface{}) (Result, error) {
	p := core.ResolvePath(ctx.WorkDir, Get(args, "path"))
	if err := core.ValidateWindowsPathSyntax(p); err != nil {
		return Result{}, err
	}
	content := Get(args, "content")
	// 先过 UNC/越界守卫，再查系统目录/大小写冲突：后两者都会 Stat/ReadDir，
	// UNC 路径会在确认之前就建立 SMB 连接，必须排在用户确认之后。
	if err := guardEscapes(ctx, p, "写入"); err != nil {
		return Result{}, err
	}
	if core.IsForbiddenPath(p) {
		return Result{}, fmt.Errorf("拒绝写入系统保护目录: %s", p)
	}
	if other, ok := core.CaseInsensitiveCollision(p); ok {
		return Result{}, fmt.Errorf("目标与已有文件仅大小写不同：%s 已存在；请改用原大小写，避免 Windows 上覆盖", other)
	}
	if err := guardStale(ctx, p, "覆盖写入"); err != nil {
		return Result{}, err
	}
	existed := false
	oldText := ""
	meta := defaultTextMeta(p)
	if st, err := os.Stat(p); err == nil {
		existed = true
		if st.IsDir() {
			return Result{}, fmt.Errorf("%s 是目录", p)
		}
		if st.Size() > 4<<20 && len(content) < int(st.Size())/4 {
			// 大文件被极小内容覆盖，视为危险操作
			if ctx.Confirm == nil {
				return Result{}, fmt.Errorf("覆盖大文件需要用户确认，但当前没有确认通道（子代理/无人值守）：%s", p)
			}
			if !ctx.Confirm("覆盖大文件", fmt.Sprintf("%s 现有 %s，新内容仅 %s，是否覆盖？",
				filepath.Base(p), core.HumanSize(st.Size()), core.HumanSize(int64(len(content))))) {
				return Result{}, fmt.Errorf("用户拒绝覆盖 %s", p)
			}
		}
		if oldData, rerr := os.ReadFile(p); rerr == nil {
			decoded, oldMeta, derr := decodeTextBytes(oldData)
			if derr == nil {
				oldText = decoded
				// 已有文件保留原编码/EOL；覆盖写入不能把 GBK 老项目悄悄改成 UTF-8。
				meta = oldMeta
				if !confirmDiff(ctx, p, normalizeForMatch(oldText), normalizeForMatch(content), "覆盖写入") {
					return Result{}, fmt.Errorf("用户取消了写入: %s", p)
				}
			} else if !confirmDiff(ctx, p, string(oldData), content, "覆盖写入") {
				return Result{}, fmt.Errorf("用户取消了写入: %s", p)
			}
		}
	}
	// 差异确认可能停留很久；写盘前再查一次，堵住“读完之后又被外部改”的窗口。
	if err := guardStale(ctx, p, "覆盖写入"); err != nil {
		return Result{}, err
	}
	// 新建 .txt/.md/.log 时 EOL 留空，表示跟随写入内容：
	// 模型给 LF 就写 LF，给 CRLF 就写 CRLF，不强行改成 Windows 风格。
	if meta.EOL == "" {
		meta.EOL = detectEOL(normalizeForMatch(content))
	}
	// 先编码再快照：如果新内容无法用原编码表示（例如往 GBK 文件里塞 emoji），
	// 应该在动文件之前就失败，而不是留下一条无用的快照。
	data, err := encodeText(content, meta)
	if err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return Result{}, err
	}
	// 写前快照失败不写：快照是唯一的后悔药，吞掉它再写等于裸奔。
	if err := snapshotFile(ctx, p); err != nil {
		return Result{}, fmt.Errorf("写前快照失败：%v——已中止（未写文件）", err)
	}
	if err := core.WriteFileAtomic(p, data, 0o644); err != nil {
		// 写失败：原子写保证原文件没被动过，把这条快照撤掉，别污染 /undo 栈
		session.DiscardLastSnapshot()
		return Result{}, fmt.Errorf("写入失败（原文件未改动）：%v", err)
	}
	verb := "创建"
	if existed {
		verb = "更新"
	}
	lines := strings.Count(normalizeForMatch(content), "\n") + 1
	detail := ""
	if existed && strings.TrimSpace(oldText) != "" {
		detail = clipForTool(core.UnifiedDiff(normalizeForMatch(oldText), normalizeForMatch(content), p, 2), 12000)
	}
	// 写成功后刷新基线：同一会话里连续写同一文件不应再被自己刚写的内容判 stale。
	noteRead(ctx, p)
	return Result{
		Output: fmt.Sprintf("已%s %s（%d 字节，%d 行，%s）", verb, p, len(data), lines, meta.label()),
		Detail: detail,
	}, nil
}

func runEditFile(ctx *Context, args map[string]interface{}) (Result, error) {
	p := core.ResolvePath(ctx.WorkDir, Get(args, "path"))
	if err := core.ValidateWindowsPathSyntax(p); err != nil {
		return Result{}, err
	}
	oldStr := Get(args, "old_string")
	newStr := Get(args, "new_string")
	if oldStr == "" {
		return Result{}, fmt.Errorf("old_string 不能为空")
	}
	if err := guardEscapes(ctx, p, "修改"); err != nil {
		return Result{}, err
	}
	if core.IsForbiddenPath(p) {
		return Result{}, fmt.Errorf("拒绝修改系统保护目录: %s", p)
	}
	if err := guardStale(ctx, p, "修改"); err != nil {
		return Result{}, err
	}
	text, meta, err := readTextFile(p)
	if err != nil {
		if errors.Is(err, errBinaryText) {
			return Result{}, fmt.Errorf("%s 是二进制文件，edit_file 只支持文本", filepath.Base(p))
		}
		return Result{}, fmt.Errorf("读取失败: %v", err)
	}
	// 统一按 LF 匹配：GBK 文件能读，CRLF 文件也不用模型在 old_string 里带 \r。
	normText := normalizeForMatch(text)
	oldNorm := normalizeForMatch(oldStr)
	newNorm := normalizeForMatch(newStr)
	if oldNorm == "" {
		return Result{}, fmt.Errorf("old_string 归一化后为空")
	}
	n := strings.Count(normText, oldNorm)
	if n == 0 {
		return Result{}, fmt.Errorf("未在 %s 中找到待替换内容（文件编码 %s，换行 %s），请先用 read_file 确认原文",
			filepath.Base(p), meta.Enc, meta.label())
	}
	if n > 1 {
		return Result{}, fmt.Errorf("待替换内容出现了 %d 次，不唯一。请提供更多上下文使其唯一", n)
	}
	updated := strings.Replace(normText, oldNorm, newNorm, 1)
	if !confirmDiff(ctx, p, normText, updated, "修改") {
		return Result{}, fmt.Errorf("用户取消了修改: %s", p)
	}
	// 差异确认期间外部还可能改文件；写前再查一次。
	if err := guardStale(ctx, p, "修改"); err != nil {
		return Result{}, err
	}
	data, err := encodeText(updated, meta)
	if err != nil {
		return Result{}, err
	}
	// 写前快照失败不写：快照是唯一的后悔药。
	if err := snapshotFile(ctx, p); err != nil {
		return Result{}, fmt.Errorf("写前快照失败：%v——已中止（未改文件）", err)
	}
	if err := core.WriteFileAtomic(p, data, 0o644); err != nil {
		session.DiscardLastSnapshot()
		return Result{}, fmt.Errorf("写入失败（原文件未改动）：%v", err)
	}
	noteRead(ctx, p)
	return Result{
		Output: fmt.Sprintf("已修改 %s（%d 字节 → %d 字节，保留 %s）", p, len(text), len(updated), meta.label()),
		Detail: clipForTool(core.UnifiedDiff(normText, updated, p, 2), 12000),
	}, nil
}

func runListDir(ctx *Context, args map[string]interface{}) (Result, error) {
	p := core.ResolvePath(ctx.WorkDir, Get(args, "path"))
	if err := core.ValidateWindowsPathSyntax(p); err != nil {
		return Result{}, err
	}
	// list_dir 本身有 depth<=3 与 400 项上限，列一层用户目录是安全且有意义的，
	// 不做 guardSearchRoot 的“根目录拒绝”——那是给 glob/grep 递归扫描用的。
	if err := guardRead(ctx, p, "列目录"); err != nil {
		return Result{}, err
	}
	depth := GetInt(args, "depth", 1)
	if depth < 1 {
		depth = 1
	}
	if depth > 3 {
		depth = 3
	}
	var b strings.Builder
	count := 0
	var totalDirs int
	var walk func(dir string, d int, prefix string)
	walk = func(dir string, d int, prefix string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			fmt.Fprintf(&b, "%s[无法读取: %v]\n", prefix, err)
			return
		}
		totalDirs += len(entries)
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].IsDir() != entries[j].IsDir() {
				return entries[i].IsDir()
			}
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})
		for _, e := range entries {
			if count > 400 {
				return
			}
			count++
			info, _ := e.Info()
			size := int64(0)
			if info != nil {
				size = info.Size()
			}
			mark := ""
			if e.IsDir() {
				mark = "/"
			}
			line := prefix + e.Name() + mark
			if !e.IsDir() {
				line += "  " + core.HumanSize(size)
			}
			b.WriteString(line + "\n")
			if e.IsDir() && d < depth && !strings.HasPrefix(e.Name(), ".") && e.Name() != "node_modules" {
				walk(filepath.Join(dir, e.Name()), d+1, prefix+"  ")
			}
		}
	}
	walk(p, 1, "")
	if count == 0 {
		return Result{Output: "（空目录）"}, nil
	}
	note := ""
	if totalDirs > 400 {
		note = fmt.Sprintf("\n…（仅前 400 项，共约 %d 项；用更深的子路径缩小范围）", totalDirs)
	}
	return Result{Output: fmt.Sprintf("%s\n%s%s", p, b.String(), note)}, nil
}

// 递归检索的硬上限：老机器/杀软环境下，扫 C:\Users 这种目录几分钟都跑不完。
// 宁可给模型一句“缩小范围”，也不要让用户以为程序卡死。
const (
	walkMaxEntries  = 20000
	walkMaxDuration = 8 * time.Second
)

var errWalkBudget = errors.New("walk budget reached")

// walkSkipDirs 是递归检索时跳过的目录名（小写比较）。
// 系统目录与依赖目录里的内容不是项目代码，扫它们只会烧时间和内存。
var walkSkipDirs = map[string]bool{
	".git": true, ".svn": true, ".hg": true,
	"node_modules": true, "vendor": true, "__pycache__": true, ".venv": true,
	"dist": true, "$recycle.bin": true, "system volume information": true,
	"appdata": true, "windows": true, "program files": true,
	"program files (x86)": true, "programdata": true,
}

// guardSearchRoot 拒绝在盘符根、C:\Users、Windows、ProgramData 等目录做递归搜索。
// 这些目录动辄几十万文件，既费时间又费 token；让模型直接把 path 指到项目目录。
func guardSearchRoot(root string) error {
	clean := filepath.Clean(root)
	vol := filepath.VolumeName(clean)
	if vol != "" && strings.EqualFold(clean, filepath.Clean(vol+`\`)) {
		return fmt.Errorf("拒绝在盘符根目录 %s 做递归检索：请把 path 指到具体项目目录", root)
	}
	low := strings.ToLower(clean)
	for _, p := range []string{`c:\users`, `c:\windows`, `c:\program files`, `c:\program files (x86)`, `c:\programdata`} {
		if low == p {
			return fmt.Errorf("拒绝在系统/用户根目录 %s 做递归检索：会遍历数万文件并卡住界面。请把 path 指到具体项目目录，或改用 skill_list / 已知路径", root)
		}
	}
	for _, env := range []string{os.Getenv("USERPROFILE"), os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")} {
		if env != "" && strings.EqualFold(clean, filepath.Clean(env)) {
			return fmt.Errorf("拒绝在用户数据根目录 %s 做递归检索：请缩小到具体项目/技能目录", root)
		}
	}
	return nil
}

func skipWalkDir(name string, path, root string) bool {
	return path != root && walkSkipDirs[strings.ToLower(name)]
}

func runGlob(ctx *Context, args map[string]interface{}) (Result, error) {
	pattern := Get(args, "pattern")
	root := core.ResolvePath(ctx.WorkDir, Get(args, "path"))
	if err := core.ValidateWindowsPathSyntax(root); err != nil {
		return Result{}, err
	}
	if root == "" {
		root = ctx.WorkDir
	}
	if err := guardSearchRoot(root); err != nil {
		return Result{}, err
	}
	if err := guardRead(ctx, root, "检索"); err != nil {
		return Result{}, err
	}
	var matches []string
	hasSep := strings.Contains(pattern, "/")
	var re *regexp.Regexp
	if hasSep {
		re = regexp.MustCompile(globToRegex(pattern))
	}
	entries := 0
	truncated := false
	deadline := time.Now().Add(walkMaxDuration)
	_ = filepath.Walk(root, func(path string, info fs.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if ctx.Ctx != nil && ctx.Ctx.Err() != nil {
			truncated = true
			return errWalkBudget
		}
		entries++
		if entries > walkMaxEntries || time.Now().After(deadline) {
			truncated = true
			return errWalkBudget
		}
		if info.IsDir() {
			if skipWalkDir(info.Name(), path, root) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		ok := false
		if re != nil {
			ok = re.MatchString(rel)
		} else {
			ok, _ = filepath.Match(pattern, info.Name())
		}
		if ok {
			matches = append(matches, rel)
			if len(matches) >= 300 {
				truncated = true
				return errWalkBudget
			}
		}
		return nil
	})
	sort.Strings(matches)
	note := ""
	if truncated {
		note = fmt.Sprintf("\n…扫描 %d 项后停止（上限 %d 项 / %s）；请把 path 缩小到具体目录，或用更精确的 pattern。",
			entries, walkMaxEntries, walkMaxDuration)
	}
	if len(matches) == 0 {
		return Result{Output: fmt.Sprintf("未找到匹配 %s 的文件（扫描 %d 项）%s", pattern, entries, note)}, nil
	}
	return Result{Output: fmt.Sprintf("匹配 %d 个文件（扫描 %d 项）：\n%s%s", len(matches), entries, strings.Join(matches, "\n"), note)}, nil
}

func globToRegex(glob string) string {
	var b strings.Builder
	b.WriteString("^")
	g := strings.ReplaceAll(glob, "\\", "/")
	for i := 0; i < len(g); i++ {
		c := g[i]
		switch c {
		case '*':
			if i+1 < len(g) && g[i+1] == '*' {
				b.WriteString(".*")
				i++
				if i+1 < len(g) && g[i+1] == '/' {
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '.':
			b.WriteString("\\.")
		default:
			if strings.ContainsRune(`+()[]{}^$|`, rune(c)) {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
		}
	}
	b.WriteString("$")
	return b.String()
}

func runGrep(ctx *Context, args map[string]interface{}) (Result, error) {
	pattern := Get(args, "pattern")
	root := core.ResolvePath(ctx.WorkDir, Get(args, "path"))
	if err := core.ValidateWindowsPathSyntax(root); err != nil {
		return Result{}, err
	}
	if err := guardSearchRoot(root); err != nil {
		return Result{}, err
	}
	if err := guardRead(ctx, root, "检索"); err != nil {
		return Result{}, err
	}
	include := Get(args, "include")
	maxResults := GetInt(args, "max_results", 80)
	if maxResults <= 0 {
		maxResults = 80
	}
	if maxResults > 1000 {
		// 上限不是“性能建议”：模型传 1e8 时下面的切片会吃掉 32 位进程地址空间。
		maxResults = 1000
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return Result{}, fmt.Errorf("正则非法: %v", err)
	}
	var out []string
	fileCount := 0
	entries := 0
	totalBytes := int64(0)
	truncated := false
	deadline := time.Now().Add(walkMaxDuration)
	_ = filepath.Walk(root, func(path string, info fs.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if ctx.Ctx != nil && ctx.Ctx.Err() != nil {
			truncated = true
			return errWalkBudget
		}
		entries++
		if entries > walkMaxEntries || time.Now().After(deadline) || fileCount >= 5000 {
			truncated = true
			return errWalkBudget
		}
		if info.IsDir() {
			if skipWalkDir(info.Name(), path, root) {
				return filepath.SkipDir
			}
			return nil
		}
		// filepath.Walk 不跟随符号链接目录，但符号链接文件会以 ModeSymlink 出现；
		// 直接 ReadFile 会跟随到工作区外（例如 .ssh/id_rsa）。统一跳过。
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if info.Size() > 2<<20 {
			return nil
		}
		if include != "" {
			if ok, _ := filepath.Match(include, info.Name()); !ok {
				return nil
			}
		}
		if !isTextFile(info.Name()) {
			return nil
		}
		fileCount++
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		totalBytes += int64(len(data))
		if totalBytes > 32<<20 {
			truncated = true
			return errWalkBudget
		}
		rel, _ := filepath.Rel(root, path)
		lines := strings.Split(string(data), "\n")
		for i, ln := range lines {
			if re.MatchString(ln) {
				trim := strings.TrimSpace(ln)
				if r := []rune(trim); len(r) > 240 {
					trim = string(r[:240]) + "…"
				}
				out = append(out, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(rel), i+1, trim))
				if len(out) >= maxResults {
					truncated = true
					return errWalkBudget
				}
			}
		}
		return nil
	})
	note := ""
	if truncated {
		note = fmt.Sprintf("\n…扫描 %d 项 / %d 个文件后停止；请缩小 path 或加 include 过滤。", entries, fileCount)
	}
	if len(out) == 0 {
		return Result{Output: fmt.Sprintf("在 %d 个文件中未匹配到 %s%s", fileCount, pattern, note)}, nil
	}
	return Result{Output: strings.Join(out, "\n") + note}, nil
}

func isTextFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".go", ".py", ".js", ".ts", ".tsx", ".jsx", ".c", ".h", ".cpp", ".hpp", ".cs",
		".java", ".kt", ".rs", ".rb", ".php", ".swift", ".m", ".mm", ".sh", ".bat", ".cmd",
		".ps1", ".sql", ".json", ".yaml", ".yml", ".toml", ".ini", ".cfg", ".conf", ".md",
		".txt", ".html", ".htm", ".css", ".scss", ".less", ".xml", ".vue", ".svelte",
		".gitignore", ".env", ".mod", ".sum", ".gradle", ".properties", ".log", ".csv":
		return true
	}
	return ext == ""
}

func runDelete(ctx *Context, args map[string]interface{}) (Result, error) {
	p := core.ResolvePath(ctx.WorkDir, Get(args, "path"))
	if err := core.ValidateWindowsPathSyntax(p); err != nil {
		return Result{}, err
	}
	if err := guardEscapes(ctx, p, "删除"); err != nil {
		return Result{}, err
	}
	if core.IsForbiddenPath(p) {
		return Result{}, fmt.Errorf("拒绝删除系统保护目录: %s", p)
	}
	if other, ok := core.CaseInsensitiveCollision(p); ok {
		return Result{}, fmt.Errorf("目标与已有文件仅大小写不同：%s 已存在；请改用原大小写，避免误删", other)
	}
	if ctx.Confirm == nil {
		// fail-closed：没有确认通道就不删——删除不可逆（有快照，但语义不同，
		// 不能靠 /undo 兜底用户没授权的删除）。
		return Result{}, fmt.Errorf("删除文件需要用户确认，但当前没有确认通道（子代理/无人值守）：%s", p)
	}
	// 删除也带上 stale 提示：文件读完之后被外部改过时，删除会丢掉这些改动。
	// 不额外弹第二个框，直接把风险写进现有的删除确认。
	deleteDetail := "即将删除：\n" + p
	if ctx.Reads != nil {
		if changed, detail := ctx.Reads.changed(p); changed {
			deleteDetail += "\n\n注意：文件在读取后已变化（" + detail + "）。删除会丢弃这些外部修改。"
		}
	}
	if !ctx.Confirm("删除文件", deleteDetail) {
		return Result{}, fmt.Errorf("用户取消了删除操作")
	}
	st, err := os.Stat(p)
	if err != nil {
		return Result{}, err
	}
	if !st.IsDir() {
		// 删除前快照失败不删：删了就没了，快照是唯一的后悔药。
		if err := snapshotFile(ctx, p); err != nil {
			return Result{}, fmt.Errorf("删除前快照失败：%v——已中止", err)
		}
		if err := os.Remove(p); err != nil {
			return Result{}, err
		}
	} else {
		entries, err := os.ReadDir(p)
		if err != nil {
			return Result{}, fmt.Errorf("读取目录失败：%v", err)
		}
		if len(entries) > 0 {
			return Result{}, fmt.Errorf("目录非空，出于安全考虑不递归删除: %s", p)
		}
		if err := os.Remove(p); err != nil {
			return Result{}, err
		}
	}
	// 文件已不存在；清掉跟踪记录，避免之后重建同名文件时被旧基线误判。
	forgetRead(ctx, p)
	return Result{Output: "已删除 " + p}, nil
}

func runTodoWrite(ctx *Context, args map[string]interface{}) (Result, error) {
	raw, _ := args["items"].([]interface{})
	var b strings.Builder
	b.WriteString("任务清单已更新：\n")
	for i, it := range raw {
		m, ok := it.(map[string]interface{})
		if !ok {
			continue
		}
		mark := "○"
		switch Get(m, "status") {
		case "done":
			mark = "✓"
		case "doing":
			mark = "◐"
		}
		fmt.Fprintf(&b, "%s %d. %s\n", mark, i+1, Get(m, "text"))
	}
	// 同时把清单渲染成 markdown，便于在对话流中展示
	var md strings.Builder
	md.WriteString("**执行计划**\n\n")
	for _, it := range raw {
		m, ok := it.(map[string]interface{})
		if !ok {
			continue
		}
		st := "pending"
		if v, ok := m["status"].(string); ok {
			st = v
		}
		box := "- [ ] "
		if st == "done" {
			box = "- [x] "
		}
		md.WriteString(box + Get(m, "text") + "\n")
	}
	b.WriteString("\n")
	b.WriteString(md.String())
	return Result{Output: b.String(), Display: true, Title: "执行计划"}, nil
}

// confirmDiff 按配置决定是否在写盘前弹出统一差异预览（off/large/always）。
// 返回 true 表示允许继续写入。
func confirmDiff(ctx *Context, p, oldText, newText, verb string) bool {
	// 权限策略已经明确放行（auto 或 allow 规则）时，不再为每次编辑弹差异预览；
	// 用户要逐段审阅时应使用 ask 模式或 /perm 规则。否则“自动执行”仍会
	// 被每一处修改打断，实际体验就是逐个手动点。
	if ctx.PreApproved {
		return true
	}
	if ctx.Confirm == nil && ctx.ConfirmDiff == nil {
		return true
	}
	mode := core.Get().DiffPreview
	if mode == "off" || mode == "" {
		return true
	}
	if !utf8.ValidString(oldText) || !utf8.ValidString(newText) {
		return true // 二进制内容不做行级 diff，交给原有的大文件/越界确认
	}
	added, removed := core.DiffStat(oldText, newText)
	if added == 0 && removed == 0 {
		return true
	}
	if mode == "large" {
		total := added + removed
		if total < 40 {
			return true // 小改动直接放行，避免打断
		}
	}
	title := verb + "前确认（差异预览）"
	if ctx.ConfirmDiff != nil {
		hunks := core.DiffHunks(oldText, newText, filepath.Base(p), 3)
		// 整文件写入无法只落地某几个 hunk，所以界面不提供逐段选择。
		accepted := ctx.ConfirmDiff(title, filepath.Base(p), hunks, false)
		return accepted != nil && len(accepted) == len(hunks)
	}
	if ctx.Confirm == nil {
		return true
	}
	body := core.UnifiedDiff(oldText, newText, filepath.Base(p), 3)
	return ctx.Confirm(title, body)
}

// confirmDiff 按配置决定是否在写盘前弹出统一差异预览（off/large/always）。
// 返回 true 表示允许继续写入。
