package page

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"win7harness/internal/browser/core"
)

const (
	screenshotTestTargetID = "d00d004600000046d00d004600000046"
	screenshotTestFrameID  = "f0000046"
)

var (
	shotPNG  = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}
	shotJPEG = []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01}
)

func newScreenshotConn() *pdfTestConn {
	conn := &pdfTestConn{handlers: map[string]func(context.Context, map[string]interface{}, interface{}) error{}}
	conn.setHandler("Page.getLayoutMetrics", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
		return pdfTestSetOut(out, map[string]interface{}{
			"cssContentSize":    map[string]interface{}{"x": 0, "y": 0, "width": 640, "height": 1200},
			"contentSize":       map[string]interface{}{"x": 0, "y": 0, "width": 640, "height": 1200},
			"cssLayoutViewport": map[string]interface{}{"pageX": 0, "pageY": 0, "clientWidth": 400, "clientHeight": 300},
			"layoutViewport":    map[string]interface{}{"pageX": 0, "pageY": 0, "clientWidth": 400, "clientHeight": 300},
		})
	})
	conn.setHandler("Page.captureScreenshot", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
		return pdfTestSetOut(out, map[string]interface{}{"data": base64.StdEncoding.EncodeToString(shotPNG)})
	})
	return conn
}

func newScreenshotTestPage(t *testing.T, opts core.EngineOptions, conn *pdfTestConn) (*Page, *core.Recorder) {
	t.Helper()
	if conn == nil {
		conn = newScreenshotConn()
	}
	rec := &core.Recorder{}
	opts.Name = "screenshot-fake"
	opts.Observer = rec
	if opts.Capabilities == 0 {
		opts.Capabilities = core.CapabilitiesM2 | core.CapabilityScreenshot
	}
	eng := newProtoEngine(opts, opts.Capabilities)
	p := newPage(eng, Target{ID: screenshotTestTargetID, Type: "page", URL: "http://example.test/"}, conn, "", false)
	t.Cleanup(func() { p.markClosed("test cleanup") })
	return p, rec
}

func screenshotCallsByMethod(conn *pdfTestConn, method string) []pdfTestCall {
	conn.mu.Lock()
	defer conn.mu.Unlock()
	out := make([]pdfTestCall, 0, len(conn.calls))
	for _, call := range conn.calls {
		if call.method == method {
			out = append(out, call)
		}
	}
	return out
}

func screenshotCallsTotal(conn *pdfTestConn) int {
	conn.mu.Lock()
	defer conn.mu.Unlock()
	return len(conn.calls)
}

func TestScreenshotOptionsRejectedBeforeCDP(t *testing.T) {
	bad := []struct {
		name string
		opt  core.ScreenshotOptions
	}{
		{"invalid format", core.ScreenshotOptions{Format: "gif"}},
		{"negative quality", core.ScreenshotOptions{Format: "jpeg", Quality: -1}},
		{"quality over 100", core.ScreenshotOptions{Format: "jpeg", Quality: 101}},
		{"negative scale", core.ScreenshotOptions{FullPage: true, Scale: -1}},
		{"nan scale", core.ScreenshotOptions{FullPage: true, Scale: math.NaN()}},
		{"viewport scale without fullpage or clip", core.ScreenshotOptions{Scale: 2}},
		{"infinite scale", core.ScreenshotOptions{Clip: &core.Clip{X: 0, Y: 0, Width: 10, Height: 10, Scale: math.Inf(1)}}},
		{"fullpage with clip", core.ScreenshotOptions{FullPage: true, Clip: &core.Clip{X: 0, Y: 0, Width: 10, Height: 10, Scale: 1}}},
		{"negative clip x", core.ScreenshotOptions{Clip: &core.Clip{X: -1, Y: 0, Width: 10, Height: 10, Scale: 1}}},
		{"negative clip y", core.ScreenshotOptions{Clip: &core.Clip{X: 0, Y: -1, Width: 10, Height: 10, Scale: 1}}},
		{"zero clip width", core.ScreenshotOptions{Clip: &core.Clip{X: 0, Y: 0, Width: 0, Height: 10, Scale: 1}}},
		{"negative clip height", core.ScreenshotOptions{Clip: &core.Clip{X: 0, Y: 0, Width: 10, Height: -1, Scale: 1}}},
		{"negative clip scale", core.ScreenshotOptions{Clip: &core.Clip{X: 0, Y: 0, Width: 10, Height: 10, Scale: -0.5}}},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			conn := newScreenshotConn()
			p, _ := newScreenshotTestPage(t, core.EngineOptions{Capabilities: core.CapabilitiesM2 | core.CapabilityScreenshot}, conn)
			if _, err := p.Screenshot(context.Background(), tc.opt); !core.IsCode(err, core.CodeInvalidScreenshot) {
				t.Fatalf("应返回 invalid_screenshot，实际 %v", err)
			}
			if n := screenshotCallsTotal(conn); n != 0 {
				t.Fatalf("参数校验失败前不应调用 CDP，实际 %d 次：%+v", n, conn.calls)
			}
		})
	}
}

