package page

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

const (
	uploadMismatchFrameID = "f0000043"
	uploadTestBackendID   = 701
)

func uploadTestEngineOptions(root string, readOnly bool) core.EngineOptions {
	return core.EngineOptions{
		AllowedLocalPaths: []string{root},
		ReadOnly:          readOnly,
		Timeouts: core.Timeouts{
			Locator:    2 * time.Second,
			Action:     2 * time.Second,
			Navigation: 2 * time.Second,
		},
	}
}

func newUploadTestPage(t *testing.T, root string, readOnly bool, caps core.Capability) (*Page, *protoConn, *core.Recorder) {
	t.Helper()
	rec := &core.Recorder{}
	p, conn := localTestPage(uploadTestEngineOptions(root, readOnly), rec, caps)
	conn.OnEvent(p.handleEvent)
	t.Cleanup(func() { p.markClosed("test cleanup") })
	return p, conn, rec
}

// emitChooserAfterClick 在鼠标释放（第三次 Input.dispatchMouseEvent）后发出
// Page.fileChooserOpened，模拟真实 Chromium 的文件选择器事件。
func emitChooserAfterClick(conn *protoConn, frameID, mode string, backendNodeID int) {
	var fired uint32
	conn.mu.Lock()
	conn.onCall = func(method string) {
		if method != "Input.dispatchMouseEvent" {
			return
		}
		if len(conn.callsBy("Input.dispatchMouseEvent")) < 3 {
			return
		}
		if !atomic.CompareAndSwapUint32(&fired, 0, 1) {
			return
		}
		conn.emit("Page.fileChooserOpened", map[string]interface{}{
			"frameId":       frameID,
			"mode":          mode,
			"backendNodeId": backendNodeID,
		})
	}
	conn.mu.Unlock()
}

func chooserInterceptStates(conn *protoConn) []bool {
	var out []bool
	for _, call := range conn.callsBy("Page.setInterceptFileChooserDialog") {
		if v, ok := call.Params["enabled"].(bool); ok {
			out = append(out, v)
		}
	}
	return out
}

func waitInterceptState(t *testing.T, conn *protoConn, want bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		states := chooserInterceptStates(conn)
		if len(states) > 0 && states[len(states)-1] == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待拦截状态 enabled=%v 超时，当前 %v", want, states)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func assertInterceptCleanup(t *testing.T, conn *protoConn) {
	t.Helper()
	states := chooserInterceptStates(conn)
	if len(states) < 2 || !states[0] || states[len(states)-1] {
		t.Fatalf("拦截状态未正确开启并清理：%v", states)
	}
}

func assertUploadAudit(t *testing.T, a core.AuditEvent, wantResult core.AuditResult, wantCode core.Code) {
	t.Helper()
	if a.Action != string(core.LocalFileUpload) || a.Result != wantResult || a.ErrorCode != wantCode ||
		a.TargetID != localTestTargetID || a.PageID != localTestTargetID || a.FrameID != localTestTargetID ||
		a.Timestamp.IsZero() || a.Duration < 0 {
		t.Fatalf("上传审计字段异常：%+v，期望 result=%s code=%s", a, wantResult, wantCode)
	}
}

func assertUploadSnapshot(t *testing.T, s core.UploadSnapshot, path, name string, size int64, typ string) {
	t.Helper()
	if !sameLocalTestPath(s.SourcePath, canonicalLocalTestPath(t, path)) || s.FileName != name || s.Size != size || s.Type != typ {
		t.Fatalf("上传来源快照异常：%+v，期望 path=%q name=%q size=%d type=%q", s, path, name, size, typ)
	}
}

