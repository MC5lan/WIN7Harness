package core

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// RiskLevel 描述一次工具调用的风险等级。
type RiskLevel int

const (
	RiskSafe RiskLevel = iota
	RiskCaution
	RiskDanger
)

func (r RiskLevel) String() string {
	switch r {
	case RiskSafe:
		return "safe"
	case RiskCaution:
		return "caution"
	default:
		return "danger"
	}
}

// forbiddenRoots 系统关键目录，任何写操作一律拒绝。
// 首位是按 %SystemDrive%/%SystemRoot% 动态推断的根（缺省 c:）。
func forbiddenRoots() []string {
	sys := "c:"
	if r := strings.TrimSpace(getenv("SystemDrive")); r != "" {
		sys = strings.ToLower(strings.TrimSuffix(r, `\`))
	}
	return []string{
		sys + `\windows`, sys + `\program files`, sys + `\program files (x86)`,
		sys + `\programdata\microsoft`, sys + `\$recycle.bin`, sys + `\system volume information`,
		sys + `\boot`, sys + `\recovery`,
	}
}

var getenv = os.Getenv

// IsUNCPath 判断路径是否指向 UNC 网络共享。
// 访问 UNC 会在任何 Stat/ReadDir 之前触发 SMB 连接，可能泄露 NTLM 凭据，
// 因此所有文件工具都要先要求用户确认。\\?\C:\... 是长路径命名空间，不算 UNC；
// 只有 \\?\UNC\server\share 才是。
func IsUNCPath(p string) bool {
	p = strings.TrimSpace(p)
	up := strings.ToUpper(p)
	if strings.HasPrefix(up, `\\?\`) || strings.HasPrefix(up, `\??\`) {
		return strings.HasPrefix(up, `\\?\UNC\`) || strings.HasPrefix(up, `\??\UNC\`)
	}
	if strings.HasPrefix(up, `\\.\`) {
		return false
	}
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, `//`)
}

// ResolvePath 把相对路径解析到工作目录下，并清理 . / .. 。
// 注意：清理只是规范化，并不阻止 ../ 跳出工作区，越界判断用 EscapesWorkDir。
func ResolvePath(workDir, p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, `"'`)
	if p == "" {
		return workDir
	}
	// 反斜杠只在 Windows 上是分隔符；非 Windows 下照抄会得到含 \ 的怪异文件名。
	if filepath.Separator == '\\' {
		p = strings.ReplaceAll(p, "/", `\`)
		if filepath.VolumeName(p) == "" && !strings.HasPrefix(p, `\`) {
			p = filepath.Join(workDir, p)
		}
	} else if !filepath.IsAbs(p) {
		p = filepath.Join(workDir, p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

// realPath 尽力把路径规范化为真实路径（解析 junction/符号链接）。
// 不存在的路径：逐级回退到存在的父目录解析后再拼接剩余部分，
// 保证“工作区内的不存在路径”判定仍然正确（写新建文件是常态）。
func realPath(p string) string {
	p = filepath.Clean(p)
	if rp, err := filepath.EvalSymlinks(p); err == nil {
		return rp
	}
	rest := []string{}
	cur := p
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return p // 到根都没解析出来，放弃
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
		cur = parent
		if rp, err := filepath.EvalSymlinks(cur); err == nil {
			r := rp
			for _, seg := range rest {
				r = filepath.Join(r, seg)
			}
			return filepath.Clean(r)
		}
	}
}

// EscapesWorkDir 判断 resolved 是否落在工作目录之外。
// workDir 为空视为不限制；不同盘符（filepath.Rel 报错）按越界处理。
// 两端都做一次 junction/符号链接解析——工作区里放一个 junction 指向 C:\Windows
// 再写 j\evil.dll，纯词法判断会放行（见 tools 审计 TL-P0-4）。
func EscapesWorkDir(workDir, resolved string) bool {
	if strings.TrimSpace(workDir) == "" || strings.TrimSpace(resolved) == "" {
		return false
	}
	r := resolved
	if !filepath.IsAbs(r) {
		// 相对路径一律相对工作区解析（此前按进程 CWD 解析，判定基错了）
		r = filepath.Join(workDir, r)
	}
	w, err1 := filepath.Abs(workDir)
	r, err2 := filepath.Abs(r)
	if err1 != nil || err2 != nil {
		return false
	}
	w, r = realPath(w), realPath(r)
	if runtime.GOOS == "windows" {
		w, r = strings.ToLower(w), strings.ToLower(r)
	}
	rel, err := filepath.Rel(w, r)
	if err != nil {
		return true
	}
	if rel == "." {
		return false
	}
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// IsForbiddenPath 判断路径是否落在系统保护目录内。
// 先剥掉 \\?\ 与 \\.\ 这类设备前缀（字面前缀匹配的老后门），
// 再做 junction/符号链接解析（工作区里放一个 junction 指向 C:\Windows，
// 纯字面比较挡不住），最后按前缀比较。
func IsForbiddenPath(p string) bool {
	p = strings.TrimSpace(p)
	for _, pre := range []string{`\\?\`, `\\.\`} {
		if strings.HasPrefix(strings.ToLower(p), strings.ToLower(pre)) {
			p = p[len(pre):]
			break
		}
	}
	if strings.TrimSpace(p) == "" {
		return false
	}
	real := realPath(filepath.Clean(p))
	low := strings.ToLower(real)
	for _, root := range forbiddenRoots() {
		if low == root || strings.HasPrefix(low, root+`\`) {
			return true
		}
	}
	return false
}

// dangerPatterns 明显破坏性的命令片段（匹配前统一做 normalizeCmd 归一，
// 消除双空格/制表符/引号造成的绕过）。
var dangerPatterns = []string{
	"format ", "format.com", "diskpart", "fdisk",
	"rd /s", "rmdir /s", "del /f", "del /q", "del /s",
	"rm -rf", "rm -fr", "mkfs", "dd if=",
	"cipher /w", "vssadmin delete", "bcdedit",
	"reg delete", "reg add hklm", "net user", "net localgroup",
	"shutdown", "taskkill /f /im explorer",
	"takeown", "takeown /f", "icacls /reset", "attrib -r -s -h /s",
	"sdelete",
	// 联接点/符号链接制造：本身不“危险”，但它是越界写入系统目录的跳板。
	"mklink", "fsutil", "junction ", "create-shortcut",
	// 编码/混淆执行：无法静态解读其意图，一律按破坏性处理。
	"-enc ", "-encodedcommand", "frombase64string", "certutil -decode", "certutil -urlcache",
}

// interpreterPatterns 解释器入口：脚本字符串直执行，子串黑名单挡不住，
// 至少抬到 caution 触发确认。
var interpreterPatterns = []string{
	"powershell", "pwsh", "python -c", "python3 -c", "node -e", "node --eval",
	"wmic", "mshta", "rundll32", "regsvr32", "msbuild", "ruby -e", "perl -e", "php -r",
}

// normalizeCmd 把命令文本归一化，消除最常见的绕过形态：
//   - 连续空白/制表符/换行 → 单个空格（"rm  -rf" == "rm -rf"）
//   - 去掉引号（"rm" "-rf" == "rm -rf"）
//   - 全角空格也按空白处理
//   - 小写化
func normalizeCmd(cmd string) string {
	low := strings.ToLower(cmd)
	low = strings.ReplaceAll(low, "　", " ")
	low = strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r == '　':
			return ' '
		case r == '"' || r == '\'':
			return -1 // 去掉引号
		default:
			return r
		}
	}, low)
	return strings.Join(strings.Fields(low), " ")
}

// CommandRisk 依据命令文本粗略分级（宁可多拦，不可放过）。
func CommandRisk(cmd string) RiskLevel {
	low := normalizeCmd(strings.TrimSpace(cmd))
	if low == "" {
		return RiskSafe
	}
	for _, p := range dangerPatterns {
		if strings.Contains(low, normalizeCmd(p)) {
			return RiskDanger
		}
	}
	if destructiveBySwitches(low) {
		return RiskDanger
	}
	// cmd.exe 的变量/转义/延迟展开会把静态文本变成另一条命令。
	// 无法安全求值时至少抬到 Caution，让 auto 模式也弹确认。
	if shellExpansionRisk(low) {
		return RiskCaution
	}
	if cautionByCommand(low) {
		return RiskCaution
	}
	// 解释器直执行：至少 caution，提醒用户确认。
	for _, p := range interpreterPatterns {
		if strings.Contains(low, p) {
			return RiskCaution
		}
	}
	// P2 起默认拒绝“未知命令静默执行”：只有明确的只读白名单（以及
	// go build/test/vet 这类本地构建）保持 Safe，其余一律抬到 Caution 让用户确认。
	if hasRedirect(low) {
		return RiskCaution
	}
	segs := cmdSegments(low)
	if len(segs) == 0 {
		return RiskCaution
	}
	for _, f := range segs {
		if !readOnlyCommand(f) {
			return RiskCaution
		}
	}
	return RiskSafe
}

// hasRedirect 识别输出重定向。只读命令一旦带 > / >> 就会写文件，必须确认。
func hasRedirect(low string) bool {
	return strings.Contains(low, ">")
}

// readOnlyCommand 判定一个命令段是否属于只读白名单。
// 这是 auto 模式下唯一可以直接放行的集合；写命令、未知命令都返回 false。
func readOnlyCommand(f []string) bool {
	if len(f) == 0 {
		return false
	}
	base := cmdBase(f[0])
	args := f[1:]
	switch base {
	case "dir", "type", "where", "findstr", "fc", "comp", "tree", "more",
		"tasklist", "systeminfo", "ipconfig", "whoami", "hostname", "ver", "vol",
		"echo", "cd", "pushd", "popd", "exit":
		return true
	case "git":
		return gitReadOnly(args)
	case "go":
		return goReadOnly(args)
	case "node", "python", "python3", "py":
		return len(args) > 0 && (args[0] == "--version" || args[0] == "-V" || args[0] == "-v")
	case "wevtutil":
		return hasArg(args, "qe") || hasArg(args, "query")
	case "sc":
		return hasArg(args, "query") || hasArg(args, "qc")
	case "schtasks":
		return hasArg(args, "/query")
	case "bitsadmin":
		return hasArg(args, "/list") || hasArg(args, "/info") || hasArg(args, "/getacl")
	}
	return false
}

func goReadOnly(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "version", "list", "doc":
		return true
	case "env":
		// go env -w / -u 会改用户级 go env 配置，不是只读。
		return !hasArg(args[1:], "-w") && !hasArg(args[1:], "-u")
	}
	// build/test/vet 会写缓存/产物，且可通过 -o / -exec 等参数写到别处；
	// 不再当成只读白名单；Agent 应优先用 run_tests / diagnostics 工具。
	return false
}

func gitReadOnly(args []string) bool {
	i := 0
	for i < len(args) {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			break
		}
		switch a {
		case "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path", "--config-env":
			i += 2
		default:
			i++
		}
	}
	if i >= len(args) {
		return false
	}
	sub, rest := args[i], args[i+1:]
	// 只读 git 子命令也可能通过 --output 写文件。
	if hasArgPrefix(rest, "--output") {
		return false
	}
	switch sub {
	case "status", "diff", "log", "show", "rev-parse", "ls-files",
		"describe", "blame", "shortlog", "reflog":
		return true
	case "remote":
		if len(rest) == 0 {
			return true
		}
		switch rest[0] {
		case "-v", "--verbose", "show", "get-url":
			return true
		}
		return false
	case "branch":
		for _, a := range rest {
			switch a {
			case "-a", "-r", "-v", "-vv", "--all", "--list", "--show-current",
				"--contains", "--merged", "--no-merged", "--points-at":
			default:
				return false
			}
		}
		return true
	case "tag":
		return len(rest) == 0 || hasArg(rest, "-l") || hasArg(rest, "--list")
	case "config":
		return hasArg(rest, "--get") || hasArg(rest, "--get-all") || hasArg(rest, "--list") || hasArg(rest, "-l")
	case "clean":
		return hasDashFlag(rest, 'n', "--dry-run")
	case "stash":
		return len(rest) > 0 && (rest[0] == "list" || rest[0] == "show")
	}
	return false
}

// shellExpansionRisk 识别 cmd.exe 会二次解释的写法。
// 这里不求精确求值，只判断“命令文本不能再按字面理解”，交给用户确认。
func shellExpansionRisk(low string) bool {
	if strings.ContainsAny(low, "%!^") {
		return true
	}
	// 按词判断，避免把 "reset " 里的 "set " 误判成 set 命令。
	for _, w := range strings.Fields(low) {
		if w == "for" || w == "set" || w == "call" {
			return true
		}
	}
	return strings.Contains(low, "cmd /v")
}

// LooksLikeWrite 判断工具名是否属于写类操作（用于 UI 展示"写入"标记）。
func LooksLikeWrite(tool string) bool {
	switch tool {
	case "write_file", "edit_file", "apply_patch", "run_command", "delete_path", "move_path":
		return true
	}
	return false
}

// HumanSize 把字节数格式化为人类可读。
func HumanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return itoa(n) + " B"
	}
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n)
	i := -1
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	return trimFloat(v) + " " + units[i]
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

func trimFloat(v float64) string {
	s := ""
	// 保留一位小数，避免引入 strconv 之外的依赖差异
	whole := int64(v)
	frac := int64((v - float64(whole)) * 10)
	if frac == 0 {
		s = itoa(whole)
	} else {
		s = itoa(whole) + "." + itoa(frac)
	}
	return s
}

// destructiveBySwitches 按“命令 + 开关集合”识别删除类命令。
//
// 为什么需要：dangerPatterns 是定序子串，cmd/rm 的开关却与顺序无关，
// "rd /q /s"、"rmdir /q /s"、"rm -r -f"、"erase /s /q" 都能绕过 "rd /s"、"rm -rf"
// 这类条目被判为 safe，auto 模式下会静默执行。这里把命令切段、取命令名，
// 再看开关里有没有对应的破坏性标志，与书写顺序无关。
// 入参 low 已经过 normalizeCmd（小写、去引号、空白归一）。
func destructiveBySwitches(low string) bool {
	for _, f := range cmdSegments(low) {
		args := f[1:]
		switch cmdBase(f[0]) {
		case "rd", "rmdir":
			if hasCmdSwitch(args, 's') {
				return true
			}
		case "del", "erase":
			// 与 dangerPatterns 中 del /f、del /q、del /s 保持一致；erase 是 del 的别名。
			if hasCmdSwitch(args, 'f') || hasCmdSwitch(args, 'q') || hasCmdSwitch(args, 's') {
				return true
			}
		case "rm":
			// 与 rm -rf / rm -fr 保持一致：递归 + 强制同时出现才算高危。
			if hasDashFlag(args, 'r', "--recursive") && hasDashFlag(args, 'f', "--force") {
				return true
			}
		case "git":
			if gitDiscardsWork(args) {
				return true
			}
		case "wevtutil":
			// wevtutil cl System：清空事件日志，事后无法追查。
			if len(args) > 0 && (args[0] == "cl" || args[0] == "clear-log") {
				return true
			}
		case "sc":
			// sc [\\server] delete <服务>：删除系统服务。
			if hasArg(args, "delete") {
				return true
			}
		case "robocopy":
			// /MIR /PURGE 会删除目标端多余文件；/MOV /MOVE 会搬走源文件。
			if hasArg(args, "/mir") || hasArg(args, "/purge") ||
				hasAnyArg(args, "/mov", "/move") {
				return true
			}
		case "cipher":
			if hasArgPrefix(args, "/w") {
				return true
			}
		case "icacls":
			if hasArgPrefix(args, "/reset") || hasArgPrefix(args, "/grant") || hasArgPrefix(args, "/deny") {
				return true
			}
		case "takeown", "sdelete":
			return true
		}
	}
	return false
}

// cautionByCommand 识别本身不删数据、但会下载执行或留下持久化的系统命令，
// 抬到 caution 让用户确认。这些命令不在 interpreterPatterns 里，此前判为 safe。
func cautionByCommand(low string) bool {
	for _, f := range cmdSegments(low) {
		args := f[1:]
		switch cmdBase(f[0]) {
		case "bitsadmin":
			// Win7 自带的下载器：bitsadmin /transfer 下载后常紧跟着运行。
			if hasArg(args, "/transfer") || hasArg(args, "/addfile") || hasArg(args, "/create") {
				return true
			}
		case "schtasks":
			// 计划任务：普通用户即可创建开机/登录自启。
			if hasArg(args, "/create") || hasArg(args, "/change") || hasArg(args, "/delete") {
				return true
			}
		case "sc":
			if hasArg(args, "config") || hasArg(args, "create") || hasArg(args, "stop") {
				return true
			}
		case "robocopy", "forfiles", "cipher", "icacls", "attrib":
			// 复制、遍历执行、加密/改 ACL/改属性都可能改盘，至少确认。
			return true
		}
	}
	return false
}

// gitDiscardsWork 判断 git 子命令是否会丢弃未提交的改动或删除未跟踪文件，
// 这类操作没有 git 层面的撤销手段。args 是 git 之后的参数（已小写）。
func gitDiscardsWork(args []string) bool {
	// 跳过全局选项：-c k=v、-C <dir>、--git-dir <dir>、--work-tree <dir> 等。
	// normalizeCmd 已统一小写，所以 -C 也会变成 -c；两者都带一个值。
	i := 0
	for i < len(args) {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			break
		}
		switch a {
		case "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path", "--config-env":
			i += 2
		default:
			i++
		}
	}
	if i >= len(args) {
		return false
	}
	sub, rest := args[i], args[i+1:]
	switch sub {
	case "clean":
		// git clean 默认要求 -f；-n / --dry-run 只是预览。
		return hasDashFlag(rest, 'f', "--force") && !hasDashFlag(rest, 'n', "--dry-run")
	case "reset":
		return hasArg(rest, "--hard")
	case "checkout":
		// git checkout -- <路径> / git checkout . / -f：用索引覆盖工作区改动。
		return hasArg(rest, "--") || hasArg(rest, ".") || hasArg(rest, "-f") || hasArg(rest, "--force")
	case "restore":
		// 只有 --staged 而没有 --worktree 时只动暂存区，不丢改动。
		return len(rest) > 0 && !(hasArg(rest, "--staged") && !hasArg(rest, "--worktree"))
	case "rm":
		// git rm 会删除工作区文件；--cached 只动索引，不碰工作区。
		return !hasArg(rest, "--cached")
	case "stash":
		return len(rest) > 0 && (rest[0] == "clear" || rest[0] == "drop")
	}
	return false
}

// cmdSegments 按 && || & | ; 切段，剥掉外层 cmd /c，返回每段的字段（至少一个）。
func cmdSegments(low string) [][]string {
	var out [][]string
	for _, seg := range splitCmdSegments(low) {
		f := strings.Fields(seg)
		// cmd /c rd /q /s x：剥掉外层 cmd 再看真正的命令。
		for len(f) >= 2 && cmdBase(f[0]) == "cmd" {
			i := 1
			for i < len(f) && strings.HasPrefix(f[i], "/") && f[i] != "/c" && f[i] != "/k" {
				i++
			}
			if i >= len(f) {
				break
			}
			f = f[i+1:]
		}
		if len(f) > 0 {
			out = append(out, f)
		}
	}
	return out
}

func hasArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func hasAnyArg(args []string, wants ...string) bool {
	for _, want := range wants {
		if hasArg(args, want) {
			return true
		}
	}
	return false
}

func hasArgPrefix(args []string, prefix string) bool {
	for _, a := range args {
		if strings.HasPrefix(a, prefix) {
			return true
		}
	}
	return false
}

// splitCmdSegments 按 && || & | ; 把命令行切成独立命令。
func splitCmdSegments(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == '&' || r == '|' || r == ';'
	})
}

// cmdBase 取命令名：去掉路径与 .exe/.com 后缀（c:\windows\system32\cmd.exe -> cmd）。
func cmdBase(tok string) string {
	if i := strings.LastIndexAny(tok, `\/`); i >= 0 && i < len(tok)-1 {
		tok = tok[i+1:]
	}
	tok = strings.TrimSuffix(tok, ".exe")
	tok = strings.TrimSuffix(tok, ".com")
	return tok
}

// hasCmdSwitch 判断 cmd 风格开关里是否含 /<c>，兼容 "/s /q" 与连写的 "/s/q"。
func hasCmdSwitch(args []string, c byte) bool {
	for _, a := range args {
		if !strings.HasPrefix(a, "/") {
			continue
		}
		for _, part := range strings.Split(a[1:], "/") {
			if len(part) > 0 && part[0] == c {
				return true
			}
		}
	}
	return false
}

// hasDashFlag 判断 POSIX 风格参数里是否有短标志 -<c>（可与其它短标志合写，如 -rf）或长标志 long。
// rm 的 -r 与 -R 等价，normalizeCmd 已统一小写。
func hasDashFlag(args []string, c byte, long string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == long {
			return true
		}
		if len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.IndexByte(a[1:], c) >= 0 {
			return true
		}
	}
	return false
}
