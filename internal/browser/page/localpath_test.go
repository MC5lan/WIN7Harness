package page

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

const (
	localTestTargetID         = "a11ce042a11ce042a11ce042a11ce042"
	localTestFrameUpload      = "f0000001"
	localTestFrameWriteRO     = "f0000002"
	localTestFrameNoOverwrite = "f0000003"
)

func localTestPage(opts core.EngineOptions, rec *core.Recorder, caps ...core.Capability) (*Page, *protoConn) {
	opts.Observer = rec
	opts.AllowedLocalPaths = append([]string(nil), opts.AllowedLocalPaths...)
	eng := newProtoEngine(opts, caps...)
	conn := newProtoConn()
	p := newPage(eng, Target{ID: localTestTargetID, Type: "page", URL: conn.url}, conn, "", false)
	return p, conn
}

func localProtoCallCount(conn *protoConn) int {
	conn.mu.Lock()
	defer conn.mu.Unlock()
	return len(conn.calls)
}

func writeLocalTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建测试目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
}

func canonicalLocalTestPath(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("Abs(%q): %v", path, err)
	}
	clean := filepath.Clean(abs)
	cur := clean
	var missing []string
	for {
		if resolved, resolveErr := filepath.EvalSymlinks(cur); resolveErr == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return filepath.Clean(resolved)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		missing = append(missing, filepath.Base(cur))
		cur = parent
	}
}

func sameLocalTestPath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func TestLocalPathPolicyWhitelistTraversalAndPrefix(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	inside := filepath.Join(root, "inside.txt")
	extraFile := filepath.Join(extra, "extra.txt")
	writeLocalTestFile(t, inside, "inside")
	writeLocalTestFile(t, extraFile, "extra")

	siblingDir := root + "-sibling"
	if err := os.MkdirAll(siblingDir, 0o755); err != nil {
		t.Fatalf("创建相似前缀目录失败: %v", err)
	}
	siblingFile := filepath.Join(siblingDir, "secret.txt")
	writeLocalTestFile(t, siblingFile, "secret")

	policy := NewLocalPathPolicy([]string{root, extra})
	if got := policy.Roots(); len(got) != 2 || !filepath.IsAbs(got[0]) || !filepath.IsAbs(got[1]) {
		t.Fatalf("规范根异常: %v", got)
	}

	wantInside := canonicalLocalTestPath(t, inside)
	cases := []struct {
		name string
		got  func() (string, error)
		want string
	}{
		{"absolute inside", func() (string, error) { return policy.ResolveRead(inside) }, wantInside},
		{"relative anchored at default root", func() (string, error) { return policy.ResolveRead("inside.txt") }, wantInside},
		{"relative dotdot staying inside", func() (string, error) { return policy.ResolveRead(filepath.Join("sub", "..", "inside.txt")) }, wantInside},
		{"additional configured root", func() (string, error) { return policy.ResolveRead(extraFile) }, canonicalLocalTestPath(t, extraFile)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.got()
			if err != nil {
				t.Fatalf("应放行: %v", err)
			}
			if !sameLocalTestPath(got, tc.want) {
				t.Fatalf("规范路径=%q，期望 %q", got, tc.want)
			}
		})
	}

	wantFuture := filepath.Join(canonicalLocalTestPath(t, root), "new", "out.bin")
	got, err := policy.ResolveWrite(filepath.Join("new", "out.bin"))
	if err != nil {
		t.Fatalf("白名单内尚不存在的写入目标应放行: %v", err)
	}
	if !sameLocalTestPath(got, wantFuture) {
		t.Fatalf("写路径=%q，期望 %q", got, wantFuture)
	}

	escapeRel := filepath.Join("..", filepath.Base(siblingDir), "secret.txt")
	rejected := []struct {
		name string
		raw  string
	}{
		{"absolute outside", siblingFile},
		{"similar prefix directory", siblingFile},
		{"relative dotdot escape", escapeRel},
		{"write dotdot escape", filepath.Join(root, "sub", "..", "..", filepath.Base(siblingDir), "secret.txt")},
		{"empty", ""},
		{"whitespace", "   "},
		{"nul", "inside\x00.txt"},
	}
	for _, tc := range rejected {
		t.Run("reject/"+tc.name, func(t *testing.T) {
			_, err := policy.ResolveWrite(tc.raw)
			if err == nil {
				t.Fatalf("越界路径应被拒绝: %q", tc.raw)
			}
			if !core.IsCode(err, core.CodePathNotAllowed) {
				t.Fatalf("错误码应为 path_not_allowed，实际 %v", err)
			}
			if pe, ok := core.AsPwError(err); !ok || pe.Code() != core.CodePathNotAllowed {
				t.Fatalf("应返回结构化 PwError，实际 %T %v", err, err)
			}
		})
	}

	if runtime.GOOS == "windows" {
		for _, raw := range []string{
			filepath.Join(root, ".. ", "outside.txt"),
			filepath.Join(root, "sub.", "outside.txt"),
			filepath.Join(root, "sub ", "outside.txt"),
		} {
			if _, err := policy.ResolveWrite(raw); !core.IsCode(err, core.CodePathNotAllowed) {
				t.Fatalf("Win32 尾随空格/点歧义路径应拒绝 %q，实际 %v", raw, err)
			}
		}
	}

	missingRoot := filepath.Join(t.TempDir(), "not-created-yet", "downloads")
	missingPolicy := NewLocalPathPolicy([]string{missingRoot})
	if gotRoots := missingPolicy.Roots(); len(gotRoots) != 1 {
		t.Fatalf("尚不存在的白名单根应保留并可规范化: %v", gotRoots)
	}
	gotMissing, err := missingPolicy.ResolveWrite(filepath.Join("nested", "out.bin"))
	if err != nil {
		t.Fatalf("尚不存在的白名单根内写入应放行: %v", err)
	}
	if want := filepath.Join(canonicalLocalTestPath(t, missingRoot), "nested", "out.bin"); !sameLocalTestPath(gotMissing, want) {
		t.Fatalf("缺失根写路径=%q，期望 %q", gotMissing, want)
	}

	var empty *LocalPathPolicy
	if _, err := empty.ResolveRead(inside); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("nil 策略应 fail closed 且不 panic，实际 %v", err)
	}
	if _, err := NewLocalPathPolicy(nil).ResolveWrite(inside); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("空根策略应 fail closed，实际 %v", err)
	}
}

