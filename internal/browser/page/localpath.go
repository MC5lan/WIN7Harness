package page

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"win7harness/internal/browser/core"
)

// LocalPathPolicy 是 SPEC-042 的本地路径白名单实现。
//
// 根目录在构造时解析为真实规范路径；待校验路径逐段跟随符号链接/目录联接，
// 对尚不存在的写入目标则解析最近的已存在祖先，再拼接剩余段。所有放行结果都是
// 规范绝对路径，调用方必须使用返回值执行实际文件操作，避免原始路径中的链接
// 在校验之后改变语义。空根集合按 fail closed 处理。
type LocalPathPolicy struct {
	roots   []string
	primary string
}

// NewLocalPathPolicy 规范化根目录并构造白名单策略。
//
// 无法规范化或指向悬空链接的根会被忽略；没有任何有效根时所有路径都会被拒绝。
func NewLocalPathPolicy(rawRoots []string) *LocalPathPolicy {
	p := &LocalPathPolicy{}
	seen := make(map[string]bool)
	for _, raw := range rawRoots {
		root, err := canonicalRoot(raw)
		if err != nil {
			continue
		}
		key := root
		if runtime.GOOS == "windows" {
			key = strings.ToLower(root)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		p.roots = append(p.roots, root)
	}
	if len(p.roots) > 0 {
		p.primary = p.roots[0]
	}
	return p
}

// Roots 返回规范化后的白名单根目录副本；第一项是相对路径的默认基准。
func (p *LocalPathPolicy) Roots() []string {
	if p == nil || len(p.roots) == 0 {
		return nil
	}
	return append([]string(nil), p.roots...)
}

// ResolveRead 校验上传来源等读取路径，返回规范绝对路径。
func (p *LocalPathPolicy) ResolveRead(rawPath string) (string, error) {
	return p.resolve("upload", rawPath)
}

// ResolveWrite 校验下载/PDF/截图等写入路径，返回规范绝对路径。
func (p *LocalPathPolicy) ResolveWrite(rawPath string) (string, error) {
	return p.resolve("download", rawPath)
}

func (p *LocalPathPolicy) resolve(op, rawPath string) (string, error) {
	if p == nil || len(p.roots) == 0 {
		return "", core.NewPathNotAllowed(op, "未配置可用的本地白名单目录")
	}
	if strings.TrimSpace(rawPath) == "" {
		return "", core.NewPathNotAllowed(op, "本地路径为空")
	}
	if strings.ContainsRune(rawPath, 0) {
		return "", core.NewPathNotAllowed(op, "本地路径包含非法空字符")
	}
	candidate, err := p.canonicalize(rawPath)
	if err != nil {
		if errors.Is(err, errLocalPathOutside) {
			return "", core.NewPathNotAllowed(op, "路径不在允许的本地白名单目录内")
		}
		return "", core.NewPathNotAllowed(op, "本地路径无法规范化或解析失败")
	}
	for _, root := range p.roots {
		if pathWithinRoot(candidate, root) {
			return candidate, nil
		}
	}
	return "", core.NewPathNotAllowed(op, "路径不在允许的本地白名单目录内")
}

var errLocalPathOutside = errors.New("路径不在本地白名单目录内")

func (p *LocalPathPolicy) canonicalize(rawPath string) (string, error) {
	if p == nil || p.primary == "" {
		return "", errors.New("没有主白名单目录")
	}
	if filepath.IsAbs(rawPath) {
		root, rest, ok := p.matchAbsoluteRoot(rawPath)
		if !ok {
			return "", errLocalPathOutside
		}
		return p.walkCanonical(root, rest)
	}
	if vol := filepath.VolumeName(rawPath); vol != "" {
		// Windows 的 C:foo 是驱动器相对路径，语义取决于进程状态，拒绝以免误判。
		return "", errors.New("不支持驱动器相对路径")
	}
	if runtime.GOOS == "windows" && len(rawPath) > 0 && os.IsPathSeparator(rawPath[0]) {
		// Windows 的 \foo 属于当前驱动器根；以主白名单所在卷为基准解析。
		vol := filepath.VolumeName(p.primary)
		if vol == "" {
			return "", errors.New("无法确定当前卷")
		}
		root, rest, ok := p.matchAbsoluteRoot(vol + rawPath)
		if !ok {
			return "", errLocalPathOutside
		}
		return p.walkCanonical(root, rest)
	}
	// 相对路径默认相对主白名单根解析；.. 仍按真实目录层级后退，随后做包含判断。
	return p.walkCanonical(p.primary, splitPathParts(rawPath))
}

func canonicalRoot(rawRoot string) (string, error) {
	root := strings.TrimSpace(rawRoot)
	if root == "" || strings.ContainsRune(root, 0) {
		return "", errors.New("白名单根为空或含非法字符")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	cur := filepath.Clean(abs)
	// 正常环境优先由标准库完整解析祖先与根自身的链接。
	if resolved, err := filepath.EvalSymlinks(cur); err == nil {
		return filepath.Clean(resolved), nil
	}
	// 末级尚不存在时从完整路径向上找到最近存在的祖先，避免逐级打开受 ACL
	// 限制的祖先目录；找到后对祖先解析链接，再把缺失尾段拼回规范根路径。
	existing := cur
	var missing []string
	for {
		info, statErr := os.Lstat(existing)
		if statErr == nil {
			resolved, resolveErr := resolveExistingRoot(existing, info)
			if resolveErr != nil {
				return "", resolveErr
			}
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return filepath.Clean(resolved), nil
		}
		if !os.IsNotExist(statErr) {
			return "", statErr
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", statErr
		}
		missing = append(missing, filepath.Base(existing))
		existing = parent
	}
}

func resolveExistingRoot(cur string, info os.FileInfo) (string, error) {
	for hops := 0; hops < 256; hops++ {
		if info.Mode()&os.ModeSymlink == 0 {
			// EvalSymlinks 能发现祖先链接；受限 ACL 下再用逐段规范化兜底，
			// 保证 Windows 8.3 短名与大小写仍归一为真实长路径。
			if resolved, err := filepath.EvalSymlinks(cur); err == nil {
				return filepath.Clean(resolved), nil
			}
			resolved := normalizeExistingPathTree(cur)
			if resolved != "" {
				return filepath.Clean(resolved), nil
			}
			return filepath.Clean(cur), nil
		}
		target, err := os.Readlink(cur)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			cur = filepath.Clean(target)
		} else {
			cur = filepath.Clean(filepath.Join(filepath.Dir(cur), target))
		}
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Clean(resolved), nil
		}
		info, err = os.Lstat(cur)
		if err != nil {
			// 悬空或循环的根链接必须 fail closed，不能当作"尚不存在"后继续创建。
			return "", err
		}
	}
	return "", errors.New("白名单根符号链接层级过多")
}