func TestScreenshotProtocolParamsAndFormats(t *testing.T) {
	cases := []struct {
		name       string
		opt        core.ScreenshotOptions
		wantFormat string
		wantData   []byte
		wantQual   interface{}
	}{
		{"default png", core.ScreenshotOptions{}, "png", shotPNG, nil},
		{"uppercase png ignores valid quality", core.ScreenshotOptions{Format: "PNG", Quality: 80}, "png", shotPNG, nil},
		{"jpeg with quality", core.ScreenshotOptions{Format: "JPEG", Quality: 75}, "jpeg", shotJPEG, float64(75)},
		{"jpeg default quality", core.ScreenshotOptions{Format: "jpeg"}, "jpeg", shotJPEG, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn := newScreenshotConn()
			conn.setHandler("Page.captureScreenshot", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
				return pdfTestSetOut(out, map[string]interface{}{"data": base64.StdEncoding.EncodeToString(tc.wantData)})
			})
			p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
			got, err := p.Screenshot(context.Background(), tc.opt)
			if err != nil {
				t.Fatalf("Screenshot: %v", err)
			}
			if string(got) != string(tc.wantData) {
				t.Fatalf("输出数据不匹配：got=% x want=% x", got, tc.wantData)
			}
			calls := screenshotCallsByMethod(conn, "Page.captureScreenshot")
			if len(calls) != 1 {
				t.Fatalf("captureScreenshot 调用数=%d，期望 1", len(calls))
			}
			params := calls[0].params
			if params["format"] != tc.wantFormat {
				t.Fatalf("format=%v，期望 %q", params["format"], tc.wantFormat)
			}
			if beyond, ok := params["captureBeyondViewport"].(bool); !ok || beyond {
				t.Fatalf("默认视口截图 captureBeyondViewport=%v，期望 false", params["captureBeyondViewport"])
			}
			if _, ok := params["clip"]; ok {
				t.Fatalf("默认视口截图不应传 clip：%+v", params)
			}
			gotQual, hasQual := params["quality"]
			if tc.wantQual == nil {
				if hasQual {
					t.Fatalf("不应传 quality：%v", gotQual)
				}
			} else if !hasQual || fmt.Sprint(gotQual) != fmt.Sprint(tc.wantQual) {
				t.Fatalf("quality=%v（存在=%v），期望 %v", gotQual, hasQual, tc.wantQual)
			}
		})
	}
}