func TestUploadSingleInterceptedAndAudited(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "hello.txt")
	const content = "hello-upload"
	writeLocalTestFile(t, file, content)

	p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
	emitChooserAfterClick(conn, localTestTargetID, string(core.FileChooserSelectSingle), uploadTestBackendID)

	res, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if res.Mode != core.FileChooserSelectSingle || res.FrameID != localTestTargetID {
		t.Fatalf("上传结果选择器关联异常：%+v", res)
	}
	if len(res.Snapshots) != 1 || len(res.Artifacts) != 1 {
		t.Fatalf("上传结果数量异常：snapshots=%d artifacts=%d", len(res.Snapshots), len(res.Artifacts))
	}
	snap := res.Snapshots[0]
	if !sameLocalTestPath(snap.SourcePath, canonicalLocalTestPath(t, file)) || snap.FileName != "hello.txt" ||
		snap.Size != int64(len(content)) || snap.Type != "text/plain" {
		t.Fatalf("上传来源快照异常：%+v", snap)
	}
	art := res.Artifacts[0]
	if art.Kind != core.ArtifactUploadSnapshot || art.Upload == nil || *art.Upload != snap || art.Path != "" || art.SHA256 != "" {
		t.Fatalf("上传产物记录异常：%+v", art)
	}

	calls := conn.callsBy("DOM.setFileInputFiles")
	if len(calls) != 1 {
		t.Fatalf("DOM.setFileInputFiles 调用次数=%d，期望 1", len(calls))
	}
	if got := intParam(calls[0].Params["backendNodeId"]); got != uploadTestBackendID {
		t.Fatalf("backendNodeId=%d，期望 %d", got, uploadTestBackendID)
	}
	files, ok := calls[0].Params["files"].([]string)
	if !ok || len(files) != 1 || !sameLocalTestPath(files[0], canonicalLocalTestPath(t, file)) {
		t.Fatalf("DOM.setFileInputFiles files 参数异常：%#v", calls[0].Params["files"])
	}
	assertInterceptCleanup(t, conn)

	audits := rec.Audits()
	if len(audits) != 1 {
		t.Fatalf("审计条数=%d，期望 1：%+v", len(audits), audits)
	}
	a := audits[0]
	if a.Action != string(core.LocalFileUpload) || a.Result != core.AuditResultAllowed || a.ErrorCode != "" ||
		a.TargetID != localTestTargetID || a.PageID != localTestTargetID || a.FrameID != localTestTargetID ||
		a.Timestamp.IsZero() || a.Duration < 0 {
		t.Fatalf("上传允许审计字段异常：%+v", a)
	}
	raw, _ := json.Marshal(a)
	var fields map[string]interface{}
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("审计 JSON 无效：%v", err)
	}
	allowedKeys := map[string]bool{
		"timestamp": true, "action": true, "duration": true, "result": true,
		"error_code": true, "target": true, "page": true, "frame": true,
	}
	for key, value := range fields {
		if !allowedKeys[key] {
			t.Fatalf("审计出现未预期字段 %q：%s", key, raw)
		}
		if str, ok := value.(string); ok && (strings.Contains(str, "hello.txt") || strings.Contains(str, content) || strings.Contains(str, root)) {
			t.Fatalf("审计字段 %s 泄漏路径/文件名/内容：%q", key, str)
		}
	}
}