func createDirEscapeLink(t *testing.T, link, target string, junction bool) {
	t.Helper()
	if junction && runtime.GOOS == "windows" {
		out, err := exec.Command("cmd", "/C", "mklink", "/J", link, target).CombinedOutput()
		if err != nil {
			t.Skipf("当前环境无法创建目录联接（%v）：%s", err, strings.TrimSpace(string(out)))
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("当前环境无法创建符号链接（%v）", err)
	}
}

func TestLocalPathPolicySymlinkAndJunctionEscape(t *testing.T) {
	// Windows 上优先用无需管理员的目录联接覆盖 reparse point；符号链接在
	// 没有 Developer Mode/权限时由子用例按平台能力跳过。
	modes := []struct {
		name     string
		junction bool
	}{
		{"symlink", false},
		{"junction", true},
	}
	for _, mode := range modes {
		if mode.junction && runtime.GOOS != "windows" {
			continue
		}
		t.Run(mode.name, func(t *testing.T) {
			root := t.TempDir()
			outside := t.TempDir()
			secret := filepath.Join(outside, "secret.txt")
			writeLocalTestFile(t, secret, "outside-secret")
			link := filepath.Join(root, "escape-link")
			createDirEscapeLink(t, link, outside, mode.junction)

			policy := NewLocalPathPolicy([]string{root})
			if _, err := policy.ResolveRead(filepath.Join(link, "secret.txt")); !core.IsCode(err, core.CodePathNotAllowed) {
				t.Fatalf("经链接读取白名单外文件应拒绝，实际 %v", err)
			}
			if _, err := policy.ResolveWrite(filepath.Join(link, "evil.txt")); !core.IsCode(err, core.CodePathNotAllowed) {
				t.Fatalf("经链接写入白名单外路径应拒绝，实际 %v", err)
			}
			if _, err := os.Stat(filepath.Join(outside, "evil.txt")); !os.IsNotExist(err) {
				t.Fatalf("策略校验不应产生任何写入副作用: %v", err)
			}

			inside := filepath.Join(root, "real")
			if err := os.MkdirAll(inside, 0o755); err != nil {
				t.Fatal(err)
			}
			alias := filepath.Join(root, "alias-link")
			createDirEscapeLink(t, alias, inside, mode.junction)
			got, err := policy.ResolveWrite(filepath.Join(alias, "ok.txt"))
			if err != nil {
				t.Fatalf("链接目标位于白名单内应放行: %v", err)
			}
			want := filepath.Join(canonicalLocalTestPath(t, inside), "ok.txt")
			if !sameLocalTestPath(got, want) {
				t.Fatalf("链接内规范路径=%q，期望 %q", got, want)
			}
		})
	}
}

func TestLocalPathPolicyWindowsCaseInsensitive(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 大小写不敏感路径语义用例")
	}
	root := t.TempDir()
	file := filepath.Join(root, "CaseFile.TXT")
	writeLocalTestFile(t, file, "case")
	policy := NewLocalPathPolicy([]string{root})
	got, err := policy.ResolveRead(strings.ToUpper(file))
	if err != nil {
		t.Fatalf("Windows 大小写不同应放行: %v", err)
	}
	if !strings.EqualFold(got, canonicalLocalTestPath(t, file)) {
		t.Fatalf("规范路径=%q，期望 %q", got, canonicalLocalTestPath(t, file))
	}
}

