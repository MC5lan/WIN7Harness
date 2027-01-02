package page

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

const screencastViewerMarker = "W7H Screencast Viewer"

// screencastRunFFmpeg 是外部 ffmpeg 执行入口（测试可注入替身，不改变产品默认行为）。
var screencastRunFFmpeg = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

func buildScreencastViewerHTML(idx core.ScreencastIndex) ([]byte, error) {
	raw, err := json.Marshal(idx)
	if err != nil {
		return nil, fmt.Errorf("Screencast 查看器 JSON 序列化失败: %w", err)
	}
	jsonText := strings.ReplaceAll(string(raw), "<", "\\u003c")
	jsonText = strings.ReplaceAll(jsonText, ">", "\\u003e")
	jsonText = strings.ReplaceAll(jsonText, "&", "\\u0026")
	return []byte(strings.Replace(screencastViewerTemplate, "__VIDEO_JSON__", jsonText, 1)), nil
}

const screencastViewerTemplate = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>W7H Screencast Viewer</title>
<style>
  body { margin: 0; padding: 20px; font: 14px/1.5 -apple-system, "Segoe UI", "Microsoft YaHei", sans-serif; background: #101418; color: #e6edf3; }
  h1 { margin: 0 0 6px; font-size: 20px; }
  .muted { color: #8b98a5; font-size: 12px; }
  .stage { background: #000; border: 1px solid #30363d; border-radius: 6px; margin: 12px 0; min-height: 200px; display: flex; align-items: center; justify-content: center; }
  .stage img { max-width: 100%; max-height: 70vh; display: block; }
  .controls { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  button { padding: 6px 12px; font-size: 14px; border-radius: 4px; border: 1px solid #30363d; background: #21262d; color: #e6edf3; cursor: pointer; }
  button:hover { background: #30363d; }
  input[type=range] { flex: 1 1 240px; min-width: 160px; }
  pre { background: #161b22; color: #c9d1d9; padding: 8px; border-radius: 4px; overflow: auto; max-height: 180px; font-size: 12px; white-space: pre-wrap; word-break: break-all; }
</style>
</head>
<body>
<h1>W7H Screencast Viewer</h1>
<div id="videoMeta" class="muted"></div>
<div class="stage"><img id="videoFrame" alt="screencast frame"></div>
<div class="controls">
  <button id="videoPrev" type="button">上一帧</button>
  <button id="videoPlay" type="button">播放</button>
  <button id="videoNext" type="button">下一帧</button>
  <input id="videoRange" type="range" min="0" max="0" value="0">
  <span id="videoPos" class="muted"></span>
</div>
<div id="videoIndex"></div>
<script>window.__W7H_VIDEO__ = __VIDEO_JSON__;</script>
<script>
(function () {
  'use strict';
  var I = window.__W7H_VIDEO__ || {};
  var frames = I.frames || [];
  var summary = I.summary || {};
  var img = document.getElementById('videoFrame');
  var range = document.getElementById('videoRange');
  var pos = document.getElementById('videoPos');
  var meta = document.getElementById('videoMeta');
  var indexHost = document.getElementById('videoIndex');
  var playBtn = document.getElementById('videoPlay');
  var cur = 0, timer = null;
  if (meta) {
    meta.textContent = 'version=' + (I.version || '') + ' | format=' + (summary.format || '') +
      ' | frames=' + (summary.frames || 0) + ' | bytes=' + (summary.bytes || 0) +
      ' | dropped=' + (summary.dropped_frames || 0) + ' | duration_ms=' + Number(summary.duration_ms || 0).toFixed(1) +
      ' | fps=' + Number(summary.fps || 0).toFixed(2);
  }
  if (range) {
    range.max = Math.max(0, frames.length - 1);
    range.value = '0';
  }
  function show(i) {
    if (!frames.length) {
      if (img) img.removeAttribute('src');
      if (pos) pos.textContent = '0 / 0';
      return;
    }
    if (i < 0) i = frames.length - 1;
    if (i >= frames.length) i = 0;
    cur = i;
    var f = frames[cur];
    if (img) img.src = f.file || '';
    if (range) range.value = String(cur);
    if (pos) pos.textContent = (cur + 1) + ' / ' + frames.length + ' | #' + (f.index || (cur + 1)) +
      ' | ' + Number(f.offset_ms || 0).toFixed(0) + ' ms | ' + (f.time || '') + ' | ' + (f.bytes || 0) + ' B';
  }
  function stop() {
    if (timer) { clearInterval(timer); timer = null; }
    if (playBtn) playBtn.textContent = '播放';
  }
  function play() {
    if (timer) { stop(); return; }
    if (frames.length <= 1) return;
    if (playBtn) playBtn.textContent = '暂停';
    timer = setInterval(function () { show(cur + 1); }, 100);
  }
  document.getElementById('videoPrev').addEventListener('click', function () { stop(); show(cur - 1); });
  document.getElementById('videoNext').addEventListener('click', function () { stop(); show(cur + 1); });
  if (range) range.addEventListener('input', function () { stop(); show(parseInt(range.value, 10) || 0); });
  if (playBtn) playBtn.addEventListener('click', play);
  show(0);
  if (indexHost) {
    var pre = document.createElement('pre');
    var lines = frames.map(function (f) {
      return '#' + f.index + ' ' + f.file + ' ' + f.mime_type + ' ' + f.bytes + 'B offset=' + Number(f.offset_ms || 0).toFixed(1) + 'ms';
    });
    pre.textContent = lines.join('\n');
    indexHost.appendChild(pre);
  }
})();
</script>
</body>
</html>
`

// buildScreencastZipBytes 生成帧序列 zip（frames/ + index.json + viewer.html）。
func buildScreencastZipBytes(idx core.ScreencastIndex, data [][]byte) ([]byte, error) {
	if err := idx.Validate(); err != nil {
		return nil, core.NewInvalidVideo("screencast", "Screencast 帧索引校验失败: "+err.Error())
	}
	if len(idx.Frames) != len(data) {
		return nil, core.NewInvalidVideo("screencast", "Screencast 帧索引与帧数据数量不一致")
	}
	indexData, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return nil, core.NewInvalidVideo("screencast", "Screencast 索引 JSON 序列化失败")
	}
	viewer, err := buildScreencastViewerHTML(idx)
	if err != nil {
		return nil, core.NewInvalidVideo("screencast", "Screencast 查看器生成失败")
	}
	frameData := make(map[string][]byte, len(idx.Frames))
	for i, f := range idx.Frames {
		if len(data[i]) == 0 || int64(len(data[i])) != f.Bytes {
			return nil, core.NewInvalidVideo("screencast", "Screencast 帧数据与索引大小不一致")
		}
		frameData[f.File] = data[i]
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(name string, b []byte, store bool) error {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if store {
			hdr.Method = zip.Store
		}
		hdr.SetMode(0o600)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}
	if err := writeEntry("index.json", indexData, false); err != nil {
		_ = zw.Close()
		return nil, core.NewVideoFailed("screencast", "写入 index.json 失败", err)
	}
	if err := writeEntry("viewer.html", viewer, false); err != nil {
		_ = zw.Close()
		return nil, core.NewVideoFailed("screencast", "写入 viewer.html 失败", err)
	}
	names := make([]string, 0, len(frameData))
	for name := range frameData {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := writeEntry(name, frameData[name], true); err != nil {
			_ = zw.Close()
			return nil, core.NewVideoFailed("screencast", "写入帧文件失败", err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, core.NewVideoFailed("screencast", "关闭 Screencast zip 失败", err)
	}
	return buf.Bytes(), nil
}

// encodeWebMFromFrames 通过调用方提供的外部 ffmpeg 把 PNG/JPEG 帧序列编码为 WebM。
func encodeWebMFromFrames(ctx context.Context, ffmpegPath string, fps int, idx core.ScreencastIndex, data [][]byte) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "w7h-screencast-*")
	if err != nil {
		return nil, core.NewVideoFailed("screencast", "创建 WebM 编码临时目录失败", err)
	}
	defer os.RemoveAll(tmpDir)
	ext := "png"
	if idx.Summary.Format == "jpeg" {
		ext = "jpg"
	}
	for i := range idx.Frames {
		name := fmt.Sprintf("frame-%06d.%s", i+1, ext)
		if err := os.WriteFile(filepath.Join(tmpDir, name), data[i], 0o600); err != nil {
			return nil, core.NewVideoFailed("screencast", "写入 WebM 临时帧失败", err)
		}
	}
	outPath := filepath.Join(tmpDir, "out.webm")
	args := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-framerate", strconv.Itoa(fps),
		"-i", filepath.Join(tmpDir, "frame-%06d."+ext),
		"-c:v", "libvpx-vp9",
		"-pix_fmt", "yuv420p",
		"-b:v", "0",
		"-crf", "30",
		outPath,
	}
	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	output, runErr := screencastRunFFmpeg(runCtx, ffmpegPath, args...)
	if ctx.Err() != nil {
		return nil, core.NewCanceled("screencast", "", ctx.Err())
	}
	if runErr != nil {
		msg := strings.TrimSpace(string(output))
		if msg == "" {
			msg = runErr.Error()
		}
		err := core.NewVideoFailed("screencast", "外部 ffmpeg WebM 编码失败", errors.New(truncateUTF8(redact.Text(msg), 500)))
		return nil, err
	}
	webm, err := os.ReadFile(outPath)
	if err != nil {
		return nil, core.NewVideoFailed("screencast", "读取 WebM 输出失败", err)
	}
	if len(webm) == 0 {
		return nil, core.NewVideoFailed("screencast", "外部 ffmpeg 未生成有效 WebM 输出", nil)
	}
	return webm, nil
}

// ExportScreencast 导出已停止的录屏：默认帧序列 zip，可选外部 ffmpeg WebM（SPEC-067）。
func (p *Page) ExportScreencast(ctx context.Context, opt core.ScreencastExportOptions) (core.ScreencastResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil {
		return core.ScreencastResult{}, core.NewVideoFailed("screencast", "浏览器页面未初始化", nil)
	}
	if err := ctx.Err(); err != nil {
		return core.ScreencastResult{}, core.NewCanceled("screencast", "", err)
	}
	if err := p.requireCapability("screencast", "录屏帧捕获与导出", core.CapabilityVideo); err != nil {
		return core.ScreencastResult{}, err
	}
	norm, err := opt.Normalize()
	if err != nil {
		return core.ScreencastResult{}, core.NewInvalidVideo("screencast", err.Error())
	}
	if p.screencast == nil {
		return core.ScreencastResult{}, core.NewVideoFailed("screencast", "录屏尚未开始录制，无法导出", nil)
	}
	r := p.screencast
	r.mu.Lock()
	state := r.state
	if state != screencastStopped {
		r.mu.Unlock()
		if state == screencastRecording {
			return core.ScreencastResult{}, core.NewVideoFailed("screencast", "录屏正在录制中，请先 stop 再导出", nil)
		}
		return core.ScreencastResult{}, core.NewVideoFailed("screencast", "录屏尚未开始录制，无法导出", nil)
	}
	idx, data := r.indexLocked()
	r.mu.Unlock()
	if len(idx.Frames) == 0 {
		return core.ScreencastResult{}, core.NewVideoFailed("screencast", "未捕获到任何帧，无法导出", nil)
	}
	// 在生成产物或启动外部 ffmpeg 进程之前，先完成只读与本地路径白名单预检及防覆盖检查，
	// 避免越界/只读/目标已存在时仍触发外部编码器执行。
	preStart := time.Now()
	canonicalZip, err := p.localPathDecision(core.LocalFileVideo, core.LocalFileWrite, norm.Path)
	if err != nil {
		if p.engine != nil {
			targetID, pageID, resolvedFrame := p.auditTarget(norm.FrameID)
			p.engine.auditLocalFile(core.LocalFileVideo, preStart, core.AuditResultDenied, err, targetID, pageID, resolvedFrame)
		}
		return core.ScreencastResult{}, err
	}
	if _, statErr := os.Lstat(canonicalZip); statErr == nil {
		perr := core.NewPathNotAllowed(string(core.LocalFileVideo), "目标文件已存在，拒绝覆盖")
		if p.engine != nil {
			targetID, pageID, resolvedFrame := p.auditTarget(norm.FrameID)
			p.engine.auditLocalFile(core.LocalFileVideo, preStart, core.AuditResultDenied, perr, targetID, pageID, resolvedFrame)
		}
		return core.ScreencastResult{}, perr
	}
	if strings.TrimSpace(norm.WebMPath) != "" {
		canonicalWebM, werr := p.localPathDecision(core.LocalFileVideo, core.LocalFileWrite, norm.WebMPath)
		if werr != nil {
			if p.engine != nil {
				targetID, pageID, resolvedFrame := p.auditTarget(norm.FrameID)
				p.engine.auditLocalFile(core.LocalFileVideo, preStart, core.AuditResultDenied, werr, targetID, pageID, resolvedFrame)
			}
			return core.ScreencastResult{}, werr
		}
		if _, statErr := os.Lstat(canonicalWebM); statErr == nil {
			perr := core.NewPathNotAllowed(string(core.LocalFileVideo), "目标文件已存在，拒绝覆盖")
			if p.engine != nil {
				targetID, pageID, resolvedFrame := p.auditTarget(norm.FrameID)
				p.engine.auditLocalFile(core.LocalFileVideo, preStart, core.AuditResultDenied, perr, targetID, pageID, resolvedFrame)
			}
			return core.ScreencastResult{}, perr
		}
	}
	zipBytes, err := buildScreencastZipBytes(idx, data)
	if err != nil {
		return core.ScreencastResult{}, err
	}
	var webmBytes []byte
	if strings.TrimSpace(norm.WebMPath) != "" {
		webmBytes, err = encodeWebMFromFrames(ctx, norm.FFmpegPath, norm.FPS, idx, data)
		if err != nil {
			return core.ScreencastResult{}, err
		}
	}
	record, err := p.SaveUserArtifact(core.ArtifactVideo, norm.Path, norm.FrameID, zipBytes)
	if err != nil {
		return core.ScreencastResult{}, err
	}
	result := core.ScreencastResult{
		Path:     record.Path,
		Size:     record.Bytes,
		SHA256:   record.SHA256,
		Artifact: record,
		Summary:  idx.Summary,
	}
	if len(webmBytes) > 0 {
		webmRec, werr := p.SaveUserArtifact(core.ArtifactVideo, norm.WebMPath, norm.FrameID, webmBytes)
		if werr != nil {
			return core.ScreencastResult{}, werr
		}
		result.WebM = &core.ScreencastWebMResult{
			Path:     webmRec.Path,
			Size:     webmRec.Bytes,
			SHA256:   webmRec.SHA256,
			Artifact: webmRec,
		}
	}
	if err := result.Validate(); err != nil {
		return core.ScreencastResult{}, core.NewVideoFailed("screencast", "Screencast 结果校验失败", err)
	}
	return result, nil
}