func TestFileChooserUploadMultipleAndSingleReject(t *testing.T) {
	root := t.TempDir()
	one := filepath.Join(root, "one.txt")
	two := filepath.Join(root, "two.txt")
	writeLocalTestFile(t, one, "one-content")
	writeLocalTestFile(t, two, "two-content")

	p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
	emitChooserAfterClick(conn, localTestTargetID, string(core.FileChooserSelectMultiple), 702)
	res, err := p.Upload(context.Background(), p.Locator("#many").First(), []string{one, two}, core.UploadOptions{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("multiple Upload: %v", err)
	}
	if res.Mode != core.FileChooserSelectMultiple || len(res.Snapshots) != 2 || len(res.Artifacts) != 2 {
		t.Fatalf("多文件上传结果异常：%+v", res)
	}
	calls := conn.callsBy("DOM.setFileInputFiles")
	if len(calls) != 1 {
		t.Fatalf("多文件 DOM.setFileInputFiles 调用次数=%d", len(calls))
	}
	files, ok := calls[0].Params["files"].([]string)
	if !ok || len(files) != 2 || !sameLocalTestPath(files[0], canonicalLocalTestPath(t, one)) ||
		!sameLocalTestPath(files[1], canonicalLocalTestPath(t, two)) {
		t.Fatalf("多文件参数异常：%#v", calls[0].Params["files"])
	}
	assertInterceptCleanup(t, conn)

	emitChooserAfterClick(conn, localTestTargetID, string(core.FileChooserSelectSingle), 703)
	res, err = p.Upload(context.Background(), p.Locator("#one"), []string{one, two}, core.UploadOptions{Timeout: 2 * time.Second})
	if !core.IsCode(err, core.CodeUploadMultipleNotAllowed) {
		t.Fatalf("非 multiple 输入收到多文件应报 upload_multiple_not_allowed，实际 %v", err)
	}
	if len(res.Snapshots) != 2 || len(res.Artifacts) != 0 {
		t.Fatalf("拒绝请求应保留快照且不产生产物：%+v", res)
	}
	if got := len(conn.callsBy("DOM.setFileInputFiles")); got != 1 {
		t.Fatalf("拒绝请求不得调用 DOM.setFileInputFiles，当前调用次数=%d", got)
	}
	audits := rec.Audits()
	last := audits[len(audits)-1]
	if last.Result != core.AuditResultDenied || last.ErrorCode != core.CodeUploadMultipleNotAllowed {
		t.Fatalf("多文件拒绝审计异常：%+v", last)
	}
	assertInterceptCleanup(t, conn)

	// 清理后同一页面仍可发起新的上传，证明不残留拦截/等待状态。
	emitChooserAfterClick(conn, localTestTargetID, string(core.FileChooserSelectSingle), 704)
	if _, err := p.Upload(context.Background(), p.Locator("#one"), []string{one}, core.UploadOptions{Timeout: 2 * time.Second}); err != nil {
		t.Fatalf("拒绝后再次上传失败：%v", err)
	}
	if got := len(conn.callsBy("DOM.setFileInputFiles")); got != 2 {
		t.Fatalf("恢复后上传应再次调用 DOM.setFileInputFiles，实际 %d", got)
	}
}

func TestUploadRejectsBeforeDOMCommand(t *testing.T) {
	root := t.TempDir()
	outsideDir := t.TempDir()
	file := filepath.Join(root, "note.txt")
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	writeLocalTestFile(t, file, "12345678")
	writeLocalTestFile(t, outsideFile, "secret")
	sep := string(filepath.Separator)
	dotdot := root + sep + ".." + sep + filepath.Base(outsideDir) + sep + filepath.Base(outsideFile)
	escapeRel, relErr := filepath.Rel(root, outsideFile)
	if relErr != nil || !strings.Contains(dotdot, "..") || !strings.Contains(escapeRel, "..") ||
		!sameLocalTestPath(canonicalLocalTestPath(t, dotdot), canonicalLocalTestPath(t, outsideFile)) {
		t.Fatalf("构造 .. 逃逸路径失败：dotdot=%q rel=%q err=%v", dotdot, escapeRel, relErr)
	}

	cases := []struct {
		name      string
		readOnly  bool
		caps      core.Capability
		files     []string
		opt       core.UploadOptions
		wantCode  core.Code
		wantSnaps int
	}{
		{
			name: "outside whitelist", caps: core.CapabilitiesM2 | core.CapabilityFileUpload,
			files: []string{outsideFile}, wantCode: core.CodePathNotAllowed, wantSnaps: 1,
		},
		{
			name: "dotdot escape", caps: core.CapabilitiesM2 | core.CapabilityFileUpload,
			files: []string{dotdot}, wantCode: core.CodePathNotAllowed, wantSnaps: 1,
		},
		{
			name: "relative dotdot escape", caps: core.CapabilitiesM2 | core.CapabilityFileUpload,
			files: []string{escapeRel}, wantCode: core.CodePathNotAllowed, wantSnaps: 1,
		},
		{
			name: "over max size", caps: core.CapabilitiesM2 | core.CapabilityFileUpload,
			files: []string{file}, opt: core.UploadOptions{MaxFileSize: 4}, wantCode: core.CodeUploadFileTooLarge, wantSnaps: 1,
		},
		{
			name: "type not allowed", caps: core.CapabilitiesM2 | core.CapabilityFileUpload,
			files: []string{file}, opt: core.UploadOptions{AllowedTypes: []string{"image/*"}}, wantCode: core.CodeUploadTypeNotAllowed, wantSnaps: 1,
		},
		{
			name: "extension not allowed", caps: core.CapabilitiesM2 | core.CapabilityFileUpload,
			files: []string{file}, opt: core.UploadOptions{AllowedExtensions: []string{"png"}}, wantCode: core.CodeUploadExtensionNotAllowed, wantSnaps: 1,
		},
		{
			name: "readonly", readOnly: true, caps: core.CapabilitiesM2 | core.CapabilityFileUpload,
			files: []string{file}, wantCode: core.CodeReadOnly, wantSnaps: 1,
		},
		{
			name: "capability missing", caps: core.CapabilitiesM2,
			files: []string{file}, wantCode: core.CodeUnsupported, wantSnaps: 1,
		},
		{
			name: "empty files", caps: core.CapabilitiesM2 | core.CapabilityFileUpload,
			files: nil, wantCode: core.CodeInvalidUpload, wantSnaps: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, conn, rec := newUploadTestPage(t, root, tc.readOnly, tc.caps)
			res, err := p.Upload(context.Background(), p.Locator("#one"), tc.files, tc.opt)
			if !core.IsCode(err, tc.wantCode) {
				t.Fatalf("错误码不匹配：err=%v want=%s", err, tc.wantCode)
			}
			if len(res.Snapshots) != tc.wantSnaps || len(res.Artifacts) != 0 {
				t.Fatalf("拒绝结果快照/产物数量异常：snapshots=%d artifacts=%d wantSnapshots=%d", len(res.Snapshots), len(res.Artifacts), tc.wantSnaps)
			}
			if got := len(conn.callsBy("DOM.setFileInputFiles")); got != 0 {
				t.Fatalf("拒绝请求不得调用 DOM.setFileInputFiles，实际 %d", got)
			}
			if got := len(conn.callsBy("Page.setInterceptFileChooserDialog")); got != 0 {
				t.Fatalf("预校验阶段拒绝不应启用拦截，实际调用 %d 次", got)
			}
			if tc.wantSnaps > 0 {
				wantPath, wantName, wantSize := file, "note.txt", int64(8)
				if tc.name == "outside whitelist" || tc.name == "dotdot escape" || tc.name == "relative dotdot escape" {
					wantPath, wantName, wantSize = outsideFile, "secret.txt", int64(6)
				}
				assertUploadSnapshot(t, res.Snapshots[0], wantPath, wantName, wantSize, "text/plain")
			}
			audits := rec.Audits()
			if len(audits) != 1 {
				t.Fatalf("拒绝审计条数=%d，期望 1：%+v", len(audits), audits)
			}
			assertUploadAudit(t, audits[0], core.AuditResultDenied, tc.wantCode)
		})
	}
}

