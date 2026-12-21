//go:build windows

package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
	"win7harness/internal/browser/page"
)

type m3ShotCall struct {
	Method string
	Params map[string]interface{}
}

type m3ShotRecorder struct {
	mu    sync.Mutex
	calls []m3ShotCall
}

func (r *m3ShotRecorder) append(method string, params interface{}) {
	var copied map[string]interface{}
	if params != nil {
		if raw, err := json.Marshal(params); err == nil {
			_ = json.Unmarshal(raw, &copied)
		}
	}
	r.mu.Lock()
	r.calls = append(r.calls, m3ShotCall{Method: method, Params: copied})
	r.mu.Unlock()
}

func (r *m3ShotRecorder) take() []m3ShotCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := append([]m3ShotCall(nil), r.calls...)
	r.calls = nil
	return out
}

type m3ShotConn struct {
	page.Conn
	rec *m3ShotRecorder
}

func (c *m3ShotConn) Call(ctx context.Context, method string, params interface{}, out interface{}) error {
	if method == "Page.getLayoutMetrics" || method == "Page.captureScreenshot" {
		c.rec.append(method, params)
	}
	return c.Conn.Call(ctx, method, params, out)
}

func (c *m3ShotConn) InstallGuard(policy func() (string, bool, []string), onBlocked func(string)) error {
	if gi, ok := c.Conn.(page.GuardInstaller); ok {
		return gi.InstallGuard(policy, onBlocked)
	}
	return nil
}

func (c *m3ShotConn) ChildSession(id string) page.Conn {
	if fc, ok := c.Conn.(page.FrameSessionConn); ok {
		if child := fc.ChildSession(id); child != nil {
			return &m3ShotConn{Conn: child, rec: c.rec}
		}
	}
	return nil
}

type m3ShotTransport struct {
	*managerTransport
	rec *m3ShotRecorder

	mu    sync.Mutex
	conns map[string]*m3ShotConn
}

func (t *m3ShotTransport) Dial(ctx context.Context, wsURL string) (page.Conn, error) {
	conn, err := t.managerTransport.Dial(ctx, wsURL)
	if err != nil {
		return nil, err
	}
	wrapped := &m3ShotConn{Conn: conn, rec: t.rec}
	u, _ := url.Parse(wsURL)
	targetID := strings.TrimPrefix(u.Path, "/devtools/page/")
	t.mu.Lock()
	if t.conns == nil {
		t.conns = map[string]*m3ShotConn{}
	}
	t.conns[targetID] = wrapped
	t.mu.Unlock()
	return wrapped, nil
}

func (t *m3ShotTransport) connFor(targetID string) *m3ShotConn {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.conns[targetID]
}

func m3ShotCallsByMethod(calls []m3ShotCall, method string) []m3ShotCall {
	out := make([]m3ShotCall, 0, len(calls))
	for _, call := range calls {
		if call.Method == method {
			out = append(out, call)
		}
	}
	return out
}

func m3ShotJPEGDimensions(data []byte) (int, int, error) {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return 0, 0, errors.New("缺少 JPEG SOI 签名")
	}
	for i := 2; i+9 < len(data); {
		if data[i] != 0xff {
			i++
			continue
		}
		for i < len(data) && data[i] == 0xff {
			i++
		}
		if i >= len(data) {
			break
		}
		marker := data[i]
		i++
		if marker == 0xd8 || marker == 0xd9 || marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			continue
		}
		if i+2 > len(data) {
			break
		}
		segLen := int(binary.BigEndian.Uint16(data[i : i+2]))
		if segLen < 2 || i+segLen > len(data) {
			break
		}
		if marker == 0xc0 || marker == 0xc1 || marker == 0xc2 || marker == 0xc3 {
			if segLen < 7 {
				break
			}
			h := int(binary.BigEndian.Uint16(data[i+3 : i+5]))
			w := int(binary.BigEndian.Uint16(data[i+5 : i+7]))
			return w, h, nil
		}
		i += segLen
	}
	return 0, 0, errors.New("JPEG 未找到 SOF 尺寸段")
}