func TestPageUploadSnapshotMetadataAndNoCopy(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "note.txt")
	const content = "snapshot-source-content\n"
	writeLocalTestFile(t, file, content)
	rec := &core.Recorder{}
	p, conn := localTestPage(core.EngineOptions{AllowedLocalPaths: []string{root}}, rec)

	snap, err := p.SnapshotUpload(file, localTestFrameUpload)
	if err != nil {
		t.Fatalf("白名单内上传快照应成功: %v", err)
	}
	if !sameLocalTestPath(snap.SourcePath, canonicalLocalTestPath(t, file)) || snap.FileName != "note.txt" || snap.Size != int64(len(content)) {
		t.Fatalf("上传快照元数据异常: %+v", snap)
	}
	if snap.Type != "text/plain" {
		t.Fatalf("上传快照类型=%q，期望 text/plain", snap.Type)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "note.txt" {
		t.Fatalf("快照不应复制来源文件内容或生成额外文件: %v", entries)
	}
	raw, err := os.ReadFile(file)
	if err != nil || string(raw) != content {
		t.Fatalf("来源文件内容被修改: %q err=%v", raw, err)
	}
	if localProtoCallCount(conn) != 0 {
		t.Fatalf("上传快照不应触发目标 CDP 调用，实际 %d", localProtoCallCount(conn))
	}
	audits := rec.Audits()
	if len(audits) != 1 {
		t.Fatalf("应记录一条允许审计，实际 %d: %+v", len(audits), audits)
	}
	a := audits[0]
	if a.Action != string(core.LocalFileUpload) || a.Result != core.AuditResultAllowed || a.ErrorCode != "" ||
		a.TargetID != localTestTargetID || a.PageID != localTestTargetID || a.FrameID != localTestFrameUpload ||
		a.Timestamp.IsZero() || a.Duration < 0 {
		t.Fatalf("上传允许审计字段异常: %+v", a)
	}

	dirSnapshot, err := p.SnapshotUpload(root, "")
	if !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("目录不是合法上传来源，实际 %v (snapshot=%+v)", err, dirSnapshot)
	}
	last := rec.Audits()[len(rec.Audits())-1]
	if last.Result != core.AuditResultDenied || last.ErrorCode != core.CodePathNotAllowed || last.FrameID != localTestTargetID {
		t.Fatalf("目录拒绝审计异常: %+v", last)
	}
}

func TestPageSaveUserArtifactKindsAndAudit(t *testing.T) {
	root := t.TempDir()
	rec := &core.Recorder{}
	p, conn := localTestPage(core.EngineOptions{AllowedLocalPaths: []string{root}}, rec)

	cases := []struct {
		kind   core.ArtifactKind
		action core.LocalFileAction
		frame  string
		rel    string
		data   []byte
	}{
		{core.ArtifactDownload, core.LocalFileDownload, "f0000010", filepath.Join("nested", "download.bin"), []byte("download-bytes")},
		{core.ArtifactPDF, core.LocalFilePDF, "f0000011", filepath.Join("nested", "doc.pdf"), []byte("%PDF-1.4\nfake")},
		{core.ArtifactScreenshot, core.LocalFileScreenshot, "f0000012", filepath.Join("shots", "page.png"), []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}},
		{core.ArtifactHAR, core.LocalFileHAR, "f0000013", filepath.Join("har", "trace.har"), []byte(`{"log":{"version":"1.2"}}`)},
	}
	for i, tc := range cases {
		t.Run(string(tc.kind), func(t *testing.T) {
			rawTarget := tc.rel
			if i == 0 {
				// 混合相对路径与绝对路径，确认默认根锚定语义。
				rawTarget = tc.rel
			} else {
				rawTarget = filepath.Join(root, tc.rel)
			}
			frame := tc.frame
			record, err := p.SaveUserArtifact(tc.kind, rawTarget, frame, tc.data)
			if err != nil {
				t.Fatalf("保存用户产物失败: %v", err)
			}
			wantPath := filepath.Join(canonicalLocalTestPath(t, root), tc.rel)
			if record.Kind != tc.kind || !sameLocalTestPath(record.Path, wantPath) || record.Bytes != int64(len(tc.data)) {
				t.Fatalf("产物记录异常: %+v，期望路径 %q", record, wantPath)
			}
			sum := sha256.Sum256(tc.data)
			wantSHA := hex.EncodeToString(sum[:])
			if record.SHA256 != wantSHA {
				t.Fatalf("SHA256=%q，期望 %q", record.SHA256, wantSHA)
			}
			if err := record.Validate(); err != nil {
				t.Fatalf("产物记录未通过校验: %v", err)
			}
			raw, err := os.ReadFile(wantPath)
			if err != nil || string(raw) != string(tc.data) {
				t.Fatalf("磁盘文件内容不一致: %q err=%v", raw, err)
			}
			audits := rec.Audits()
			a := audits[len(audits)-1]
			if a.Action != string(tc.action) || a.Result != core.AuditResultAllowed || a.ErrorCode != "" ||
				a.TargetID != localTestTargetID || a.PageID != localTestTargetID || a.FrameID != frame {
				t.Fatalf("产物允许审计异常: %+v", a)
			}
		})
	}
	if localProtoCallCount(conn) != 0 {
		t.Fatalf("通用产物落盘不应触发目标 CDP 调用，实际 %d", localProtoCallCount(conn))
	}

	badPath := filepath.Join(root, "not-written.bin")
	if _, err := p.SaveUserArtifact(core.ArtifactUploadSnapshot, badPath, "", []byte("x")); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("上传快照不能作为文件产物写入，实际 %v", err)
	}
	if _, err := os.Stat(badPath); !os.IsNotExist(err) {
		t.Fatalf("不支持的产物种类不应有写入副作用: %v", err)
	}
	audits := rec.Audits()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != "" || lastAudit.Result != core.AuditResultDenied || lastAudit.ErrorCode != core.CodePathNotAllowed {
		t.Fatalf("非法产物种类审计动作不应被误记为 download: %+v", lastAudit)
	}
}