func TestFileChooserUploadRejectsSymlinkAndJunctionEscape(t *testing.T) {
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

			p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
			res, err := p.Upload(context.Background(), p.Locator("#one"), []string{filepath.Join(link, "secret.txt")}, core.UploadOptions{Timeout: time.Second})
			if !core.IsCode(err, core.CodePathNotAllowed) {
				t.Fatalf("经链接逃逸应报 path_not_allowed，实际 %v", err)
			}
			if len(res.Snapshots) != 1 || len(res.Artifacts) != 0 || len(conn.callsBy("DOM.setFileInputFiles")) != 0 ||
				len(conn.callsBy("Page.setInterceptFileChooserDialog")) != 0 {
				t.Fatalf("链接逃逸应返回快照且不产生浏览器副作用：res=%+v", res)
			}
			if snap := res.Snapshots[0]; !filepath.IsAbs(snap.SourcePath) || snap.FileName != "secret.txt" ||
				snap.Size != int64(len("outside-secret")) || snap.Type != "text/plain" {
				t.Fatalf("链接逃逸来源快照字段异常：%+v", snap)
			}
			audits := rec.Audits()
			if len(audits) != 1 {
				t.Fatalf("链接逃逸审计条数=%d，期望 1：%+v", len(audits), audits)
			}
			assertUploadAudit(t, audits[0], core.AuditResultDenied, core.CodePathNotAllowed)
		})
	}
}

func TestUploadLimitsDisabledAndAllowlists(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "note.txt")
	writeLocalTestFile(t, file, "hello")

	cases := []struct {
		name string
		opt  core.UploadOptions
	}{
		{"zero and empty disabled", core.UploadOptions{Timeout: 2 * time.Second}},
		{"allowed wildcard type and extension", core.UploadOptions{
			Timeout: 2 * time.Second, AllowedTypes: []string{"TEXT/PLAIN; charset=utf-8", "image/*"}, AllowedExtensions: []string{"TXT"},
		}},
		{"blank allowlist entries disabled", core.UploadOptions{
			Timeout: 2 * time.Second, AllowedTypes: []string{"", "  "}, AllowedExtensions: []string{"", "  "},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, conn, _ := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
			emitChooserAfterClick(conn, localTestTargetID, string(core.FileChooserSelectSingle), 710)
			res, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, tc.opt)
			if err != nil {
				t.Fatalf("Upload: %v", err)
			}
			if len(res.Artifacts) != 1 || len(conn.callsBy("DOM.setFileInputFiles")) != 1 {
				t.Fatalf("应放行并调用一次设置文件：res=%+v", res)
			}
			assertInterceptCleanup(t, conn)
		})
	}
}