// m3ShotAssertImage 从文件头读取尺寸，再完整解码图像用于像素断言。
func m3ShotAssertImage(t *testing.T, data []byte, format string, wantW, wantH int) image.Image {
	t.Helper()
	var (
		gotW, gotH int
		img        image.Image
		err        error
	)
	switch format {
	case "png":
		if len(data) < 24 || data[0] != 0x89 || data[1] != 'P' || data[2] != 'N' || data[3] != 'G' ||
			data[4] != 0x0d || data[5] != 0x0a || data[6] != 0x1a || data[7] != 0x0a {
			t.Fatalf("PNG 文件签名不符：% x", data[:minIntM3Shot(16, len(data))])
		}
		if string(data[12:16]) != "IHDR" {
			t.Fatalf("PNG 缺少 IHDR：% x", data[12:minIntM3Shot(24, len(data))])
		}
		gotW = int(binary.BigEndian.Uint32(data[16:20]))
		gotH = int(binary.BigEndian.Uint32(data[20:24]))
		img, err = png.Decode(bytes.NewReader(data))
	case "jpeg":
		gotW, gotH, err = m3ShotJPEGDimensions(data)
		if err == nil {
			img, err = jpeg.Decode(bytes.NewReader(data))
		}
	default:
		t.Fatalf("不支持的截图格式 %q", format)
	}
	if err != nil {
		t.Fatalf("%s 解码失败：%v", format, err)
	}
	if gotW != wantW || gotH != wantH {
		t.Fatalf("%s 头部尺寸=%dx%d，期望 %dx%d", format, gotW, gotH, wantW, wantH)
	}
	if img.Bounds().Dx() != wantW || img.Bounds().Dy() != wantH {
		t.Fatalf("%s 解码尺寸=%dx%d，期望 %dx%d", format, img.Bounds().Dx(), img.Bounds().Dy(), wantW, wantH)
	}
	return img
}