func TestPageLocalPathReadOnlyBlocksAllM3ActionsAndAudits(t *testing.T) {
	root := t.TempDir()
	secretName := "token-upload-secret.txt"
	uploadPath := filepath.Join(root, secretName)
	const content = "payload-only-secret"
	writeLocalTestFile(t, uploadPath, content)

	rec := &core.Recorder{}
	p, conn := localTestPage(core.EngineOptions{AllowedLocalPaths: []string{root}, ReadOnly: true}, rec)

	if _, err := p.AuthorizeLocalPath(core.LocalFileUpload, core.LocalFileRead, uploadPath, localTestFrameWriteRO); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读模式上传读取应拒绝，实际 %v", err)
	}
	if _, err := p.SnapshotUpload(uploadPath, localTestFrameWriteRO); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读模式上传快照应拒绝，实际 %v", err)
	}
	outputs := []struct {
		action core.LocalFileAction
		kind   core.ArtifactKind
		path   string
	}{
		{core.LocalFileDownload, core.ArtifactDownload, filepath.Join(root, "download.bin")},
		{core.LocalFilePDF, core.ArtifactPDF, filepath.Join(root, "out.pdf")},
		{core.LocalFileScreenshot, core.ArtifactScreenshot, filepath.Join(root, "shot.png")},
	}
	for _, out := range outputs {
		if _, err := p.AuthorizeLocalPath(out.action, core.LocalFileWrite, out.path, localTestFrameWriteRO); !core.IsCode(err, core.CodeReadOnly) {
			t.Fatalf("%s 只读门禁应拒绝，实际 %v", out.action, err)
		}
		if _, err := p.SaveUserArtifact(out.kind, out.path, localTestFrameWriteRO, []byte("must-not-write")); !core.IsCode(err, core.CodeReadOnly) {
			t.Fatalf("%s 只读落盘应拒绝，实际 %v", out.kind, err)
		}
		if _, err := os.Stat(out.path); !os.IsNotExist(err) {
			t.Fatalf("只读拒绝后不应产生文件 %s: %v", out.path, err)
		}
	}
	if localProtoCallCount(conn) != 0 {
		t.Fatalf("只读拒绝不应触发目标副作用，CDP 调用数=%d", localProtoCallCount(conn))
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != secretName {
		t.Fatalf("只读拒绝不应创建副本或其他文件: %v", entries)
	}
	raw, _ := os.ReadFile(uploadPath)
	if string(raw) != content {
		t.Fatalf("只读拒绝不应改动来源内容: %q", raw)
	}

	audits := rec.Audits()
	if len(audits) != 8 {
		t.Fatalf("应记录 8 条只读拒绝审计，实际 %d: %+v", len(audits), audits)
	}
	seenActions := map[string]bool{}
	for _, a := range audits {
		if a.Timestamp.IsZero() || a.Duration < 0 || a.Result != core.AuditResultDenied || a.ErrorCode != core.CodeReadOnly {
			t.Fatalf("只读拒绝审计字段异常: %+v", a)
		}
		if a.TargetID != localTestTargetID || a.PageID != localTestTargetID || a.FrameID != localTestFrameWriteRO {
			t.Fatalf("只读拒绝审计归因异常: %+v", a)
		}
		seenActions[a.Action] = true
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if strings.Contains(text, secretName) || strings.Contains(text, content) || strings.Contains(text, root) {
			t.Fatalf("审计日志泄漏路径或内容: %s", text)
		}
		var fields map[string]interface{}
		if err := json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"timestamp", "action", "duration", "result", "error_code", "target", "page", "frame"} {
			if _, ok := fields[key]; !ok {
				t.Fatalf("审计固定字段 %q 缺失: %s", key, text)
			}
		}
	}
	for _, action := range []core.LocalFileAction{core.LocalFileUpload, core.LocalFileDownload, core.LocalFilePDF, core.LocalFileScreenshot} {
		if !seenActions[string(action)] {
			t.Fatalf("缺少动作 %q 的拒绝审计", action)
		}
	}
}