func TestFileChooserUploadCleanupOnTimeoutCancelNavigationAndFailure(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "note.txt")
	writeLocalTestFile(t, file, "content")

	t.Run("timeout no chooser", func(t *testing.T) {
		p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
		res, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: 500 * time.Millisecond})
		if !core.IsCode(err, core.CodeUploadNoFileChooser) {
			t.Fatalf("未收到选择器事件应报 upload_no_file_chooser，实际 %v", err)
		}
		if len(res.Artifacts) != 0 || len(conn.callsBy("DOM.setFileInputFiles")) != 0 {
			t.Fatalf("超时不应产生上传副作用：%+v", res)
		}
		assertInterceptCleanup(t, conn)
		audits := rec.Audits()
		if len(audits) != 1 || audits[0].Result != core.AuditResultFailed || audits[0].ErrorCode != core.CodeUploadNoFileChooser {
			t.Fatalf("超时审计异常：%+v", audits)
		}

		// 新请求不受旧的超时等待影响。
		emitChooserAfterClick(conn, localTestTargetID, string(core.FileChooserSelectSingle), 720)
		if _, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: 2 * time.Second}); err != nil {
			t.Fatalf("超时后的新上传失败：%v", err)
		}
	})

	t.Run("context cancel", func(t *testing.T) {
		p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := p.Upload(ctx, p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: 2 * time.Second})
			done <- err
		}()
		waitInterceptState(t, conn, true)
		cancel()
		err := <-done
		if !core.IsCode(err, core.CodeCanceled) {
			t.Fatalf("取消应报 canceled，实际 %v", err)
		}
		assertInterceptCleanup(t, conn)
		if len(conn.callsBy("DOM.setFileInputFiles")) != 0 {
			t.Fatal("取消不应调用 DOM.setFileInputFiles")
		}
		if audits := rec.Audits(); len(audits) != 1 || audits[0].ErrorCode != core.CodeCanceled {
			t.Fatalf("取消审计异常：%+v", audits)
		}
	})

	t.Run("navigation clears wait", func(t *testing.T) {
		p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
		done := make(chan error, 1)
		go func() {
			_, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: 2 * time.Second})
			done <- err
		}()
		waitInterceptState(t, conn, true)
		conn.emit("Page.frameNavigated", map[string]interface{}{
			"frame": map[string]interface{}{
				"id": localTestTargetID, "parentId": "", "loaderId": "loader-next", "url": "http://example.test/next",
			},
		})
		err := <-done
		if !core.IsCode(err, core.CodeDetached) {
			t.Fatalf("导航应清除等待并报 detached，实际 %v", err)
		}
		assertInterceptCleanup(t, conn)
		if len(conn.callsBy("DOM.setFileInputFiles")) != 0 {
			t.Fatal("导航后不应调用 DOM.setFileInputFiles")
		}
		if audits := rec.Audits(); len(audits) != 1 || audits[0].ErrorCode != core.CodeDetached {
			t.Fatalf("导航取消审计异常：%+v", audits)
		}
	})

	t.Run("strict mode trigger", func(t *testing.T) {
		p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
		conn.mu.Lock()
		conn.matches = []map[string]interface{}{protoMatch(conn.rect), protoMatch(conn.rect)}
		conn.mu.Unlock()
		if _, err := p.Upload(context.Background(), p.Locator("button"), []string{file}, core.UploadOptions{Timeout: time.Second}); !core.IsCode(err, core.CodeStrictMode) {
			t.Fatalf("多匹配触发定位器应遵循严格模式，实际 %v", err)
		}
		assertInterceptCleanup(t, conn)
		if len(conn.callsBy("DOM.setFileInputFiles")) != 0 {
			t.Fatal("严格模式失败不应设置文件")
		}
		if audits := rec.Audits(); len(audits) != 1 || audits[0].ErrorCode != core.CodeStrictMode {
			t.Fatalf("严格模式审计异常：%+v", audits)
		}
	})

	t.Run("DOM command error", func(t *testing.T) {
		p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
		emitChooserAfterClick(conn, localTestTargetID, string(core.FileChooserSelectSingle), 721)
		conn.mu.Lock()
		conn.callErr = map[string]error{"DOM.setFileInputFiles": errors.New("cdp set failed")}
		conn.mu.Unlock()
		res, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: time.Second})
		if !core.IsCode(err, core.CodeUploadFailed) {
			t.Fatalf("DOM 设置失败应报 upload_failed，实际 %v", err)
		}
		if len(res.Artifacts) != 0 {
			t.Fatalf("失败请求不应返回产物：%+v", res)
		}
		assertInterceptCleanup(t, conn)
		if audits := rec.Audits(); len(audits) != 1 || audits[0].ErrorCode != core.CodeUploadFailed {
			t.Fatalf("DOM 设置失败审计异常：%+v", audits)
		}
	})
}

func TestFileChooserWaitRequiresArmedMatchingFrame(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "note.txt")
	writeLocalTestFile(t, file, "hello")
	p, conn, _ := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
	w := p.beginFileChooserWait()
	defer p.endFileChooserWait(w)

	emit := func(frameID string) {
		conn.emit("Page.fileChooserOpened", map[string]interface{}{
			"frameId": frameID, "mode": string(core.FileChooserSelectSingle), "backendNodeId": 900,
		})
	}
	expectNoEvent := func(stage string) {
		t.Helper()
		select {
		case ev := <-w.events:
			t.Fatalf("%s 不应接收 chooser 事件：%+v", stage, ev)
		default:
		}
	}
	emit(localTestTargetID)
	expectNoEvent("未 arm")
	w.arm(localTestTargetID, nil)
	emit(uploadMismatchFrameID)
	expectNoEvent("frame 不匹配")
	emit(localTestTargetID)
	select {
	case ev := <-w.events:
		if ev.FrameID != localTestTargetID || ev.BackendNodeID != 900 || ev.Mode != string(core.FileChooserSelectSingle) {
			t.Fatalf("匹配事件内容异常：%+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("匹配 frame 的 chooser 事件未送达")
	}
}

func TestUploadRejectsMismatchedChooserFrame(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "note.txt")
	writeLocalTestFile(t, file, "hello")
	p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
	emitChooserAfterClick(conn, uploadMismatchFrameID, string(core.FileChooserSelectSingle), 730)
	res, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: 250 * time.Millisecond})
	if !core.IsCode(err, core.CodeUploadNoFileChooser) {
		t.Fatalf("不匹配 frame 的 chooser 应被忽略并最终超时，实际 %v", err)
	}
	if len(res.Artifacts) != 0 || len(conn.callsBy("DOM.setFileInputFiles")) != 0 {
		t.Fatalf("不匹配 frame 不应设置文件：%+v", res)
	}
	assertInterceptCleanup(t, conn)
	audits := rec.Audits()
	if len(audits) != 1 {
		t.Fatalf("审计条数=%d，期望 1", len(audits))
	}
	assertUploadAudit(t, audits[0], core.AuditResultFailed, core.CodeUploadNoFileChooser)
}