func TestScreenshotFullPageClipAndScaleProtocol(t *testing.T) {
	t.Run("fullpage default and scale", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			scale     float64
			wantScale float64
		}{
			{"default scale", 0, 1},
			{"explicit scale", 2.5, 2.5},
		} {
			t.Run(tc.name, func(t *testing.T) {
				conn := newScreenshotConn()
				p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
				if _, err := p.Screenshot(context.Background(), core.ScreenshotOptions{FullPage: true, Format: "png", Quality: 90, Scale: tc.scale}); err != nil {
					t.Fatalf("Screenshot: %v", err)
				}
				if n := len(screenshotCallsByMethod(conn, "Page.getLayoutMetrics")); n != 1 {
					t.Fatalf("getLayoutMetrics 调用数=%d，期望 1", n)
				}
				calls := screenshotCallsByMethod(conn, "Page.captureScreenshot")
				if len(calls) != 1 {
					t.Fatalf("captureScreenshot 调用数=%d，期望 1", len(calls))
				}
				params := calls[0].params
				if params["captureBeyondViewport"] != true {
					t.Fatalf("全页截图 captureBeyondViewport=%v，期望 true", params["captureBeyondViewport"])
				}
				if _, ok := params["quality"]; ok {
					t.Fatalf("PNG 全页截图不应传 quality：%+v", params)
				}
				clip, ok := params["clip"].(map[string]interface{})
				if !ok {
					t.Fatalf("全页截图缺少 clip：%+v", params)
				}
				want := map[string]float64{"x": 0, "y": 0, "width": 640, "height": 1200, "scale": tc.wantScale}
				for key, wantVal := range want {
					if got, ok := clip[key].(float64); !ok || got != wantVal {
						t.Fatalf("clip[%s]=%v，期望 %v（clip=%+v）", key, clip[key], wantVal, clip)
					}
				}
			})
		}
	})

	t.Run("css content size wins and rounds up", func(t *testing.T) {
		conn := newScreenshotConn()
		conn.setHandler("Page.getLayoutMetrics", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
			return pdfTestSetOut(out, map[string]interface{}{
				"cssContentSize": map[string]interface{}{"x": 0, "y": 0, "width": 500.5, "height": 777.2},
				"contentSize":    map[string]interface{}{"x": 0, "y": 0, "width": 640, "height": 1200},
			})
		})
		p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
		if _, err := p.Screenshot(context.Background(), core.ScreenshotOptions{FullPage: true}); err != nil {
			t.Fatal(err)
		}
		clip := screenshotCallsByMethod(conn, "Page.captureScreenshot")[0].params["clip"].(map[string]interface{})
		if clip["width"] != float64(501) || clip["height"] != float64(778) {
			t.Fatalf("全页尺寸应取 CSS contentSize 并向上取整：%+v", clip)
		}
	})

	t.Run("legacy content size fallback", func(t *testing.T) {
		conn := newScreenshotConn()
		conn.setHandler("Page.getLayoutMetrics", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
			return pdfTestSetOut(out, map[string]interface{}{
				"contentSize": map[string]interface{}{"x": 0, "y": 0, "width": 640, "height": 1200},
			})
		})
		p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
		if _, err := p.Screenshot(context.Background(), core.ScreenshotOptions{FullPage: true}); err != nil {
			t.Fatal(err)
		}
		clip := screenshotCallsByMethod(conn, "Page.captureScreenshot")[0].params["clip"].(map[string]interface{})
		if clip["width"] != float64(640) || clip["height"] != float64(1200) {
			t.Fatalf("缺少 cssContentSize 时应回退 contentSize：%+v", clip)
		}
	})

	t.Run("clip passes page rect and scale", func(t *testing.T) {
		conn := newScreenshotConn()
		conn.setHandler("Page.captureScreenshot", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
			return pdfTestSetOut(out, map[string]interface{}{"data": base64.StdEncoding.EncodeToString(shotJPEG)})
		})
		p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
		opt := core.ScreenshotOptions{
			Format: "jpeg", Quality: 82,
			Clip: &core.Clip{X: 40, Y: 120, Width: 200.5, Height: 100.25, Scale: 1.5},
		}
		got, err := p.Screenshot(context.Background(), opt)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) < 2 || got[0] != 0xff || got[1] != 0xd8 {
			t.Fatalf("JPEG 文件签名不符：% x", got)
		}
		if n := len(screenshotCallsByMethod(conn, "Page.getLayoutMetrics")); n != 0 {
			t.Fatalf("显式 clip 不应额外读取全页指标，实际 %d", n)
		}
		params := screenshotCallsByMethod(conn, "Page.captureScreenshot")[0].params
		if params["captureBeyondViewport"] != true || fmt.Sprint(params["quality"]) != "82" {
			t.Fatalf("clip 协议参数异常：%+v", params)
		}
		clip := params["clip"].(map[string]interface{})
		want := map[string]float64{"x": 40, "y": 120, "width": 200.5, "height": 100.25, "scale": 1.5}
		for key, wantVal := range want {
			if got := clip[key]; got != wantVal {
				t.Fatalf("clip[%s]=%v，期望 %v", key, got, wantVal)
			}
		}
	})

	t.Run("clip scale defaults to one and ignores top-level", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			optionsVal float64
			clipScale  float64
			wantScale  float64
		}{
			{"both zero defaults one", 0, 0, 1},
			{"top-level scale ignored when clip scale zero", 2, 0, 1},
			{"clip scale takes precedence", 2, 3, 3},
		} {
			t.Run(tc.name, func(t *testing.T) {
				conn := newScreenshotConn()
				p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
				_, err := p.Screenshot(context.Background(), core.ScreenshotOptions{
					Scale: tc.optionsVal,
					Clip:  &core.Clip{X: 1, Y: 2, Width: 30, Height: 40, Scale: tc.clipScale},
				})
				if err != nil {
					t.Fatal(err)
				}
				clip := screenshotCallsByMethod(conn, "Page.captureScreenshot")[0].params["clip"].(map[string]interface{})
				if clip["scale"] != tc.wantScale {
					t.Fatalf("clip scale=%v，期望 %v", clip["scale"], tc.wantScale)
				}
			})
		}
	})

	t.Run("default viewport accepts scale one", func(t *testing.T) {
		conn := newScreenshotConn()
		p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
		if _, err := p.Screenshot(context.Background(), core.ScreenshotOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		if n := len(screenshotCallsByMethod(conn, "Page.getLayoutMetrics")); n != 0 {
			t.Fatalf("Scale=1 的默认视口截图不应读取布局指标，实际 %d", n)
		}
		params := screenshotCallsByMethod(conn, "Page.captureScreenshot")[0].params
		if params["captureBeyondViewport"] != false {
			t.Fatalf("默认视口截图不应启用 captureBeyondViewport：%+v", params)
		}
		if _, ok := params["clip"]; ok {
			t.Fatalf("默认视口截图不应携带 clip：%+v", params)
		}
	})

	t.Run("invalid layout metrics fails without capture", func(t *testing.T) {
		conn := newScreenshotConn()
		conn.setHandler("Page.getLayoutMetrics", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
			return pdfTestSetOut(out, map[string]interface{}{"contentSize": map[string]interface{}{"width": 0, "height": 0}})
		})
		p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
		if _, err := p.Screenshot(context.Background(), core.ScreenshotOptions{FullPage: true}); !core.IsCode(err, core.CodeScreenshotFailed) {
			t.Fatalf("无效布局指标应报 screenshot_failed，实际 %v", err)
		}
		if n := len(screenshotCallsByMethod(conn, "Page.captureScreenshot")); n != 0 {
			t.Fatalf("布局指标无效时不应调用 captureScreenshot，实际 %d", n)
		}
	})
}