func TestPageLocalPathUsesLiveGuardMode(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "live.txt")
	writeLocalTestFile(t, file, "live")
	rec := &core.Recorder{}
	p, _ := localTestPage(core.EngineOptions{AllowedLocalPaths: []string{root}, ReadOnly: false}, rec)
	mode := "readonly"
	p.engine.SetGuardPolicy(func() (string, bool, []string) { return mode, false, nil })
	if _, err := p.SnapshotUpload(file, ""); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("动态只读模式应拦截上传，实际 %v", err)
	}
	mode = "interactive"
	if _, err := p.SnapshotUpload(file, ""); err != nil {
		t.Fatalf("切换交互模式后应允许上传快照: %v", err)
	}
}

func TestPageLocalPathRejectsOutsideAndPrefixBeforeSideEffects(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	writeLocalTestFile(t, outsideFile, "outside")
	prefixDir := root + "-prefix"
	if err := os.MkdirAll(prefixDir, 0o755); err != nil {
		t.Fatal(err)
	}
	prefixFile := filepath.Join(prefixDir, "out.bin")

	rec := &core.Recorder{}
	p, conn := localTestPage(core.EngineOptions{AllowedLocalPaths: []string{root}}, rec)

	if _, err := p.SnapshotUpload(outsideFile, "f0000020"); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外上传应拒绝，实际 %v", err)
	}
	outs := []struct {
		kind core.ArtifactKind
		path string
	}{
		{core.ArtifactDownload, filepath.Join(outside, "download.bin")},
		{core.ArtifactPDF, filepath.Join(outside, "doc.pdf")},
		{core.ArtifactScreenshot, prefixFile},
		{core.ArtifactHAR, filepath.Join(outside, "trace.har")},
	}
	for _, out := range outs {
		if _, err := p.SaveUserArtifact(out.kind, out.path, "f0000020", []byte("must-not-write")); !core.IsCode(err, core.CodePathNotAllowed) {
			t.Fatalf("越界 %s 写入应拒绝，实际 %v", out.kind, err)
		}
		if _, err := os.Stat(out.path); !os.IsNotExist(err) {
			t.Fatalf("越界拒绝后不应产生文件 %s: %v", out.path, err)
		}
	}
	if localProtoCallCount(conn) != 0 {
		t.Fatalf("越界拒绝不应触发目标 CDP 调用，实际 %d", localProtoCallCount(conn))
	}
	audits := rec.Audits()
	if len(audits) != len(outs)+1 {
		t.Fatalf("审计条数=%d，期望 %d", len(audits), len(outs)+1)
	}
	for _, a := range audits {
		if a.Result != core.AuditResultDenied || a.ErrorCode != core.CodePathNotAllowed {
			t.Fatalf("越界拒绝审计异常: %+v", a)
		}
	}
}

func TestPageLocalPathRejectsJunctionWrite(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 目录联接用例")
	}
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "escape")
	createDirEscapeLink(t, link, outside, true)
	rec := &core.Recorder{}
	p, _ := localTestPage(core.EngineOptions{AllowedLocalPaths: []string{root}}, rec)
	target := filepath.Join(link, "escaped.pdf")
	if _, err := p.SaveUserArtifact(core.ArtifactPDF, target, "f0000021", []byte("%PDF-1.4")); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("经目录联接逃逸的写入应拒绝，实际 %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "escaped.pdf")); !os.IsNotExist(err) {
		t.Fatalf("目录联接拒绝后不应在白名单外落盘: %v", err)
	}
	audits := rec.Audits()
	if len(audits) != 1 || audits[0].Result != core.AuditResultDenied || audits[0].ErrorCode != core.CodePathNotAllowed {
		t.Fatalf("目录联接拒绝审计异常: %+v", audits)
	}
}

