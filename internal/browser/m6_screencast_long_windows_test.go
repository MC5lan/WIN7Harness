//go:build windows

package browser

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	pwcore "win7harness/internal/browser/core"
)

// TestM6LongScreencast1080p60s 采集 ADR-007 待验证的 1080p/60s 录屏基线（帧率、字节、磁盘与
// Go 堆观察值）。默认不运行，仅在 W7H_LONG_SCREENCAST=1 的稳定性补跑中执行。
func TestM6LongScreencast1080p60s(t *testing.T) {
	if os.Getenv("W7H_LONG_SCREENCAST") != "1" {
		t.Skip("长时录屏基线仅在 W7H_LONG_SCREENCAST=1 时运行")
	}
	requireChromium109(t)
	mainSrv, _ := m5FixturePair(t)
	exportRoot := normalizeExistingPathTreeBrowser(t.TempDir())
	cfg := e2eConfig()
	cfg.Mode = "interactive"
	cfg.AllowedLocalPaths = []string{exportRoot}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	_, eng := m5StartEngine(t, cfg, ctx)
	_, p := m5OpenContextPage(t, eng, ctx, pwcore.ContextOptions{
		Viewport: &pwcore.Viewport{Width: 1920, Height: 1080, DeviceScaleFactor: 1},
	}, mainSrv.URL+"/screencast.html")
	m4WaitJSState(t, p, "window.__scReady ? 'ready' : ''", "ready", 15*time.Second)
	sc, ok := any(p).(pwcore.ScreencastRecorder)
	if !ok {
		t.Fatal("Page 未实现 ScreencastRecorder")
	}

	cases := []struct {
		name string
		opt  pwcore.ScreencastOptions
	}{
		{"default-limits", pwcore.ScreencastOptions{}},
		{"max-limits", pwcore.ScreencastOptions{
			MaxFrames: pwcore.MaxScreencastFrames,
			MaxBytes:  pwcore.MaxScreencastBytes,
		}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			runtime.GC()
			var msBefore, msAfter runtime.MemStats
			runtime.ReadMemStats(&msBefore)

			start := time.Now()
			if err := sc.StartScreencast(ctx, tc.opt); err != nil {
				t.Fatalf("StartScreencast: %v", err)
			}
			timer := time.NewTimer(60 * time.Second)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				t.Fatalf("60s 录屏等待被中断：%v", ctx.Err())
			}
			wall := time.Since(start)
			sum, err := sc.StopScreencast(ctx)
			if err != nil {
				t.Fatalf("StopScreencast: %v", err)
			}
			runtime.GC()
			runtime.ReadMemStats(&msAfter)
			if sum.Format != "png" || sum.Frames <= 0 || sum.Bytes <= 0 {
				t.Fatalf("录屏摘要无效：%+v", sum)
			}
			if sum.DurationMS < 59000 {
				t.Fatalf("录屏时长异常（%.1fms，期望约 60s）", sum.DurationMS)
			}
			zipPath := filepath.Join(exportRoot, "screencast-"+tc.name+".zip")
			res, err := sc.ExportScreencast(ctx, pwcore.ScreencastExportOptions{Path: zipPath})
			if err != nil {
				t.Fatalf("ExportScreencast: %v", err)
			}
			if res.Summary.Frames != sum.Frames || res.Summary.Bytes != sum.Bytes {
				t.Fatalf("导出摘要与停止摘要不一致：stop=%+v export=%+v", sum, res.Summary)
			}
			zipInfo, err := os.Stat(zipPath)
			if err != nil {
				t.Fatalf("读取录屏 zip 失败：%v", err)
			}
			idx := m6LongVerifyScreencastZip(t, zipPath, sum.Frames, sum.Bytes)
			avg := float64(sum.Bytes) / float64(sum.Frames)
			t.Logf("SCREENCAST_1080P_60S mode=%s wall_ms=%.1f duration_ms=%.1f frames=%d dropped=%d bytes=%d avg_frame_bytes=%.1f fps=%.2f zip_bytes=%d heap_alloc_delta=%d",
				tc.name, float64(wall.Milliseconds()), sum.DurationMS, sum.Frames, sum.DroppedFrames, sum.Bytes, avg, sum.FPS,
				zipInfo.Size(), int64(msAfter.HeapAlloc)-int64(msBefore.HeapAlloc))
			if len(idx.Frames) != sum.Frames {
				t.Fatalf("index 帧数=%d，摘要=%d", len(idx.Frames), sum.Frames)
			}
			if tc.name == "default-limits" {
				if sum.Frames > pwcore.DefaultScreencastMaxFrames || sum.Bytes > pwcore.DefaultScreencastMaxBytes {
					t.Fatalf("默认上限未生效：%+v", sum)
				}
			} else if sum.Frames > pwcore.MaxScreencastFrames || sum.Bytes > pwcore.MaxScreencastBytes {
				t.Fatalf("最大上限未生效：%+v", sum)
			}
		})
	}
}

func m6LongVerifyScreencastZip(t *testing.T, zipPath string, wantFrames int, wantBytes int64) pwcore.ScreencastIndex {
	t.Helper()
	data, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatalf("读取录屏 zip 失败：%v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("打开录屏 zip 失败：%v", err)
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	idxFile, ok := files["index.json"]
	if !ok {
		t.Fatalf("录屏 zip 缺少 index.json（条目 %d 个）", len(zr.File))
	}
	rc, err := idxFile.Open()
	if err != nil {
		t.Fatalf("打开 index.json 失败：%v", err)
	}
	idxRaw, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("读取 index.json 失败：%v", err)
	}
	var idx pwcore.ScreencastIndex
	if err := json.Unmarshal(idxRaw, &idx); err != nil {
		t.Fatalf("解析 index.json 失败：%v", err)
	}
	if err := idx.Validate(); err != nil {
		t.Fatalf("index.json 校验失败：%v", err)
	}
	if len(idx.Frames) != wantFrames || idx.Summary.Bytes != wantBytes {
		t.Fatalf("index 与摘要不一致：frames=%d/%d bytes=%d/%d", len(idx.Frames), wantFrames, idx.Summary.Bytes, wantBytes)
	}
	if _, ok := files["viewer.html"]; !ok {
		t.Fatal("录屏 zip 缺少 viewer.html")
	}
	checkFrame := func(i int, label string) {
		if i < 0 || i >= len(idx.Frames) {
			t.Fatalf("%s 帧索引越界：%d/%d", label, i, len(idx.Frames))
		}
		fe := idx.Frames[i]
		f, ok := files[fe.File]
		if !ok {
			t.Fatalf("%s 帧文件缺失：%s", label, fe.File)
		}
		if int64(f.UncompressedSize64) != fe.Bytes {
			t.Fatalf("%s 帧 %s 字节=%d，索引=%d", label, fe.File, f.UncompressedSize64, fe.Bytes)
		}
		frc, err := f.Open()
		if err != nil {
			t.Fatalf("打开 %s 帧失败：%v", label, err)
		}
		cfg, err := png.DecodeConfig(frc)
		_ = frc.Close()
		if err != nil {
			t.Fatalf("解码 %s 帧 PNG 头失败：%v", label, err)
		}
		if cfg.Width != 1920 || cfg.Height != 1080 {
			t.Fatalf("%s 帧尺寸=%dx%d，期望 1920x1080", label, cfg.Width, cfg.Height)
		}
	}
	checkFrame(0, "首")
	checkFrame(len(idx.Frames)-1, "末")
	return idx
}