func TestScreenshotCapabilityGatePreservesFailureScreenshot(t *testing.T) {
	conn := newScreenshotConn()
	p, _ := newScreenshotTestPage(t, core.EngineOptions{Capabilities: core.CapabilitiesM2}, conn)
	got, err := p.Screenshot(context.Background(), core.ScreenshotOptions{Format: "png"})
	if err != nil {
		t.Fatalf("未声明 M3 能力的引擎仍应允许默认当前视口截图：%v", err)
	}
	if len(got) == 0 {
		t.Fatal("默认截图返回空数据")
	}
	calls := screenshotCallsByMethod(conn, "Page.captureScreenshot")
	if len(calls) != 1 || calls[0].params["captureBeyondViewport"] != false {
		t.Fatalf("默认失败截图协议参数被改变：%+v", calls)
	}
	if _, ok := calls[0].params["clip"]; ok {
		t.Fatalf("默认失败截图不应传 clip：%+v", calls[0].params)
	}
	if _, err := p.Screenshot(context.Background(), core.ScreenshotOptions{Format: "jpeg", Quality: 70}); err != nil {
		t.Fatalf("旧调用 JPEG/Quality 也应保持可用：%v", err)
	}
	before := screenshotCallsTotal(conn)
	for _, opt := range []core.ScreenshotOptions{
		{FullPage: true},
		{Clip: &core.Clip{X: 0, Y: 0, Width: 10, Height: 10, Scale: 1}},
		{FullPage: true, Scale: 2},
	} {
		if _, err := p.Screenshot(context.Background(), opt); !core.IsCode(err, core.CodeUnsupported) {
			t.Fatalf("未声明 CapabilityScreenshot 时增强截图应 fail closed，opt=%+v err=%v", opt, err)
		}
		if screenshotCallsTotal(conn) != before {
			t.Fatalf("能力缺失拒绝不应调用 CDP：opt=%+v calls=%+v", opt, conn.calls)
		}
	}
}