func TestFileChooserWaitFrameCancellationScope(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
	p.frames = newFrameRegistry(p.ID(), conn)
	p.frames.root.ready = true
	const (
		childFrame     = "f0000051"
		parentFrame    = "f0000052"
		unrelatedFrame = "f0000053"
	)
	p.frames.frames[p.ID()] = &frameState{frameInfo: frameInfo{ID: p.ID(), LoaderID: "l-root"}, session: p.frames.root}
	p.frames.frames[parentFrame] = &frameState{frameInfo: frameInfo{ID: parentFrame, ParentID: p.ID(), LoaderID: "l-parent"}, session: p.frames.root}
	p.frames.frames[childFrame] = &frameState{frameInfo: frameInfo{ID: childFrame, ParentID: parentFrame, LoaderID: "l-child"}, session: p.frames.root}
	p.frames.frames[unrelatedFrame] = &frameState{frameInfo: frameInfo{ID: unrelatedFrame, ParentID: p.ID(), LoaderID: "l-unrelated"}, session: p.frames.root}

	t.Run("unrelated frame navigation keeps wait", func(t *testing.T) {
		w := p.beginFileChooserWait()
		defer p.endFileChooserWait(w)
		w.arm(childFrame, p.frames.root)
		raw, _ := json.Marshal(map[string]interface{}{"frame": map[string]interface{}{
			"id": unrelatedFrame, "parentId": p.ID(), "loaderId": "l-unrelated-2", "url": "http://example.test/ad",
		}})
		p.handleFrameEvent(p.frames.root, "Page.frameNavigated", raw)
		select {
		case <-w.cancel:
			t.Fatal("无关 frame 导航不应取消等待")
		default:
		}
	})

	t.Run("ancestor frame navigation cancels wait", func(t *testing.T) {
		w := p.beginFileChooserWait()
		defer p.endFileChooserWait(w)
		w.arm(childFrame, p.frames.root)
		raw, _ := json.Marshal(map[string]interface{}{"frame": map[string]interface{}{
			"id": parentFrame, "parentId": p.ID(), "loaderId": "l-parent-2", "url": "http://example.test/parent",
		}})
		p.handleFrameEvent(p.frames.root, "Page.frameNavigated", raw)
		select {
		case <-w.cancel:
		default:
			t.Fatal("目标 frame 的祖先导航应取消等待")
		}
	})

	t.Run("target frame detach cancels wait", func(t *testing.T) {
		w := p.beginFileChooserWait()
		defer p.endFileChooserWait(w)
		w.arm(childFrame, p.frames.root)
		p.handleFrameEvent(p.frames.root, "Page.frameDetached", json.RawMessage(`{"frameId":"`+childFrame+`","reason":"remove"}`))
		select {
		case <-w.cancel:
		default:
			t.Fatal("目标 frame detach 应取消等待")
		}
	})

	t.Run("OOPIF session detach only cancels matching target session", func(t *testing.T) {
		w := p.beginFileChooserWait()
		defer p.endFileChooserWait(w)
		targetSession := &frameSession{conn: conn, id: "s-target", root: childFrame}
		otherSession := &frameSession{conn: conn, id: "s-other", root: unrelatedFrame}
		w.arm(childFrame, targetSession)
		p.cancelFileChooserWaitForDetachedSession(otherSession)
		select {
		case <-w.cancel:
			t.Fatal("无关 session detach 不应取消等待")
		default:
		}
		p.cancelFileChooserWaitForDetachedSession(targetSession)
		select {
		case <-w.cancel:
		default:
			t.Fatal("目标 session detach 应取消等待")
		}
	})
}