func splitPathParts(path string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(path); i++ {
		if os.IsPathSeparator(path[i]) {
			if i > start {
				parts = append(parts, path[start:i])
			}
			start = i + 1
		}
	}
	if start < len(path) {
		parts = append(parts, path[start:])
	}
	return parts
}

func hasMeaningfulPart(parts []string) bool {
	for _, part := range parts {
		if part != "" && part != "." {
			return true
		}
	}
	return false
}

func samePathToken(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// matchAbsoluteRoot 把绝对路径与已规范化的白名单根做组件级匹配。
//
// Windows 上候选前缀可能使用 8.3 短名（如 RUNNER~1）或不同大小写；仅当组件
// 字面不相等时才查询该前缀的真实长名称，避免无谓访问白名单之外的祖先目录。
func (p *LocalPathPolicy) matchAbsoluteRoot(abs string) (string, []string, bool) {
	if p == nil || len(p.roots) == 0 {
		return "", nil, false
	}
	rawVol := filepath.VolumeName(abs)
	rawParts := splitPathParts(abs[len(rawVol):])
	filtered := make([]string, 0, len(rawParts))
	for _, part := range rawParts {
		if part != "" && part != "." {
			filtered = append(filtered, part)
		}
	}
	bestIndex := -1
	bestLen := -1
	var bestRest []string
	for i, root := range p.roots {
		rootVol := filepath.VolumeName(root)
		if !samePathToken(rawVol, rootVol) {
			continue
		}
		rootParts := splitPathParts(root[len(rootVol):])
		if len(rootParts) > len(filtered) {
			continue
		}
		matched := true
		for j := range rootParts {
			if samePathToken(filtered[j], rootParts[j]) {
				continue
			}
			if runtime.GOOS != "windows" || invalidWindowsPathPart(filtered[j]) ||
				!samePathToken(normalizedRawComponent(rawVol, filtered, j), rootParts[j]) {
				matched = false
				break
			}
		}
		if matched && len(rootParts) > bestLen {
			bestIndex = i
			bestLen = len(rootParts)
			bestRest = append([]string(nil), filtered[len(rootParts):]...)
		}
	}
	if bestIndex < 0 {
		return "", nil, false
	}
	return p.roots[bestIndex], bestRest, true
}

// normalizedRawComponent 返回 rawVol + parts[:index+1] 对应已存在组件的真实长名称。
func normalizedRawComponent(rawVol string, parts []string, index int) string {
	prefix := rawVol + string(os.PathSeparator)
	for i := 0; i <= index && i < len(parts); i++ {
		if !strings.HasSuffix(prefix, string(os.PathSeparator)) {
			prefix += string(os.PathSeparator)
		}
		prefix += parts[i]
	}
	resolved := normalizeExistingPath(prefix)
	return filepath.Base(resolved)
}

func (p *LocalPathPolicy) insideAnyRoot(candidate string) bool {
	if p == nil {
		return false
	}
	for _, root := range p.roots {
		if pathWithinRoot(candidate, root) {
			return true
		}
	}
	return false
}

// walkCanonical 从已规范化的白名单根开始逐段跟随链接。
//
// 遇到链接时把 Readlink 目标重新插入待处理组件队列，因此目标路径内部的嵌套
// 链接、目录联接和 .. 也会继续按真实语义解析；任何一步离开所有白名单根就
// 立即 fail closed。写入目标不存在的尾段则保持规范绝对路径原样返回。
func (p *LocalPathPolicy) walkCanonical(root string, parts []string) (string, error) {
	cur := root
	pending := append([]string(nil), parts...)
	links := 0
	for len(pending) > 0 {
		part := pending[0]
		pending = pending[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			if !p.insideAnyRoot(cur) {
				return "", errLocalPathOutside
			}
			continue
		}
		if strings.ContainsRune(part, 0) || invalidWindowsPathPart(part) {
			return "", errors.New("路径包含非法组件")
		}
		next := filepath.Join(cur, part)
		if !p.insideAnyRoot(next) {
			return "", errLocalPathOutside
		}
		info, err := os.Lstat(next)
		if err != nil {
			if os.IsNotExist(err) {
				cur = next
				continue
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			links++
			if links > 255 {
				return "", errors.New("符号链接层级过多")
			}
			target, err := os.Readlink(next)
			if err != nil {
				return "", err
			}
			if target == "" {
				return "", errors.New("符号链接目标无效")
			}
			rootRelative := runtime.GOOS == "windows" && os.IsPathSeparator(target[0])
			if filepath.IsAbs(target) || rootRelative {
				absTarget := target
				if !filepath.IsAbs(absTarget) {
					absTarget = filepath.VolumeName(next) + absTarget
				}
				matchedRoot, rest, ok := p.matchAbsoluteRoot(absTarget)
				if !ok {
					return "", errLocalPathOutside
				}
				cur = matchedRoot
				pending = append(rest, pending...)
			} else {
				if filepath.VolumeName(target) != "" {
					return "", errors.New("不支持驱动器相对的符号链接目标")
				}
				pending = append(splitPathParts(target), pending...)
			}
			continue
		}
		cur = normalizeExistingPath(next)
		if !p.insideAnyRoot(cur) {
			return "", errLocalPathOutside
		}
		if len(pending) > 0 && hasMeaningfulPart(pending) && !info.IsDir() {
			return "", errors.New("路径中间组件不是目录")
		}
	}
	if !p.insideAnyRoot(cur) {
		return "", errLocalPathOutside
	}
	return filepath.Clean(cur), nil
}

// invalidWindowsPathPart 拒绝 Win32 会静默裁掉尾随空格/点的组件（例如 ".. " 可能被
// 系统当成 ".." 处理）、非法字符、NTFS 备用数据流（ADS）冒号以及保留设备名。
// 这些形式会让规范比较与实际打开产生歧义，或把写入导向设备/已有文件的隐藏流。
func invalidWindowsPathPart(part string) bool {
	if runtime.GOOS != "windows" || part == "" {
		return false
	}
	last := part[len(part)-1]
	if last == ' ' || last == '.' {
		return true
	}
	for i := 0; i < len(part); i++ {
		c := part[i]
		if c < 0x20 {
			return true
		}
		switch c {
		case '<', '>', ':', '"', '|', '?', '*':
			return true
		}
	}
	return isWindowsReservedDeviceName(part)
}

// isWindowsReservedDeviceName 判断组件是否命中 Win32 保留设备名。设备名不区分
// 大小写，且扩展名、尾随空格会被系统忽略（NUL、nul.txt、"NUL .txt" 等价）。
func isWindowsReservedDeviceName(part string) bool {
	base := part
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	base = strings.TrimRight(base, " ")
	if base == "" {
		return false
	}
	upper := strings.ToUpper(base)
	switch upper {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if len(upper) == 4 && (strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) {
		return upper[3] >= '1' && upper[3] <= '9'
	}
	return false
}

func pathWithinRoot(candidate, root string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// localPathPolicy 返回按 EngineOptions 注入根构造并缓存的策略，避免 page 反向依赖
// internal/core。EngineOptions 在引擎生命周期内不可变（白名单变化由装配层重建引擎），
// 因此根目录解析只需做一次，避免每次授权重复执行 EvalSymlinks/Lstat。
func (e *Engine) localPathPolicy() *LocalPathPolicy {
	if e == nil {
		return NewLocalPathPolicy(nil)
	}
	e.localPathOnce.Do(func() {
		e.localPaths = NewLocalPathPolicy(e.opts.AllowedLocalPaths)
	})
	return e.localPaths
}

func (e *Engine) localFilesReadOnly() bool {
	if e == nil {
		return true
	}
	if current := e.guardPolicy(); current != nil {
		mode, _, _ := current()
		return !strings.EqualFold(strings.TrimSpace(mode), "interactive")
	}
	return e.opts.ReadOnly
}

func validLocalActionAccess(action core.LocalFileAction, access core.LocalFileAccess) bool {
	switch action {
	case core.LocalFileUpload:
		return access == core.LocalFileRead
	case core.LocalFileDownload, core.LocalFilePDF, core.LocalFileScreenshot, core.LocalFileHAR:
		return access == core.LocalFileWrite
	case core.LocalFileStorageState:
		return access == core.LocalFileRead || access == core.LocalFileWrite
	case core.LocalFileTrace, core.LocalFileVideo, core.LocalFileVisualDiff:
		return access == core.LocalFileWrite
	case core.LocalFileVisualBaseline:
		return access == core.LocalFileRead || access == core.LocalFileWrite
	default:
		return false
	}
}

func localActionName(action core.LocalFileAction) string {
	if action.Valid() {
		return string(action)
	}
	return "local_file"
}

func localErrorCode(err error) core.Code {
	if err == nil {
		return ""
	}
	if pe, ok := core.AsPwError(err); ok {
		return pe.Code()
	}
	return core.CodeUnknown
}

// localPathDecision 只做策略判定，不写审计；调用方在操作完成/拒绝后统一记录一次。
func (p *Page) localPathDecision(action core.LocalFileAction, access core.LocalFileAccess, rawPath string) (string, error) {
	if p == nil || p.engine == nil {
		return "", core.NewPathNotAllowed(localActionName(action), "浏览器页面未初始化")
	}
	return p.engine.localPathDecision(action, access, rawPath)
}

// localPathDecision 是统一路径门禁：读写方向、只读模式、白名单与失败产物保留目录
// 约束对 AuthorizeLocalPath 及直接落盘接口一致生效。
func (e *Engine) localPathDecision(action core.LocalFileAction, access core.LocalFileAccess, rawPath string) (string, error) {
	op := localActionName(action)
	if e == nil {
		return "", core.NewPathNotAllowed(op, "浏览器引擎未初始化")
	}
	if !validLocalActionAccess(action, access) {
		return "", core.NewPathNotAllowed(op, "本地文件动作与读写访问类型不匹配")
	}
	// 只读模式拒绝本地文件动作；HAR 导出例外——SPEC-049 附录 A R2（定稿只读
	// 决策表）明确 HAR 导出属被动产物、只读模式允许，SPEC-051 AC-6 据此验收。
	// 例外仅限 HAR 动作：白名单、规范化、链接逃逸、ADS、防覆盖与审计仍全部生效。
	if e.localFilesReadOnly() && action != core.LocalFileHAR {
		return "", core.NewReadOnly(op, string(access))
	}
	canonical, err := e.localPathPolicy().resolve(op, rawPath)
	if err != nil {
		return "", err
	}
	if access == core.LocalFileWrite && e.localPathReservedForFailures(canonical) {
		return "", core.NewPathNotAllowed(op, "用户产物不得写入失败产物保留目录")
	}
	return canonical, nil
}

func (e *Engine) recordLocalFileAudit(ev core.AuditEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now()
	}
	if !core.LocalFileAction(ev.Action).Valid() {
		// AuditEvent.Action 只记录受控动作名，避免调用方任意字符串（可能是凭据）进入日志。
		ev.Action = ""
	}
	if e != nil && e.opts.Observer != nil {
		if sink, ok := e.opts.Observer.(core.AuditSink); ok {
			sink.OnAudit(ev)
		}
	}
	if b, err := json.Marshal(ev); err == nil {
		logf("browser.audit %s", b)
	}
}

func (e *Engine) auditLocalFile(action core.LocalFileAction, start time.Time, result core.AuditResult, err error, targetID, pageID, frameID string) {
	e.recordLocalFileAudit(core.AuditEvent{
		Timestamp: time.Now(),
		Action:    string(action),
		Duration:  time.Since(start),
		Result:    result,
		ErrorCode: localErrorCode(err),
		TargetID:  safeAuditID(targetID),
		PageID:    safeAuditID(pageID),
		FrameID:   safeAuditID(frameID),
	})
}

// safeAuditID 只接受 CDP 协议标识形态（8~64 位十六进制）；其余字符串（JWT、API Key、
// 带空格或分隔符的凭据等）统一记为 [invalid]，避免归因字段成为明文凭据泄漏通道。
func safeAuditID(id string) string {
	if id == "" {
		return ""
	}
	const minLen, maxLen = 8, 64
	if len(id) < minLen || len(id) > maxLen {
		return "[invalid]"
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			continue
		}
		return "[invalid]"
	}
	return id
}

// AuthorizeLocalPath 是供 M3 能力复用的统一本地路径门禁。
//
// 它在任何目标 CDP 副作用之前执行只读检查与白名单校验，并记录允许或拒绝审计。
// 返回值是应交给实际文件操作的规范绝对路径；失败时绝不会调用浏览器目标。
func (e *Engine) AuthorizeLocalPath(action core.LocalFileAction, access core.LocalFileAccess, rawPath, targetID, pageID, frameID string) (string, error) {
	start := time.Now()
	path, err := e.localPathDecision(action, access, rawPath)
	result := core.AuditResultAllowed
	if err != nil {
		result = core.AuditResultDenied
	}
	e.auditLocalFile(action, start, result, err, targetID, pageID, frameID)
	return path, err
}

// AuthorizeLocalPath 以当前页面 target 归因执行统一门禁与审计。
func (p *Page) AuthorizeLocalPath(action core.LocalFileAction, access core.LocalFileAccess, rawPath, frameID string) (string, error) {
	start := time.Now()
	targetID, pageID, resolvedFrame := p.auditTarget(frameID)
	path, err := p.localPathDecision(action, access, rawPath)
	result := core.AuditResultAllowed
	if err != nil {
		result = core.AuditResultDenied
	}
	if p != nil && p.engine != nil {
		p.engine.auditLocalFile(action, start, result, err, targetID, pageID, resolvedFrame)
	}
	return path, err
}

func (p *Page) auditTarget(frameID string) (targetID, pageID, resolvedFrame string) {
	if p == nil {
		return "", "", frameID
	}
	targetID = p.target.ID
	pageID = p.target.ID
	resolvedFrame = frameID
	if resolvedFrame == "" {
		if p.frames != nil {
			resolvedFrame = p.frameIDForContext(0)
		}
		if resolvedFrame == "" {
			resolvedFrame = targetID
		}
	}
	return targetID, pageID, resolvedFrame
}

// inspectUploadSource 复用 SPEC-042 的统一路径门禁，校验上传来源并生成元数据快照。
// 它不写审计，由调用方在请求完成或拒绝后统一记录一次。
func (p *Page) inspectUploadSource(rawPath string) (core.UploadSnapshot, os.FileInfo, string, error) {
	canonical, err := p.localPathDecision(core.LocalFileUpload, core.LocalFileRead, rawPath)
	if err != nil {
		return core.UploadSnapshot{}, nil, "", err
	}
	info, err := os.Stat(canonical)
	if err == nil {
		// 校验到实际读取之间再次解析，尽早发现父目录被替换为外部链接的情况。
		rechecked, recheckErr := p.engine.localPathPolicy().resolve(string(core.LocalFileUpload), rawPath)
		if recheckErr != nil || !sameLocalPath(rechecked, canonical) {
			if recheckErr == nil {
				recheckErr = core.NewPathNotAllowed(string(core.LocalFileUpload), "上传来源路径在读取前发生变化")
			}
			return core.UploadSnapshot{}, nil, "", recheckErr
		}
	}
	if err != nil {
		return core.UploadSnapshot{}, nil, "", fmt.Errorf("读取上传来源元数据失败: %w", err)
	}
	if !info.Mode().IsRegular() {
		return core.UploadSnapshot{}, nil, "", core.NewPathNotAllowed(string(core.LocalFileUpload), "上传来源必须是普通文件")
	}
	fileName := filepath.Base(canonical)
	snapshot := core.UploadSnapshot{
		SourcePath: canonical,
		FileName:   fileName,
		Size:       info.Size(),
		Type:       uploadMediaType(fileName),
	}
	if _, err := core.NewUploadArtifact(snapshot); err != nil {
		return core.UploadSnapshot{}, nil, "", err
	}
	return snapshot, info, canonical, nil
}

func uploadAuditResult(err error) core.AuditResult {
	if err == nil {
		return core.AuditResultAllowed
	}
	for _, code := range []core.Code{
		core.CodePathNotAllowed,
		core.CodeReadOnly,
		core.CodeUnsupported,
		core.CodeInvalidUpload,
		core.CodeUploadFileTooLarge,
		core.CodeUploadTypeNotAllowed,
		core.CodeUploadExtensionNotAllowed,
		core.CodeUploadMultipleNotAllowed,
	} {
		if core.IsCode(err, code) {
			return core.AuditResultDenied
		}
	}
	return core.AuditResultFailed
}

// SnapshotUpload 校验上传来源路径并返回元数据快照。
//
// 默认不复制来源文件内容，只记录规范绝对路径、文件名、字节数和按扩展名推断的
// 媒体类型；只读、越界或非普通文件均在读取内容前拒绝并写审计。
func (p *Page) SnapshotUpload(rawPath, frameID string) (core.UploadSnapshot, error) {
	start := time.Now()
	targetID, pageID, resolvedFrame := p.auditTarget(frameID)
	snapshot, _, _, err := p.inspectUploadSource(rawPath)
	if err != nil {
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(core.LocalFileUpload, start, uploadAuditResult(err), err, targetID, pageID, resolvedFrame)
		}
		return core.UploadSnapshot{}, err
	}
	if p != nil && p.engine != nil {
		p.engine.auditLocalFile(core.LocalFileUpload, start, core.AuditResultAllowed, nil, targetID, pageID, resolvedFrame)
	}
	return snapshot, nil
}

func uploadMediaType(fileName string) string {
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext != "" {
		if typ := mime.TypeByExtension(ext); typ != "" {
			if mediaType, _, err := mime.ParseMediaType(typ); err == nil && mediaType != "" {
				return mediaType
			}
			return typ
		}
	}
	return "application/octet-stream"
}

func artifactKindAction(kind core.ArtifactKind) (core.LocalFileAction, bool) {
	switch kind {
	case core.ArtifactDownload:
		return core.LocalFileDownload, true
	case core.ArtifactPDF:
		return core.LocalFilePDF, true
	case core.ArtifactScreenshot:
		return core.LocalFileScreenshot, true
	case core.ArtifactHAR:
		return core.LocalFileHAR, true
	case core.ArtifactTrace:
		return core.LocalFileTrace, true
	case core.ArtifactVideo:
		return core.LocalFileVideo, true
	case core.ArtifactBaseline:
		return core.LocalFileVisualBaseline, true
	case core.ArtifactDiff:
		return core.LocalFileVisualDiff, true
	default:
		return "", false
	}
}

// SaveUserArtifact 把下载/PDF/截图等用户请求产物写入白名单目录并返回统一记录。
//
// 策略判定发生在本文件系统写入之前；目标已存在时以 path_not_allowed 拒绝覆盖，
// 返回值中的路径、字节数和 SHA256 均从实际落盘文件重新读取计算。用户产物不得
// 进入失败产物根目录，因此不受 ArtifactsRetentionDays 清理影响。
func (p *Page) SaveUserArtifact(kind core.ArtifactKind, rawPath, frameID string, data []byte) (core.ArtifactRecord, error) {
	start := time.Now()
	action, ok := artifactKindAction(kind)
	targetID, pageID, resolvedFrame := p.auditTarget(frameID)
	if !ok {
		err := core.NewPathNotAllowed(localActionName(action), "不支持的输出产物种类")
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultDenied, err, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, err
	}
	canonical, err := p.localPathDecision(action, core.LocalFileWrite, rawPath)
	if err != nil {
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultDenied, err, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, err
	}

	if err = os.MkdirAll(filepath.Dir(canonical), 0o755); err != nil {
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultFailed, err, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, fmt.Errorf("创建用户产物目录失败: %w", err)
	}
	// 目录创建后再次按原始输入解析；若期间链接发生变化则拒绝打开。
	rechecked, recheckErr := p.engine.localPathPolicy().resolve(string(action), rawPath)
	if recheckErr != nil || !sameLocalPath(rechecked, canonical) {
		if recheckErr == nil {
			recheckErr = core.NewPathNotAllowed(string(action), "输出路径在写入前发生变化")
		}
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultDenied, recheckErr, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, recheckErr
	}
	outFile, openErr := os.OpenFile(canonical, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if openErr != nil {
		if os.IsExist(openErr) {
			err = core.NewPathNotAllowed(string(action), "目标文件已存在，拒绝覆盖")
			if p != nil && p.engine != nil {
				p.engine.auditLocalFile(action, start, core.AuditResultDenied, err, targetID, pageID, resolvedFrame)
			}
			return core.ArtifactRecord{}, err
		}
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultFailed, openErr, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, fmt.Errorf("创建用户产物失败: %w", openErr)
	}
	initialInfo, statErr := outFile.Stat()
	if statErr != nil {
		_ = outFile.Close()
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultFailed, statErr, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, fmt.Errorf("读取用户产物元数据失败: %w", statErr)
	}
	if !initialInfo.Mode().IsRegular() {
		_ = outFile.Close()
		err = core.NewPathNotAllowed(string(action), "用户产物目标必须是普通文件")
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultDenied, err, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, err
	}
	_, writeErr := outFile.Write(data)
	closeErr := outFile.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		_ = os.Remove(canonical)
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultFailed, writeErr, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, fmt.Errorf("写入用户产物失败: %w", writeErr)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultFailed, err, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, fmt.Errorf("读取用户产物元数据失败: %w", err)
	}
	digest, err := fileSHA256(canonical)
	if err != nil {
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultFailed, err, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, fmt.Errorf("计算用户产物 SHA256 失败: %w", err)
	}
	record, err := core.NewFileArtifact(kind, canonical, info.Size(), digest)
	if err != nil {
		if p != nil && p.engine != nil {
			p.engine.auditLocalFile(action, start, core.AuditResultFailed, err, targetID, pageID, resolvedFrame)
		}
		return core.ArtifactRecord{}, err
	}
	if p != nil && p.engine != nil {
		p.engine.auditLocalFile(action, start, core.AuditResultAllowed, nil, targetID, pageID, resolvedFrame)
	}
	return record, nil
}

// localPathReservedForFailures 保证用户输出与失败产物采用不同存储命名空间；
// 即使允许目录与 artifacts_dir 被误配重叠，也不会把用户文件交给保留期清理器。
func (e *Engine) localPathReservedForFailures(candidate string) bool {
	if e == nil || strings.TrimSpace(e.opts.ArtifactsDir) == "" {
		return false
	}
	root, err := canonicalRoot(e.opts.ArtifactsDir)
	if err != nil {
		abs, absErr := filepath.Abs(strings.TrimSpace(e.opts.ArtifactsDir))
		if absErr != nil {
			return true
		}
		root = filepath.Clean(abs)
	}
	return pathWithinRoot(candidate, root)
}

func sameLocalPath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