func TestScreenshotFailuresStructured(t *testing.T) {
	t.Run("capture error", func(t *testing.T) {
		conn := newScreenshotConn()
		conn.setHandler("Page.captureScreenshot", func(context.Context, map[string]interface{}, interface{}) error {
			return errors.New("capture exploded")
		})
		p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
		if _, err := p.Screenshot(context.Background(), core.ScreenshotOptions{}); !core.IsCode(err, core.CodeScreenshotFailed) {
			t.Fatalf("CDP 错误应包装为 screenshot_failed，实际 %v", err)
		}
	})
	t.Run("layout metrics error names actual method", func(t *testing.T) {
		conn := newScreenshotConn()
		conn.setHandler("Page.getLayoutMetrics", func(context.Context, map[string]interface{}, interface{}) error {
			return errors.New("layout exploded")
		})
		p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
		_, err := p.Screenshot(context.Background(), core.ScreenshotOptions{FullPage: true})
		if !core.IsCode(err, core.CodeScreenshotFailed) {
			t.Fatalf("布局指标失败应包装为 screenshot_failed，实际 %v", err)
		}
		if !strings.Contains(err.Error(), "Page.getLayoutMetrics") || strings.Contains(err.Error(), "Page.captureScreenshot") {
			t.Fatalf("布局指标错误文案应指向 Page.getLayoutMetrics，实际 %v", err)
		}
	})
	t.Run("method not found", func(t *testing.T) {
		conn := newScreenshotConn()
		conn.setHandler("Page.captureScreenshot", func(context.Context, map[string]interface{}, interface{}) error {
			return errors.New("CDP error (-32601): 'Page.captureScreenshot' wasn't found")
		})
		p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
		if _, err := p.Screenshot(context.Background(), core.ScreenshotOptions{}); !core.IsCode(err, core.CodeUnsupported) {
			t.Fatalf("协议缺失应映射 unsupported_capability，实际 %v", err)
		}
	})
	t.Run("invalid base64 and empty data", func(t *testing.T) {
		for _, data := range []string{"!!!not-base64!!!", ""} {
			conn := newScreenshotConn()
			conn.setHandler("Page.captureScreenshot", func(_ context.Context, _ map[string]interface{}, out interface{}) error {
				return pdfTestSetOut(out, map[string]interface{}{"data": data})
			})
			p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
			if _, err := p.Screenshot(context.Background(), core.ScreenshotOptions{}); !core.IsCode(err, core.CodeScreenshotFailed) {
				t.Fatalf("无效图像数据 %q 应报 screenshot_failed，实际 %v", data, err)
			}
		}
	})
	t.Run("canceled before cdp", func(t *testing.T) {
		conn := newScreenshotConn()
		p, _ := newScreenshotTestPage(t, core.EngineOptions{}, conn)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := p.Screenshot(ctx, core.ScreenshotOptions{}); !core.IsCode(err, core.CodeCanceled) {
			t.Fatalf("已取消 context 应报 canceled，实际 %v", err)
		}
		if n := screenshotCallsTotal(conn); n != 0 {
			t.Fatalf("取消后不应调用 CDP，实际 %d", n)
		}
	})
}