func TestUserArtifactsSurviveFailureArtifactRetention(t *testing.T) {
	base := t.TempDir()
	failRoot := filepath.Join(base, "failures")
	userRoot := filepath.Join(base, "downloads")
	oldDay := time.Now().AddDate(0, 0, -10).Format("20060102")
	oldFailure := filepath.Join(failRoot, oldDay, "old-page")
	if err := os.MkdirAll(oldFailure, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldFailure, "artifacts.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	preexistingUser := filepath.Join(userRoot, oldDay, "already-there.bin")
	writeLocalTestFile(t, preexistingUser, "user-owned")

	oldDelay := artifactSettleDelay
	artifactSettleDelay = 0
	t.Cleanup(func() { artifactSettleDelay = oldDelay })

	rec := &core.Recorder{}
	opts := core.EngineOptions{
		ArtifactsDir:           failRoot,
		ArtifactsRetentionDays: 3,
		AllowedLocalPaths:      []string{userRoot},
		Observer:               rec,
	}
	eng := NewEngineWithGuardPolicy(opts, protoTransport{}, nil)
	defer eng.Close(context.Background())

	if _, err := os.Stat(filepath.Join(failRoot, oldDay)); !os.IsNotExist(err) {
		t.Fatalf("过期失败产物目录应被默认 3 天策略清理: %v", err)
	}
	if raw, err := os.ReadFile(preexistingUser); err != nil || string(raw) != "user-owned" {
		t.Fatalf("用户已有产物不应被失败产物清理器删除: %q err=%v", raw, err)
	}

	conn := &artifactConn{
		protoConn: newProtoConn(),
		url:       "http://example.test/page",
		title:     "retention",
		html:      "<html><body>ok</body></html>",
		shot:      []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
	}
	p := newPage(eng, Target{ID: "retention-page", Type: "page", URL: conn.url}, conn, "", false)
	record, err := p.SaveUserArtifact(core.ArtifactScreenshot, filepath.Join(userRoot, oldDay, "new-user.png"), "f0000022", []byte("new-user-artifact"))
	if err != nil {
		t.Fatalf("保存用户请求产物失败: %v", err)
	}
	arts := p.CaptureFailureArtifacts("")
	if arts == nil || arts.Dir == "" {
		t.Fatal("失败产物捕获应仍按 SPEC-027 工作")
	}
	if _, err := os.Stat(filepath.Dir(arts.Dir)); err != nil {
		t.Fatalf("新失败产物目录未落盘: %v", err)
	}
	for _, path := range []string{preexistingUser, record.Path} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("失败产物清理波及用户产物 %s: %v", path, err)
		}
	}
	if record.Path == filepath.Join(failRoot, oldDay, "new-user.png") || strings.HasPrefix(record.Path, failRoot+string(os.PathSeparator)) {
		t.Fatalf("用户产物不应写入失败产物存储目录: %s", record.Path)
	}
}

func TestUserArtifactOutputReservedFailureDirectory(t *testing.T) {
	root := t.TempDir()
	failRoot := filepath.Join(root, "failures")
	rec := &core.Recorder{}
	_ = rec
	eng := newProtoEngine(core.EngineOptions{
		ArtifactsDir:      failRoot,
		AllowedLocalPaths: []string{root, failRoot},
		Observer:          rec,
	})
	p := newPage(eng, Target{ID: "target-reserved"}, newProtoConn(), "", false)
	target := filepath.Join(failRoot, time.Now().Format("20060102"), "user-output.png")
	if _, err := p.SaveUserArtifact(core.ArtifactScreenshot, target, "", []byte("user")); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("用户输出不得进入失败产物保留目录，实际 %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("被保留目录规则拒绝后不应落盘: %v", err)
	}
	audits := rec.Audits()
	if len(audits) != 1 || audits[0].Result != core.AuditResultDenied || audits[0].ErrorCode != core.CodePathNotAllowed {
		t.Fatalf("保留目录拒绝审计异常: %+v", audits)
	}
}

func TestSaveUserArtifactDoesNotOverwriteExistingFile(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "existing.png")
	writeLocalTestFile(t, existing, "keep-user-file")
	rec := &core.Recorder{}
	p, conn := localTestPage(core.EngineOptions{AllowedLocalPaths: []string{root}}, rec)

	if _, err := p.SaveUserArtifact(core.ArtifactScreenshot, existing, localTestFrameNoOverwrite, []byte("replacement")); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("已存在目标应拒绝覆盖，实际 %v", err)
	}
	raw, err := os.ReadFile(existing)
	if err != nil || string(raw) != "keep-user-file" {
		t.Fatalf("已有用户文件被覆盖: %q err=%v", raw, err)
	}
	if localProtoCallCount(conn) != 0 {
		t.Fatalf("拒绝覆盖不应触发目标 CDP 调用，实际 %d", localProtoCallCount(conn))
	}
	audits := rec.Audits()
	if len(audits) != 1 || audits[0].Result != core.AuditResultDenied || audits[0].ErrorCode != core.CodePathNotAllowed || audits[0].FrameID != localTestFrameNoOverwrite {
		t.Fatalf("拒绝覆盖审计异常: %+v", audits)
	}
}

