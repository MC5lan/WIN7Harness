//go:build windows

package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
)

func writeM3UploadFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写入上传 fixture 失败：%v", err)
	}
	return path
}

func waitM3UploadEval[T comparable](t *testing.T, ctx context.Context, p interface {
	EvalJS(context.Context, string, interface{}) error
}, expr string, want T) {
	t.Helper()
	var last T
	for {
		var got T
		if err := p.EvalJS(ctx, expr, &got); err == nil && got == want {
			return
		} else if err == nil {
			last = got
		}
		if ctx.Err() != nil {
			t.Fatalf("等待 %s 超时（期望 %v，最近 %v）", expr, want, last)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

func assertM3RejectedSnapshot(t *testing.T, res pwcore.UploadResult, name string, size int64, typ string) {
	t.Helper()
	if len(res.Snapshots) != 1 {
		t.Fatalf("拒绝结果应返回 1 条来源快照：%+v", res.Snapshots)
	}
	snap := res.Snapshots[0]
	if !filepath.IsAbs(snap.SourcePath) || snap.FileName != name || snap.Size != size || snap.Type != typ {
		t.Fatalf("拒绝来源快照字段异常：%+v，期望 name=%q size=%d type=%q", snap, name, size, typ)
	}
	if len(res.Artifacts) != 0 {
		t.Fatalf("拒绝结果不应包含产物：%+v", res.Artifacts)
	}
}

func TestM3E2EUpload(t *testing.T) {
	requireChromium109(t)
	srv := fixtureServer(t)
	root := t.TempDir()
	outsideDir := t.TempDir()
	single := writeM3UploadFixture(t, root, "single.txt", "single-content-43")
	second := writeM3UploadFixture(t, root, "second.txt", "second-content-43")
	outside := writeM3UploadFixture(t, outsideDir, "outside.txt", "outside-content-43")

	cfg := e2eConfig()
	cfg.AllowedLocalPaths = []string{root}
	m := e2eManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	p, err := m.CorePage(ctx, cfg)
	if err != nil {
		t.Fatalf("CorePage: %v", err)
	}
	loadMultipart := func(t *testing.T) {
		t.Helper()
		if err := p.Goto(ctx, srv.URL+"/multipart.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("打开 multipart.html 失败：%v", err)
		}
	}

	t.Run("single file and zero limits", func(t *testing.T) {
		loadMultipart(t)
		res, err := p.Upload(ctx, p.Locator("#one"), []string{single}, pwcore.UploadOptions{Timeout: 8 * time.Second})
		if err != nil {
			t.Fatalf("单文件上传失败：%v", err)
		}
		if res.Mode != pwcore.FileChooserSelectSingle || res.FrameID == "" || len(res.Snapshots) != 1 || len(res.Artifacts) != 1 {
			t.Fatalf("单文件上传结果异常：%+v", res)
		}
		name := evalValue[string](t, p, "document.getElementById('one').files[0].name")
		content := evalValue[string](t, p, "(async()=>await document.getElementById('one').files[0].text())()")
		if name != "single.txt" || content != "single-content-43" {
			t.Fatalf("页面读取到的文件异常：name=%q content=%q", name, content)
		}
	})

	t.Run("multiple files", func(t *testing.T) {
		loadMultipart(t)
		res, err := p.Upload(ctx, p.Locator("#many").First(), []string{single, second}, pwcore.UploadOptions{
			Timeout: 8 * time.Second, MaxFileSize: 0, AllowedTypes: []string{}, AllowedExtensions: []string{},
		})
		if err != nil {
			t.Fatalf("多文件上传失败：%v", err)
		}
		if res.Mode != pwcore.FileChooserSelectMultiple || len(res.Snapshots) != 2 || len(res.Artifacts) != 2 {
			t.Fatalf("多文件上传结果异常：%+v", res)
		}
		names := evalValue[[]string](t, p, "Array.from(document.getElementById('many').files).map(function(f){return f.name})")
		contents := evalValue[[]string](t, p, "(async()=>Promise.all(Array.from(document.getElementById('many').files).map(function(f){return f.text()})))()")
		if len(names) != 2 || names[0] != "single.txt" || names[1] != "second.txt" ||
			len(contents) != 2 || contents[0] != "single-content-43" || contents[1] != "second-content-43" {
			t.Fatalf("多文件 FileList 异常：names=%v contents=%v", names, contents)
		}
	})

	t.Run("non multiple rejects without partial assignment", func(t *testing.T) {
		loadMultipart(t)
		res, err := p.Upload(ctx, p.Locator("#one"), []string{single, second}, pwcore.UploadOptions{Timeout: 8 * time.Second})
		if !pwcore.IsCode(err, pwcore.CodeUploadMultipleNotAllowed) {
			t.Fatalf("非 multiple 多文件应报 upload_multiple_not_allowed，实际 %v", err)
		}
		if len(res.Artifacts) != 0 || len(res.Snapshots) != 2 {
			t.Fatalf("拒绝请求结果异常：%+v", res)
		}
		if count := evalValue[int](t, p, "document.getElementById('one').files.length"); count != 0 {
			t.Fatalf("拒绝后不应产生部分赋值，files.length=%d", count)
		}
		// 拒绝也必须清理拦截状态，后续上传仍可用。
		if _, err := p.Upload(ctx, p.Locator("#one"), []string{single}, pwcore.UploadOptions{Timeout: 8 * time.Second}); err != nil {
			t.Fatalf("拒绝后再次上传失败：%v", err)
		}
		if name := evalValue[string](t, p, "document.getElementById('one').files[0].name"); name != "single.txt" {
			t.Fatalf("拒绝后的新上传未生效：%q", name)
		}
	})

	t.Run("hidden input via normal page action", func(t *testing.T) {
		loadMultipart(t)
		if display := evalValue[string](t, p, "getComputedStyle(document.getElementById('hidden-file')).display"); display != "none" {
			t.Fatalf("fixture 的隐藏 input 不是 display:none：%q", display)
		}
		if _, err := p.Upload(ctx, p.Locator("#pick-hidden"), []string{single}, pwcore.UploadOptions{Timeout: 8 * time.Second}); err != nil {
			t.Fatalf("隐藏 input 经正常按钮触发上传失败：%v", err)
		}
		name := evalValue[string](t, p, "document.getElementById('hidden-file').files[0].name")
		content := evalValue[string](t, p, "(async()=>await document.getElementById('hidden-file').files[0].text())()")
		if name != "single.txt" || content != "single-content-43" {
			t.Fatalf("隐藏 input 上传结果异常：name=%q content=%q", name, content)
		}
	})

	t.Run("strict mode and shadow scope", func(t *testing.T) {
		loadMultipart(t)
		if _, err := p.Upload(ctx, p.Locator("button"), []string{single}, pwcore.UploadOptions{Timeout: 2 * time.Second}); !pwcore.IsCode(err, pwcore.CodeStrictMode) {
			t.Fatalf("多匹配触发定位器应报 strict_mode_violation，实际 %v", err)
		}

		if err := p.EvalJS(ctx, `(function(){
  var old = document.getElementById('e2e-upload-shadow');
  if (old) old.remove();
  var host = document.createElement('div');
  host.id = 'e2e-upload-shadow';
  document.body.appendChild(host);
  var root = host.attachShadow({mode:'open'});
  root.innerHTML = '<input id="shadow-file" type="file">';
})()`, nil); err != nil {
			t.Fatalf("创建 open shadow 上传控件失败：%v", err)
		}
		if _, err := p.Upload(ctx, p.Locator("#shadow-file"), []string{single}, pwcore.UploadOptions{Timeout: 8 * time.Second}); err != nil {
			t.Fatalf("open shadow 内上传失败：%v", err)
		}
		name := evalValue[string](t, p, "document.getElementById('e2e-upload-shadow').shadowRoot.getElementById('shadow-file').files[0].name")
		if name != "single.txt" {
			t.Fatalf("open shadow 上传结果异常：%q", name)
		}
	})

	t.Run("frame scope", func(t *testing.T) {
		loadMultipart(t)
		if err := p.EvalJS(ctx, `(function(){
  var f = document.getElementById('upload-target');
  f.srcdoc = '<!doctype html><input id="frame-file" type="file">';
})()`, nil); err != nil {
			t.Fatalf("设置 iframe srcdoc 失败：%v", err)
		}
		waitM3UploadEval(t, ctx, p, "!!(document.getElementById('upload-target').contentDocument && document.getElementById('upload-target').contentDocument.getElementById('frame-file'))", true)
		frameLoc := p.Frame("#upload-target").Locator("#frame-file")
		if err := frameLoc.Wait(ctx, pwcore.StateAttached, pwcore.ActionOptions{Timeout: 5 * time.Second}); err != nil {
			t.Fatalf("等待 frame 上传控件失败：%v", err)
		}
		res, err := p.Upload(ctx, frameLoc, []string{single}, pwcore.UploadOptions{Timeout: 8 * time.Second})
		if err != nil {
			t.Fatalf("frame 内上传失败：%v", err)
		}
		if res.FrameID == "" || res.FrameID == p.ID() {
			t.Fatalf("frame 上传应关联子 frame：res.FrameID=%q page=%q", res.FrameID, p.ID())
		}
		name := evalValue[string](t, p, "document.getElementById('upload-target').contentDocument.getElementById('frame-file').files[0].name")
		if name != "single.txt" {
			t.Fatalf("frame 上传结果异常：%q", name)
		}
	})

	t.Run("outside and traversal rejections", func(t *testing.T) {
		loadMultipart(t)
		sep := string(filepath.Separator)
		dotdot := root + sep + ".." + sep + filepath.Base(outsideDir) + sep + filepath.Base(outside)
		if !strings.Contains(dotdot, "..") {
			t.Fatalf("构造 .. 逃逸路径失败：dotdot=%q", dotdot)
		}
		for _, raw := range []string{outside, dotdot} {
			res, err := p.Upload(ctx, p.Locator("#one"), []string{raw}, pwcore.UploadOptions{Timeout: 5 * time.Second})
			if !pwcore.IsCode(err, pwcore.CodePathNotAllowed) {
				t.Fatalf("越界路径 %q 应报 path_not_allowed，实际 %v", raw, err)
			}
			assertM3RejectedSnapshot(t, res, "outside.txt", int64(len("outside-content-43")), "text/plain")
			if count := evalValue[int](t, p, "document.getElementById('one').files.length"); count != 0 {
				t.Fatalf("越界拒绝后 files.length=%d", count)
			}
		}
	})

	t.Run("junction escape rejection", func(t *testing.T) {
		loadMultipart(t)
		link := filepath.Join(root, "upload-junction")
		_ = os.Remove(link)
		out, err := exec.Command("cmd", "/C", "mklink", "/J", link, outsideDir).CombinedOutput()
		if err != nil {
			t.Skipf("当前环境无法创建目录联接（%v）：%s", err, strings.TrimSpace(string(out)))
		}
		t.Cleanup(func() { _ = os.Remove(link) })
		res, err := p.Upload(ctx, p.Locator("#one"), []string{filepath.Join(link, filepath.Base(outside))}, pwcore.UploadOptions{Timeout: 5 * time.Second})
		if !pwcore.IsCode(err, pwcore.CodePathNotAllowed) {
			t.Fatalf("目录联接逃逸应报 path_not_allowed，实际 %v", err)
		}
		assertM3RejectedSnapshot(t, res, "outside.txt", int64(len("outside-content-43")), "text/plain")
		if count := evalValue[int](t, p, "document.getElementById('one').files.length"); count != 0 {
			t.Fatalf("联接逃逸拒绝后 files.length=%d", count)
		}
	})

	t.Run("over limit rejection", func(t *testing.T) {
		loadMultipart(t)
		res, err := p.Upload(ctx, p.Locator("#one"), []string{single}, pwcore.UploadOptions{
			Timeout: 5 * time.Second, MaxFileSize: 4,
		})
		if !pwcore.IsCode(err, pwcore.CodeUploadFileTooLarge) {
			t.Fatalf("超限文件应报 upload_file_too_large，实际 %v", err)
		}
		assertM3RejectedSnapshot(t, res, "single.txt", int64(len("single-content-43")), "text/plain")
		if count := evalValue[int](t, p, "document.getElementById('one').files.length"); count != 0 {
			t.Fatalf("超限拒绝后 files.length=%d", count)
		}
	})

	t.Run("closed shadow scope", func(t *testing.T) {
		if err := p.Goto(ctx, srv.URL+"/shadow.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("打开 shadow.html 失败：%v", err)
		}
		if err := p.EvalJS(ctx, `(function(){
  var root = window.__closedRootRef();
  var old = root.getElementById('closed-file');
  if (old) old.remove();
  var input = document.createElement('input');
  input.type = 'file';
  input.id = 'closed-file';
  root.appendChild(input);
})()`, nil); err != nil {
			t.Fatalf("在 closed shadow 中创建上传控件失败：%v", err)
		}
		if _, err := p.Upload(ctx, p.Locator("closed=#closed-file"), []string{single}, pwcore.UploadOptions{Timeout: 8 * time.Second}); err != nil {
			t.Fatalf("closed shadow 内上传失败：%v", err)
		}
		name := evalValue[string](t, p, "window.__closedRootRef().getElementById('closed-file').files[0].name")
		if name != "single.txt" {
			t.Fatalf("closed shadow 上传结果异常：%q", name)
		}
	})

	t.Run("readonly rejection", func(t *testing.T) {
		roCfg := cfg
		roCfg.Mode = "readonly"
		roMgr := e2eManager(t)
		roPage, err := roMgr.CorePage(ctx, roCfg)
		if err != nil {
			t.Fatalf("readonly CorePage: %v", err)
		}
		if err := roPage.Goto(ctx, srv.URL+"/multipart.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("readonly 打开 multipart.html 失败：%v", err)
		}
		res, err := roPage.Upload(ctx, roPage.Locator("#one"), []string{single}, pwcore.UploadOptions{Timeout: 5 * time.Second})
		if !pwcore.IsCode(err, pwcore.CodeReadOnly) {
			t.Fatalf("只读模式应报 read_only，实际 %v", err)
		}
		assertM3RejectedSnapshot(t, res, "single.txt", int64(len("single-content-43")), "text/plain")
		if count := evalValue[int](t, roPage, "document.getElementById('one').files.length"); count != 0 {
			t.Fatalf("只读拒绝后 files.length=%d", count)
		}
	})
	t.Run("oopif session", func(t *testing.T) {
		childHTML := `<!doctype html><meta charset="utf-8"><input id="child-file" type="file" onchange="document.getElementById('child-result').textContent=this.files[0]?this.files[0].name:''"><div id="child-result"></div>`
		childSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/child-upload.html" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(childHTML))
		}))
		t.Cleanup(childSrv.Close)
		childOrigin := strings.Replace(childSrv.URL, "127.0.0.1", "localhost", 1)
		parentHTML := `<!doctype html><meta charset="utf-8"><iframe id="cross-frame" src="` + childOrigin + `/child-upload.html"></iframe>`
		parentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/oopif-upload.html" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(parentHTML))
		}))
		t.Cleanup(parentSrv.Close)
		if err := p.Goto(ctx, parentSrv.URL+"/oopif-upload.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("打开 OOPIF 上传页失败：%v", err)
		}
		frameLoc := p.Frame("#cross-frame").Locator("#child-file")
		if err := frameLoc.Wait(ctx, pwcore.StateAttached, pwcore.ActionOptions{Timeout: 8 * time.Second}); err != nil {
			t.Fatalf("等待 OOPIF 上传控件失败：%v", err)
		}
		res, err := p.Upload(ctx, frameLoc, []string{single}, pwcore.UploadOptions{Timeout: 8 * time.Second})
		if err != nil {
			t.Fatalf("OOPIF 内上传失败：%v", err)
		}
		if res.FrameID == "" || res.FrameID == p.ID() {
			t.Fatalf("OOPIF 上传应关联独立子 frame：res.FrameID=%q page=%q", res.FrameID, p.ID())
		}
		got, err := p.Frame("#cross-frame").Locator("#child-result").Text(ctx)
		if err != nil || got != "single.txt" {
			t.Fatalf("OOPIF 上传结果异常：text=%q err=%v", got, err)
		}
	})
}