func TestFileChooserOpenedRequiresTargetSession(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
	p.frames = newFrameRegistry(p.ID(), conn)
	p.frames.root.ready = true
	const childFrame = "f0000061"
	childSess := &frameSession{conn: conn, id: "s-child", root: childFrame}
	p.frames.frames[childFrame] = &frameState{frameInfo: frameInfo{ID: childFrame, LoaderID: "l-child"}, session: childSess}
	w := p.beginFileChooserWait()
	defer p.endFileChooserWait(w)
	w.arm(childFrame, childSess)
	raw := func(frameID string) json.RawMessage {
		b, _ := json.Marshal(map[string]interface{}{"frameId": frameID, "mode": "selectSingle", "backendNodeId": 880})
		return b
	}
	p.handleFileChooserOpened(p.frames.root, raw(childFrame))
	select {
	case ev := <-w.events:
		t.Fatalf("错误 session 事件不应被接收：%+v", ev)
	default:
	}
	p.handleFileChooserOpened(childSess, raw(localTestTargetID))
	select {
	case ev := <-w.events:
		t.Fatalf("错误 frame 事件不应被接收：%+v", ev)
	default:
	}
	p.handleFileChooserOpened(childSess, raw(childFrame))
	select {
	case ev := <-w.events:
		if ev.FrameID != childFrame || ev.Session != childSess || ev.BackendNodeID != 880 {
			t.Fatalf("事件内容异常：%+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("正确 session/frame 事件未送达")
	}
}

func TestFileChooserWaitDynamicSessionAndCleanup(t *testing.T) {
	root := t.TempDir()
	p, conn, _ := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
	w := p.beginFileChooserWait()
	defer p.endFileChooserWait(w)
	if err := w.enableInitial(context.Background(), p); err != nil {
		t.Fatalf("enableInitial: %v", err)
	}
	childConn := newProtoConn()
	child := &frameSession{conn: childConn, id: "child-session", root: uploadMismatchFrameID}
	p.noteFrameSessionReady(child)
	p.noteFrameSessionReady(child)
	if states := chooserInterceptStates(childConn); len(states) != 1 || !states[0] {
		t.Fatalf("动态 session 应恰好启用一次拦截：%v", states)
	}
	w.disableAll(p)
	if states := chooserInterceptStates(conn); len(states) < 2 || !states[0] || states[len(states)-1] {
		t.Fatalf("root 拦截未正确清理：%v", states)
	}
	if states := chooserInterceptStates(childConn); len(states) != 2 || !states[0] || states[1] {
		t.Fatalf("动态 session 拦截未正确清理：%v", states)
	}
	if err := w.ensureSession(context.Background(), p, child); err == nil {
		t.Fatal("已关闭等待不应再启用 session")
	}

	// frames 模式下 Click 钩子应补启用目标 OOPIF session 并 arm 同一 frame/session。
	p2, conn2, _ := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
	p2.frames = newFrameRegistry(p2.ID(), conn2)
	p2.frames.root.ready = true
	w2 := p2.beginFileChooserWait()
	defer p2.endFileChooserWait(w2)
	childConn2 := newProtoConn()
	child2 := &frameSession{conn: childConn2, id: "s-child2", root: uploadMismatchFrameID}
	ctx := withFileChooserWait(context.Background(), w2)
	if err := p2.prepareFileChooserClick(ctx, locatorRoute{frameID: uploadMismatchFrameID, world: frameWorld{session: child2}}); err != nil {
		t.Fatalf("prepareFileChooserClick: %v", err)
	}
	if states := chooserInterceptStates(childConn2); len(states) != 1 || !states[0] {
		t.Fatalf("prepareFileChooserClick 未启用目标 session 拦截：%v", states)
	}
	if !w2.accepts(uploadMismatchFrameID, child2) || w2.accepts(localTestTargetID, p2.frames.root) {
		t.Fatal("prepareFileChooserClick 未绑定到目标 frame/session")
	}
	w2.disableAll(p2)
}

func TestUploadRevalidatesSourceBeforeDOMCommand(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "note.txt")

	t.Run("becomes too large after precheck", func(t *testing.T) {
		writeLocalTestFile(t, file, "1234")
		p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
		emitChooserAfterClick(conn, localTestTargetID, string(core.FileChooserSelectSingle), 740)
		var swapped int32
		conn.mu.Lock()
		prev := conn.onCall
		conn.onCall = func(method string) {
			if method == "Input.dispatchMouseEvent" && atomic.CompareAndSwapInt32(&swapped, 0, 1) {
				_ = os.WriteFile(file, []byte("12345678"), 0o600)
			}
			prev(method)
		}
		conn.mu.Unlock()
		res, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: time.Second, MaxFileSize: 4})
		if !core.IsCode(err, core.CodeUploadFileTooLarge) {
			t.Fatalf("设置文件前超限应报 upload_file_too_large，实际 %v", err)
		}
		if len(conn.callsBy("DOM.setFileInputFiles")) != 0 || len(res.Artifacts) != 0 {
			t.Fatalf("重校验拒绝不应设置文件或产生产物：res=%+v", res)
		}
		if len(res.Snapshots) != 1 || res.Snapshots[0].Size != 8 {
			t.Fatalf("拒绝快照应反映重新读取的元数据：%+v", res.Snapshots)
		}
		assertInterceptCleanup(t, conn)
		audits := rec.Audits()
		if len(audits) != 1 {
			t.Fatalf("审计条数=%d，期望 1", len(audits))
		}
		assertUploadAudit(t, audits[0], core.AuditResultDenied, core.CodeUploadFileTooLarge)
	})

	t.Run("metadata changes within limits", func(t *testing.T) {
		writeLocalTestFile(t, file, "1234")
		p, conn, rec := newUploadTestPage(t, root, false, core.CapabilitiesM2|core.CapabilityFileUpload)
		emitChooserAfterClick(conn, localTestTargetID, string(core.FileChooserSelectSingle), 741)
		var swapped int32
		conn.mu.Lock()
		prev := conn.onCall
		conn.onCall = func(method string) {
			if method == "Input.dispatchMouseEvent" && atomic.CompareAndSwapInt32(&swapped, 0, 1) {
				_ = os.WriteFile(file, []byte("12345"), 0o600)
			}
			prev(method)
		}
		conn.mu.Unlock()
		res, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: time.Second})
		if !core.IsCode(err, core.CodeUploadFailed) {
			t.Fatalf("设置文件前来源变化应报 upload_failed，实际 %v", err)
		}
		if len(conn.callsBy("DOM.setFileInputFiles")) != 0 || len(res.Artifacts) != 0 {
			t.Fatalf("来源变化拒绝不应设置文件：res=%+v", res)
		}
		if len(res.Snapshots) != 1 || res.Snapshots[0].Size != 5 {
			t.Fatalf("来源变化后快照应为最新大小：%+v", res.Snapshots)
		}
		assertInterceptCleanup(t, conn)
		audits := rec.Audits()
		if len(audits) != 1 {
			t.Fatalf("审计条数=%d，期望 1", len(audits))
		}
		assertUploadAudit(t, audits[0], core.AuditResultFailed, core.CodeUploadFailed)
	})
}