func TestLocalPathPolicyResolvesMissingRootThroughLink(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(base, "base-link")
	createDirEscapeLink(t, link, outside, runtime.GOOS == "windows")
	configured := filepath.Join(link, "new-root")
	policy := NewLocalPathPolicy([]string{configured})
	roots := policy.Roots()
	if len(roots) != 1 {
		t.Fatalf("含已存在链接前缀的缺失根应可规范化，实际 %v", roots)
	}
	wantRoot := filepath.Join(canonicalLocalTestPath(t, outside), "new-root")
	if !sameLocalTestPath(roots[0], wantRoot) {
		t.Fatalf("缺失根的规范路径=%q，期望链接目标下 %q", roots[0], wantRoot)
	}
	got, err := policy.ResolveWrite("future.bin")
	if err != nil {
		t.Fatalf("解析到链接目标规范根后的相对写入应放行: %v", err)
	}
	if want := filepath.Join(wantRoot, "future.bin"); !sameLocalTestPath(got, want) {
		t.Fatalf("相对写路径=%q，期望 %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(link, "new-root", "future.bin")); !os.IsNotExist(err) {
		t.Fatalf("仅路径校验不应创建文件: %v", err)
	}
}

func TestPageLocalPathAuditSanitizesAttributionIDs(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "ok.txt")
	writeLocalTestFile(t, file, "ok")
	rec := &core.Recorder{}
	p, _ := localTestPage(core.EngineOptions{AllowedLocalPaths: []string{root}}, rec)

	validFrame := "0a1b2c3d4e5f6071"
	if _, err := p.AuthorizeLocalPath(core.LocalFileUpload, core.LocalFileRead, file, validFrame); err != nil {
		t.Fatalf("合法路径与合法十六进制 frameID 应放行: %v", err)
	}
	rejected := []string{
		"Bearer secret-token",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyIn0.c2lnbmF0dXJl",
		"AKIAIOSFODNN7EXAMPLE",
		"deadbeef!",
	}
	for _, frameID := range rejected {
		if _, err := p.AuthorizeLocalPath(core.LocalFileUpload, core.LocalFileRead, file, frameID); err != nil {
			t.Fatalf("路径合法时授权本身应放行（仅清洗归因）: %v", err)
		}
	}
	audits := rec.Audits()
	if len(audits) != 1+len(rejected) {
		t.Fatalf("审计条数=%d，期望 %d", len(audits), 1+len(rejected))
	}
	first := audits[0]
	if first.FrameID != validFrame || first.TargetID != localTestTargetID || first.PageID != localTestTargetID {
		t.Fatalf("合法十六进制归因 ID 应保留: %+v", first)
	}
	for i, frameID := range rejected {
		a := audits[i+1]
		if a.FrameID != "[invalid]" || a.TargetID != localTestTargetID || a.PageID != localTestTargetID {
			t.Fatalf("异常 frameID %q 应被清洗: %+v", frameID, a)
		}
		line, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(line), frameID) || strings.Contains(string(line), "secret-token") || strings.Contains(string(line), "Bearer") {
			t.Fatalf("审计日志泄漏异常归因字符串: %s", line)
		}
	}
}

func TestLocalPathPolicyHugeEscapeDoesNotPanic(t *testing.T) {
	policy := NewLocalPathPolicy([]string{t.TempDir()})
	raw := strings.Repeat(".."+string(os.PathSeparator), 256) + "outside.txt"
	if _, err := policy.ResolveRead(raw); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("大量 .. 逃逸应返回结构化拒绝，实际 %v", err)
	}
	// nil 页面入口同样必须返回结构化错误而不是 panic。
	var p *Page
	if _, err := p.SaveUserArtifact(core.ArtifactDownload, "x", "", nil); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("nil Page 应返回结构化拒绝，实际 %v", err)
	}
	if _, err := p.AuthorizeLocalPath(core.LocalFileUpload, core.LocalFileRead, "x", ""); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("nil Page AuthorizeLocalPath 应返回结构化拒绝，实际 %v", err)
	}
}