func minIntM3Shot(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func m3ShotAssertPixel(t *testing.T, img image.Image, x, y int, pred func(r, g, b uint8) bool, label string) {
	t.Helper()
	if x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() {
		t.Fatalf("%s 采样点 (%d,%d) 超出图像 %v", label, x, y, img.Bounds())
	}
	r, g, b, _ := img.At(x, y).RGBA()
	if !pred(uint8(r>>8), uint8(g>>8), uint8(b>>8)) {
		t.Fatalf("%s 像素 (%d,%d)=(%d,%d,%d) 不符合预期颜色", label, x, y, r>>8, g>>8, b>>8)
	}
}

type m3ShotPageState struct {
	DPR          float64 `json:"dpr"`
	InnerWidth   float64 `json:"iw"`
	InnerHeight  float64 `json:"ih"`
	ScrollWidth  float64 `json:"sw"`
	ScrollHeight float64 `json:"sh"`
	Rect         struct {
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
	} `json:"rect"`
}

func TestM3E2EScreenshot(t *testing.T) {
	requireChromium109(t)
	srv := fixtureServer(t)
	m := e2eManager(t)
	cfg := e2eConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if _, err := m.CoreEngine(ctx, cfg); err != nil {
		t.Fatalf("CoreEngine 启动浏览器失败：%v", err)
	}
	base := &managerTransport{mgr: m, baseURL: m.coreBaseURL}
	rec := &m3ShotRecorder{}
	tr := &m3ShotTransport{managerTransport: base, rec: rec}
	auditRec := &pwcore.Recorder{}
	opts := coreEngineOptions(cfg)
	opts.Observer = auditRec
	eng := page.NewEngineWithGuardPolicy(opts, tr, m.guardSnapshot())
	t.Cleanup(func() {
		_ = eng.Close(context.Background())
		_ = base.Close()
	})

	c, err := eng.NewContext(ctx, pwcore.ContextOptions{Isolated: true})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	defer c.Close(context.Background())
	cp, err := c.NewPage(ctx, pwcore.PageOptions{})
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	p := cp.(*page.Page)
	rc := tr.connFor(p.ID())
	if rc == nil {
		t.Fatalf("未找到页面 %s 的记录连接", p.ID())
	}
	if err := p.Goto(ctx, srv.URL+"/screenshot.html", pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
		t.Fatalf("Goto screenshot fixture: %v", err)
	}
	_ = rec.take()

	setDPR := func(dpr float64) m3ShotPageState {
		t.Helper()
		if err := rc.Call(ctx, "Emulation.setDeviceMetricsOverride", map[string]interface{}{
			"width": 400, "height": 300, "deviceScaleFactor": dpr,
			"mobile": false, "screenWidth": 400, "screenHeight": 300,
		}, nil); err != nil {
			t.Fatalf("Emulation.setDeviceMetricsOverride(%v): %v", dpr, err)
		}
		if err := p.Reload(ctx, pwcore.GotoOptions{WaitUntil: pwcore.WaitUntilLoad}); err != nil {
			t.Fatalf("Reload after DPR=%v: %v", dpr, err)
		}
		var state m3ShotPageState
		const expr = `(()=>{const r=document.getElementById('shot-target').getBoundingClientRect();return {dpr:devicePixelRatio,iw:innerWidth,ih:innerHeight,sw:document.documentElement.scrollWidth,sh:document.documentElement.scrollHeight,rect:{x:r.x,y:r.y,width:r.width,height:r.height}}})()`
		if err := p.EvalJS(ctx, expr, &state); err != nil {
			t.Fatalf("读取页面尺寸失败：%v", err)
		}
		if state.DPR != dpr || state.InnerWidth != 400 || state.InnerHeight != 300 ||
			state.ScrollWidth != 400 || state.ScrollHeight != 1600 ||
			state.Rect.X != 40 || state.Rect.Y != 120 || state.Rect.Width != 200 || state.Rect.Height != 100 {
			t.Fatalf("截图 fixture 几何状态异常（DPR=%v）：%+v", dpr, state)
		}
		return state
	}

	assertCaptureParams := func(t *testing.T, calls []m3ShotCall, format string, beyond bool) map[string]interface{} {
		t.Helper()
		caps := m3ShotCallsByMethod(calls, "Page.captureScreenshot")
		if len(caps) != 1 {
			t.Fatalf("Page.captureScreenshot 调用数=%d，期望 1：%+v", len(caps), calls)
		}
		params := caps[0].Params
		if params["format"] != format {
			t.Fatalf("captureScreenshot format=%v，期望 %q", params["format"], format)
		}
		if params["captureBeyondViewport"] != beyond {
			t.Fatalf("captureScreenshot captureBeyondViewport=%v，期望 %v", params["captureBeyondViewport"], beyond)
		}
		return params
	}

	assertClip := func(t *testing.T, params map[string]interface{}, wantX, wantY, wantW, wantH, wantScale float64) {
		t.Helper()
		clip, ok := params["clip"].(map[string]interface{})
		if !ok {
			t.Fatalf("captureScreenshot 缺少 clip：%+v", params)
		}
		want := map[string]float64{"x": wantX, "y": wantY, "width": wantW, "height": wantH, "scale": wantScale}
		for key, wantVal := range want {
			got, ok := clip[key].(float64)
			if !ok || got != wantVal {
				t.Fatalf("clip[%s]=%v，期望 %v（clip=%+v）", key, clip[key], wantVal, clip)
			}
		}
	}

	var lastFullPNG []byte
	for _, dpr := range []float64{1, 2} {
		dpr := dpr
		t.Run(fmt.Sprintf("DPR%g", dpr), func(t *testing.T) {
			state := setDPR(dpr)
			_ = rec.take()

			// 默认当前视口 PNG：保持 SPEC-027 路径，无 clip 且 captureBeyondViewport=false。
			viewportPNG, err := p.Screenshot(ctx, pwcore.ScreenshotOptions{Format: "png"})
			if err != nil {
				t.Fatalf("viewport Screenshot: %v", err)
			}
			calls := rec.take()
			params := assertCaptureParams(t, calls, "png", false)
			if _, ok := params["clip"]; ok {
				t.Fatalf("默认视口截图不应带 clip：%+v", params)
			}
			m3ShotAssertImage(t, viewportPNG, "png", int(state.InnerWidth*dpr), int(state.InnerHeight*dpr))

			// 全页 PNG：像素尺寸 = scrollWidth/scrollHeight × DPR，并验证底部区域真实入图。
			fullW, fullH := int(state.ScrollWidth*dpr), int(state.ScrollHeight*dpr)
			fullPNG, err := p.Screenshot(ctx, pwcore.ScreenshotOptions{FullPage: true, Format: "png"})
			if err != nil {
				t.Fatalf("full page PNG: %v", err)
			}
			lastFullPNG = fullPNG
			calls = rec.take()
			if n := len(m3ShotCallsByMethod(calls, "Page.getLayoutMetrics")); n != 1 {
				t.Fatalf("全页截图 getLayoutMetrics 调用数=%d，期望 1", n)
			}
			params = assertCaptureParams(t, calls, "png", true)
			if _, ok := params["quality"]; ok {
				t.Fatalf("PNG 不应透传 quality：%+v", params)
			}
			assertClip(t, params, 0, 0, state.ScrollWidth, state.ScrollHeight, 1)
			fullImg := m3ShotAssertImage(t, fullPNG, "png", fullW, fullH)
			m3ShotAssertPixel(t, fullImg, int(30*dpr), int(1510*dpr), func(r, g, b uint8) bool {
				return r > 220 && g > 180 && b < 140
			}, "全页底部标记")

			// 全页 JPEG：校验质量透传、文件签名、尺寸与底部内容。
			fullJPEG, err := p.Screenshot(ctx, pwcore.ScreenshotOptions{FullPage: true, Format: "jpeg", Quality: 72})
			if err != nil {
				t.Fatalf("full page JPEG: %v", err)
			}
			calls = rec.take()
			params = assertCaptureParams(t, calls, "jpeg", true)
			if params["quality"] != float64(72) {
				t.Fatalf("JPEG quality=%v，期望 72", params["quality"])
			}
			assertClip(t, params, 0, 0, state.ScrollWidth, state.ScrollHeight, 1)
			fullJPEGImg := m3ShotAssertImage(t, fullJPEG, "jpeg", fullW, fullH)
			m3ShotAssertPixel(t, fullJPEGImg, int(30*dpr), int(1510*dpr), func(r, g, b uint8) bool {
				return r > 200 && g > 160 && b < 160
			}, "全页 JPEG 底部标记")

			// 元素 clip PNG：只传 clip，不读取全页指标，宽高 = 元素边界 × DPR × scale。
			// Clip 使用页面文档坐标；下方滚动场景会验证 getBoundingClientRect + scroll 偏移。
			clipOpt := pwcore.ScreenshotOptions{
				Format: "png",
				Clip: &pwcore.Clip{
					X: state.Rect.X, Y: state.Rect.Y, Width: state.Rect.Width, Height: state.Rect.Height, Scale: 1,
				},
			}
			clipPNG, err := p.Screenshot(ctx, clipOpt)
			if err != nil {
				t.Fatalf("clip PNG: %v", err)
			}
			calls = rec.take()
			if n := len(m3ShotCallsByMethod(calls, "Page.getLayoutMetrics")); n != 0 {
				t.Fatalf("显式 clip 不应调用 getLayoutMetrics，实际 %d", n)
			}
			params = assertCaptureParams(t, calls, "png", true)
			assertClip(t, params, state.Rect.X, state.Rect.Y, state.Rect.Width, state.Rect.Height, 1)
			clipImg := m3ShotAssertImage(t, clipPNG, "png", int(state.Rect.Width*dpr), int(state.Rect.Height*dpr))
			m3ShotAssertPixel(t, clipImg, int(state.Rect.Width*dpr/2), int(state.Rect.Height*dpr/2), func(r, g, b uint8) bool {
				return b > 180 && r < 160 && g > 100
			}, "元素 clip 中心背景")

			// clip + scale + JPEG：验证组合路径及参数透传。
			clipScale := 1.5
			clipJPEG, err := p.Screenshot(ctx, pwcore.ScreenshotOptions{
				Format: "jpeg", Quality: 84,
				Clip: &pwcore.Clip{
					X: state.Rect.X, Y: state.Rect.Y, Width: state.Rect.Width, Height: state.Rect.Height, Scale: clipScale,
				},
			})
			if err != nil {
				t.Fatalf("clip JPEG scale: %v", err)
			}
			calls = rec.take()
			params = assertCaptureParams(t, calls, "jpeg", true)
			if params["quality"] != float64(84) {
				t.Fatalf("clip JPEG quality=%v，期望 84", params["quality"])
			}
			assertClip(t, params, state.Rect.X, state.Rect.Y, state.Rect.Width, state.Rect.Height, clipScale)
			m3ShotAssertImage(t, clipJPEG, "jpeg", int(state.Rect.Width*dpr*clipScale), int(state.Rect.Height*dpr*clipScale))

			// 滚动后元素的 getBoundingClientRect() 是视口坐标；Clip 需要页面文档坐标。
			var scrolled struct {
				ScrollX float64 `json:"sx"`
				ScrollY float64 `json:"sy"`
				RectX   float64 `json:"rx"`
				RectY   float64 `json:"ry"`
				RectW   float64 `json:"rw"`
				RectH   float64 `json:"rh"`
			}
			const scrollExpr = `(()=>{window.scrollTo(0,100);const r=document.getElementById('shot-target').getBoundingClientRect();return {sx:window.scrollX,sy:window.scrollY,rx:r.x,ry:r.y,rw:r.width,rh:r.height}})()`
			if err := p.EvalJS(ctx, scrollExpr, &scrolled); err != nil {
				t.Fatalf("滚动截图 fixture 失败：%v", err)
			}
			if scrolled.ScrollY != 100 || scrolled.RectX != 40 || scrolled.RectY != 20 ||
				scrolled.RectW != 200 || scrolled.RectH != 100 {
				t.Fatalf("滚动后元素几何状态异常（DPR=%v）：%+v", dpr, scrolled)
			}
			_ = rec.take()
			scrolledClip, err := p.Screenshot(ctx, pwcore.ScreenshotOptions{
				Format: "png",
				Clip: &pwcore.Clip{
					X: scrolled.RectX + scrolled.ScrollX, Y: scrolled.RectY + scrolled.ScrollY,
					Width: scrolled.RectW, Height: scrolled.RectH, Scale: 1,
				},
			})
			if err != nil {
				t.Fatalf("scrolled clip PNG: %v", err)
			}
			calls = rec.take()
			if n := len(m3ShotCallsByMethod(calls, "Page.getLayoutMetrics")); n != 0 {
				t.Fatalf("滚动后显式 clip 不应调用 getLayoutMetrics，实际 %d", n)
			}
			params = assertCaptureParams(t, calls, "png", true)
			assertClip(t, params, 40, 120, 200, 100, 1)
			scrolledImg := m3ShotAssertImage(t, scrolledClip, "png", int(scrolled.RectW*dpr), int(scrolled.RectH*dpr))
			m3ShotAssertPixel(t, scrolledImg, int(scrolled.RectW*dpr/2), int(scrolled.RectH*dpr/2), func(r, g, b uint8) bool {
				return b > 180 && r < 160 && g > 100
			}, "滚动后元素 clip 中心背景")
			if err := p.EvalJS(ctx, "window.scrollTo(0,0)", nil); err != nil {
				t.Fatalf("恢复滚动位置失败：%v", err)
			}

			if dpr == 1 {
				// 全页 scale 在真实 Chromium 中同样生效：尺寸再乘 scale，clip.scale 透传。
				fullScale := 2.0
				scaledPNG, err := p.Screenshot(ctx, pwcore.ScreenshotOptions{FullPage: true, Format: "png", Scale: fullScale})
				if err != nil {
					t.Fatalf("full page scaled PNG: %v", err)
				}
				calls = rec.take()
				params = assertCaptureParams(t, calls, "png", true)
				assertClip(t, params, 0, 0, state.ScrollWidth, state.ScrollHeight, fullScale)
				scaledImg := m3ShotAssertImage(t, scaledPNG, "png", int(state.ScrollWidth*dpr*fullScale), int(state.ScrollHeight*dpr*fullScale))
				m3ShotAssertPixel(t, scaledImg, int(30*dpr*fullScale), int(1510*dpr*fullScale), func(r, g, b uint8) bool {
					return r > 220 && g > 180 && b < 140
				}, "缩放全页底部标记")

				// 非法参数在真实浏览器路径上也在 CDP 前拒绝。
				badOpts := []pwcore.ScreenshotOptions{
					{Format: "gif"},
					{Format: "jpeg", Quality: 101},
					{FullPage: true, Scale: -1},
					{Scale: 2},
				}
				for _, bad := range badOpts {
					if _, err := p.Screenshot(ctx, bad); !pwcore.IsCode(err, pwcore.CodeInvalidScreenshot) {
						t.Fatalf("非法截图参数应报 invalid_screenshot：opt=%+v err=%v", bad, err)
					}
				}
				if remaining := rec.take(); len(remaining) != 0 {
					t.Fatalf("非法参数不应调用 CDP：%+v", remaining)
				}

				// 显式落盘：统一产物记录与磁盘/SHA256 一致，并产生允许审计。
				targetRel := filepath.Join("shots", "full-dpr1.png")
				record, err := p.SaveUserArtifact(pwcore.ArtifactScreenshot, targetRel, "", fullPNG)
				if err != nil {
					t.Fatalf("SaveUserArtifact screenshot: %v", err)
				}
				userRoot := eng.Options().AllowedLocalPaths[0]
				// SaveUserArtifact 的规范根经 EvalSymlinks 归一为真实长路径
				// （localpath.go resolveExistingRoot：Windows 8.3 短名如 CI runner 的
				// RUNNER~1 会被解析成长名，产品行为已由
				// TestLocalPathPolicyWindowsShortLongAliases 锁定）；期望路径需做
				// 同款归一，否则只在含 8.3 别名的环境（GitHub runner）假红。
				if resolved, err := filepath.EvalSymlinks(userRoot); err == nil {
					userRoot = filepath.Clean(resolved)
				}
				wantPath := filepath.Join(userRoot, targetRel)
				if record.Kind != pwcore.ArtifactScreenshot || !filepath.IsAbs(record.Path) || record.Path != wantPath {
					t.Fatalf("截图产物记录异常：%+v，期望路径 %q", record, wantPath)
				}
				disk, err := os.ReadFile(wantPath)
				if err != nil {
					t.Fatalf("读取截图产物失败：%v", err)
				}
				sum := sha256.Sum256(disk)
				if record.Bytes != int64(len(disk)) || record.SHA256 != hex.EncodeToString(sum[:]) || string(disk) != string(fullPNG) {
					t.Fatalf("截图产物记录与磁盘不一致：rec=%+v disk=%d sha=%s", record, len(disk), hex.EncodeToString(sum[:]))
				}
				if err := record.Validate(); err != nil {
					t.Fatalf("截图产物记录校验失败：%v", err)
				}
				audits := auditRec.Audits()
				if len(audits) == 0 {
					t.Fatal("截图落盘没有审计记录")
				}
				lastAudit := audits[len(audits)-1]
				if lastAudit.Action != string(pwcore.LocalFileScreenshot) || lastAudit.Result != pwcore.AuditResultAllowed ||
					lastAudit.ErrorCode != "" || lastAudit.TargetID != p.ID() || lastAudit.PageID != p.ID() ||
					lastAudit.FrameID == "" || lastAudit.Timestamp.IsZero() {
					t.Fatalf("截图允许审计字段异常：%+v", lastAudit)
				}

				// 白名单外：拒绝且不落盘，并写拒绝审计。
				outside := filepath.Join(t.TempDir(), "outside-shot.png")
				if _, err := p.SaveUserArtifact(pwcore.ArtifactScreenshot, outside, "", fullPNG); !pwcore.IsCode(err, pwcore.CodePathNotAllowed) {
					t.Fatalf("白名单外截图落盘应报 path_not_allowed，实际 %v", err)
				}
				if _, err := os.Stat(outside); !os.IsNotExist(err) {
					t.Fatalf("白名单外不应产生截图文件：%v", err)
				}
				audits = auditRec.Audits()
				lastAudit = audits[len(audits)-1]
				if lastAudit.Action != string(pwcore.LocalFileScreenshot) || lastAudit.Result != pwcore.AuditResultDenied ||
					lastAudit.ErrorCode != pwcore.CodePathNotAllowed {
					t.Fatalf("截图越界拒绝审计异常：%+v", lastAudit)
				}
			}
		})
	}

	// 只读模式：落盘被拒绝，不产生文件并记录拒绝审计。此时也不依赖前面的截图字节。
	roCfg := cfg
	roCfg.Mode = "readonly"
	if _, err := m.CoreEngine(ctx, roCfg); err != nil {
		t.Fatalf("切换只读策略失败：%v", err)
	}
	targetRel := filepath.Join("shots", "readonly.png")
	if _, err := p.SaveUserArtifact(pwcore.ArtifactScreenshot, targetRel, "", lastFullPNG); !pwcore.IsCode(err, pwcore.CodeReadOnly) {
		t.Fatalf("只读模式截图落盘应报 read_only，实际 %v", err)
	}
	userRoot := eng.Options().AllowedLocalPaths[0]
	if _, err := os.Stat(filepath.Join(userRoot, targetRel)); !os.IsNotExist(err) {
		t.Fatalf("只读拒绝不应产生截图文件：%v", err)
	}
	audits := auditRec.Audits()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != string(pwcore.LocalFileScreenshot) || lastAudit.Result != pwcore.AuditResultDenied ||
		lastAudit.ErrorCode != pwcore.CodeReadOnly {
		t.Fatalf("截图只读拒绝审计异常：%+v", lastAudit)
	}
}