type uploadReleaseErrorConn struct {
	*protoConn
	releaseOnce sync.Once
	release     chan struct{}
	fired       int32
}

func (c *uploadReleaseErrorConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	if method == "DOM.setFileInputFiles" {
		c.releaseOnce.Do(func() { close(c.release) })
		return c.protoConn.Call(ctx, method, params, out)
	}
	if method == "Input.dispatchMouseEvent" {
		if m, ok := params.(map[string]interface{}); ok && m["type"] == "mouseReleased" && atomic.CompareAndSwapInt32(&c.fired, 0, 1) {
			c.protoConn.emit("Page.fileChooserOpened", map[string]interface{}{
				"frameId": localTestTargetID, "mode": string(core.FileChooserSelectSingle), "backendNodeId": 750,
			})
			select {
			case <-c.release:
			case <-ctx.Done():
				return ctx.Err()
			}
			return errors.New("mouse release response lost")
		}
	}
	return c.protoConn.Call(ctx, method, params, out)
}

func TestUploadRollsBackInputOnLateClickError(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "note.txt")
	writeLocalTestFile(t, file, "hello")
	rec := &core.Recorder{}
	opts := uploadTestEngineOptions(root, false)
	opts.Observer = rec
	eng := newProtoEngine(opts, core.CapabilitiesM2|core.CapabilityFileUpload)
	base := newProtoConn()
	conn := &uploadReleaseErrorConn{protoConn: base, release: make(chan struct{})}
	p := newPage(eng, Target{ID: localTestTargetID, Type: "page", URL: base.url}, conn, "", false)
	conn.OnEvent(p.handleEvent)
	t.Cleanup(func() { p.markClosed("test cleanup") })

	res, err := p.Upload(context.Background(), p.Locator("#one"), []string{file}, core.UploadOptions{Timeout: 2 * time.Second})
	if err == nil || !strings.Contains(err.Error(), "mouse release response lost") {
		t.Fatalf("click 后置错误应返回，实际 %v", err)
	}
	if len(res.Artifacts) != 0 {
		t.Fatalf("失败请求不应返回产物：%+v", res)
	}
	calls := base.callsBy("DOM.setFileInputFiles")
	if len(calls) != 2 {
		t.Fatalf("DOM.setFileInputFiles 应包含设置与回滚两次调用，实际 %d：%+v", len(calls), calls)
	}
	setFiles, ok := calls[0].Params["files"].([]string)
	if !ok || len(setFiles) != 1 {
		t.Fatalf("首次设置 files 参数异常：%#v", calls[0].Params["files"])
	}
	rollbackFiles, ok := calls[1].Params["files"].([]string)
	if !ok || len(rollbackFiles) != 0 {
		t.Fatalf("回滚应传入空 files，实际 %#v", calls[1].Params["files"])
	}
	assertInterceptCleanup(t, base)
	audits := rec.Audits()
	if len(audits) != 1 || audits[0].Result != core.AuditResultFailed || audits[0].TargetID != localTestTargetID ||
		audits[0].PageID != localTestTargetID || audits[0].FrameID != localTestTargetID || audits[0].Timestamp.IsZero() || audits[0].Duration < 0 {
		t.Fatalf("后置失败审计异常：%+v", audits)
	}
}