func TestScreenshotSaveArtifactAuditPolicyAndRetention(t *testing.T) {
	base := normalizeExistingPathTree(t.TempDir())
	userRoot := filepath.Join(base, "downloads")
	failRoot := filepath.Join(base, "failures")
	if err := os.MkdirAll(userRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	oldDayName := time.Now().AddDate(0, 0, -10).Format("20060102")
	oldFailure := filepath.Join(failRoot, oldDayName, "old-case")
	if err := os.MkdirAll(oldFailure, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldFailure, "artifacts.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	conn := newScreenshotConn()
	rec := &core.Recorder{}
	opts := core.EngineOptions{
		Name:                   "screenshot-fake",
		Capabilities:           core.CapabilitiesM2 | core.CapabilityScreenshot,
		AllowedLocalPaths:      []string{userRoot},
		ArtifactsDir:           failRoot,
		ArtifactsRetentionDays: 3,
		Observer:               rec,
	}
	eng := NewEngineWithGuardPolicy(opts, protoTransport{}, nil)
	t.Cleanup(func() { _ = eng.Close(context.Background()) })
	p := newPage(eng, Target{ID: screenshotTestTargetID, Type: "page", URL: "http://example.test/"}, conn, "", false)
	t.Cleanup(func() { p.markClosed("test cleanup") })

	if _, err := os.Stat(filepath.Join(failRoot, oldDayName)); !os.IsNotExist(err) {
		t.Fatalf("过期失败产物应由启动清理移除：%v", err)
	}

	img, err := p.Screenshot(context.Background(), core.ScreenshotOptions{Format: "png"})
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	relTarget := filepath.Join("shots", oldDayName, "user-shot.png")
	absTarget := filepath.Join(userRoot, relTarget)
	record, err := p.SaveUserArtifact(core.ArtifactScreenshot, relTarget, screenshotTestFrameID, img)
	if err != nil {
		t.Fatalf("SaveUserArtifact: %v", err)
	}
	if record.Kind != core.ArtifactScreenshot || !filepath.IsAbs(record.Path) || record.Path != absTarget {
		t.Fatalf("截图产物记录路径异常：%+v", record)
	}
	disk, err := os.ReadFile(absTarget)
	if err != nil {
		t.Fatalf("读取落盘截图失败：%v", err)
	}
	sum := sha256.Sum256(disk)
	wantSHA := hex.EncodeToString(sum[:])
	if record.Bytes != int64(len(disk)) || record.SHA256 != wantSHA || string(disk) != string(img) {
		t.Fatalf("截图产物记录与磁盘不一致：rec=%+v diskLen=%d diskSHA=%s", record, len(disk), wantSHA)
	}
	if err := record.Validate(); err != nil {
		t.Fatalf("产物记录无效：%v", err)
	}
	audits := rec.Audits()
	if len(audits) == 0 {
		t.Fatal("截图落盘未产生审计")
	}
	last := audits[len(audits)-1]
	if last.Action != string(core.LocalFileScreenshot) || last.Result != core.AuditResultAllowed ||
		last.ErrorCode != "" || last.TargetID != screenshotTestTargetID ||
		last.PageID != screenshotTestTargetID || last.FrameID != screenshotTestFrameID ||
		last.Timestamp.IsZero() || last.Duration < 0 {
		t.Fatalf("截图允许审计字段异常：%+v", last)
	}

	// 失败产物保留策略再次运行，不得清理已落盘的旧日期用户截图。
	pruneArtifactDirs(failRoot, 3, time.Now())
	if raw, err := os.ReadFile(absTarget); err != nil || string(raw) != string(img) {
		t.Fatalf("失败产物清理波及用户截图：err=%v len=%d", err, len(raw))
	}

	// 越界目标：拒绝且不产生文件。
	outsideDir := t.TempDir()
	outsideTarget := filepath.Join(outsideDir, "escape.png")
	if _, err := p.SaveUserArtifact(core.ArtifactScreenshot, outsideTarget, screenshotTestFrameID, img); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外截图应报 path_not_allowed，实际 %v", err)
	}
	if _, err := os.Stat(outsideTarget); !os.IsNotExist(err) {
		t.Fatalf("白名单外不应产生截图：%v", err)
	}
	last = rec.Audits()[len(rec.Audits())-1]
	if last.Action != string(core.LocalFileScreenshot) || last.Result != core.AuditResultDenied ||
		last.ErrorCode != core.CodePathNotAllowed || last.FrameID != screenshotTestFrameID {
		t.Fatalf("截图越界审计异常：%+v", last)
	}

	// 只读模式：截图字节可获取，但显式落盘被拒绝且无文件。
	roRec := &core.Recorder{}
	roOpts := opts
	roOpts.ReadOnly = true
	roOpts.Observer = roRec
	roEng := NewEngineWithGuardPolicy(roOpts, protoTransport{}, nil)
	t.Cleanup(func() { _ = roEng.Close(context.Background()) })
	roPage := newPage(roEng, Target{ID: screenshotTestTargetID, Type: "page"}, newScreenshotConn(), "", false)
	t.Cleanup(func() { roPage.markClosed("test cleanup") })
	roTarget := filepath.Join(userRoot, "readonly-shot.png")
	if _, err := roPage.SaveUserArtifact(core.ArtifactScreenshot, roTarget, screenshotTestFrameID, img); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读模式截图落盘应报 read_only，实际 %v", err)
	}
	if _, err := os.Stat(roTarget); !os.IsNotExist(err) {
		t.Fatalf("只读拒绝不应产生文件：%v", err)
	}
	roAudits := roRec.Audits()
	if len(roAudits) != 1 || roAudits[0].Action != string(core.LocalFileScreenshot) ||
		roAudits[0].Result != core.AuditResultDenied || roAudits[0].ErrorCode != core.CodeReadOnly ||
		roAudits[0].TargetID != screenshotTestTargetID || roAudits[0].FrameID != screenshotTestFrameID {
		t.Fatalf("截图只读拒绝审计异常：%+v", roAudits)
	}
}