func TestAuthorizeLocalPathRejectsFailureArtifactDirectory(t *testing.T) {
	base := t.TempDir()
	failRoot := filepath.Join(base, "failures")
	userRoot := filepath.Join(base, "downloads")
	if err := os.MkdirAll(failRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(failRoot, time.Now().Format("20060102"), "user.pdf")
	frame := "f0000030"

	rec := &core.Recorder{}
	p, _ := localTestPage(core.EngineOptions{
		ArtifactsDir:      failRoot,
		AllowedLocalPaths: []string{userRoot, failRoot},
	}, rec)
	if _, err := p.AuthorizeLocalPath(core.LocalFilePDF, core.LocalFileWrite, target, frame); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("Page.AuthorizeLocalPath 应拒绝失败产物保留目录，实际 %v", err)
	}
	audits := rec.Audits()
	if len(audits) != 1 || audits[0].Result != core.AuditResultDenied || audits[0].ErrorCode != core.CodePathNotAllowed ||
		audits[0].Action != string(core.LocalFilePDF) || audits[0].FrameID != frame {
		t.Fatalf("Page.AuthorizeLocalPath 保留目录审计异常: %+v", audits)
	}

	recEng := &core.Recorder{}
	eng := newProtoEngine(core.EngineOptions{
		ArtifactsDir:      failRoot,
		AllowedLocalPaths: []string{userRoot, failRoot},
		Observer:          recEng,
	})
	if _, err := eng.AuthorizeLocalPath(core.LocalFileDownload, core.LocalFileWrite, target, localTestTargetID, localTestTargetID, frame); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("Engine.AuthorizeLocalPath 应拒绝失败产物保留目录，实际 %v", err)
	}
	engAudits := recEng.Audits()
	if len(engAudits) != 1 || engAudits[0].Result != core.AuditResultDenied || engAudits[0].ErrorCode != core.CodePathNotAllowed ||
		engAudits[0].Action != string(core.LocalFileDownload) || engAudits[0].FrameID != frame {
		t.Fatalf("Engine.AuthorizeLocalPath 保留目录审计异常: %+v", engAudits)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("保留目录拒绝不应产生落盘副作用: %v", err)
	}
}

func TestLocalPathPolicyRejectsWindowsDevicesAndADS(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 保留设备名与 NTFS ADS 用例")
	}
	root := t.TempDir()
	existing := filepath.Join(root, "existing.txt")
	writeLocalTestFile(t, existing, "keep")
	policy := NewLocalPathPolicy([]string{root})

	for _, raw := range []string{
		"NUL", "nul", "NUL.txt", "CON", "PRN", "AUX", "COM1", "LPT9", filepath.Join("sub", "NUL"),
	} {
		if _, err := policy.ResolveWrite(raw); !core.IsCode(err, core.CodePathNotAllowed) {
			t.Fatalf("保留设备名 %q 应被拒绝，实际 %v", raw, err)
		}
		if _, err := policy.ResolveRead(raw); !core.IsCode(err, core.CodePathNotAllowed) {
			t.Fatalf("保留设备名读取 %q 应被拒绝，实际 %v", raw, err)
		}
	}
	for _, raw := range []string{existing + ":evil", filepath.Join(root, "ghost.txt:stream"), existing + ":$DATA"} {
		if _, err := policy.ResolveWrite(raw); !core.IsCode(err, core.CodePathNotAllowed) {
			t.Fatalf("NTFS ADS 路径 %q 应被拒绝，实际 %v", raw, err)
		}
	}

	rec := &core.Recorder{}
	p, _ := localTestPage(core.EngineOptions{AllowedLocalPaths: []string{root}}, rec)
	frame := "f0000004"
	if _, err := p.AuthorizeLocalPath(core.LocalFileScreenshot, core.LocalFileWrite, "NUL", frame); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("AuthorizeLocalPath 应拒绝 NUL，实际 %v", err)
	}
	if _, err := p.SaveUserArtifact(core.ArtifactScreenshot, "NUL", frame, []byte("probe")); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("SaveUserArtifact 应拒绝 NUL，实际 %v", err)
	}
	if _, err := p.SaveUserArtifact(core.ArtifactScreenshot, existing+":evil", frame, []byte("hidden")); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("SaveUserArtifact 应拒绝 ADS 写入，实际 %v", err)
	}
	if _, err := p.SaveUserArtifact(core.ArtifactScreenshot, filepath.Join(root, "ghost.txt:stream"), frame, []byte("hidden")); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("SaveUserArtifact 应拒绝不存在的 ADS 基文件写入，实际 %v", err)
	}
	if raw, err := os.ReadFile(existing); err != nil || string(raw) != "keep" {
		t.Fatalf("既有文件内容被改动: %q err=%v", raw, err)
	}
	if _, err := os.ReadFile(existing + ":evil"); err == nil {
		t.Fatal("ADS 失败写入仍创建了隐藏流")
	}
	if _, err := os.Stat(filepath.Join(root, "ghost.txt")); !os.IsNotExist(err) {
		t.Fatalf("ADS 拒绝后不应创建基文件: %v", err)
	}
	audits := rec.Audits()
	if len(audits) != 4 {
		t.Fatalf("应记录 4 条拒绝审计，实际 %d: %+v", len(audits), audits)
	}
	for _, a := range audits {
		if a.Action != string(core.LocalFileScreenshot) || a.Result != core.AuditResultDenied || a.ErrorCode != core.CodePathNotAllowed ||
			a.TargetID != localTestTargetID || a.PageID != localTestTargetID || a.FrameID != frame {
			t.Fatalf("拒绝审计异常: %+v", a)
		}
	}
}
