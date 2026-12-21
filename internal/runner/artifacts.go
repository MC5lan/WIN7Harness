package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

// ScenarioArtifacts 是失败场景自动证据的相对路径（相对 ReportDir）。
type ScenarioArtifacts struct {
	Screenshot string   `json:"screenshot,omitempty"`
	Trace      string   `json:"trace,omitempty"`
	HAR        string   `json:"har,omitempty"`
	Video      string   `json:"video,omitempty"`
	Errors     []string `json:"errors,omitempty"`
}

const artifactCaptureTimeout = 15 * time.Second

// SafeArtifactSegment 把场景名规范成安全目录段；collisions handled by hash suffix。
func SafeArtifactSegment(name string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range strings.TrimSpace(name) {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
		if ok {
			b.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	seg := strings.Trim(b.String(), "._-")
	if seg == "" {
		seg = "scenario"
	}
	if len(seg) > 48 {
		seg = seg[:48]
	}
	sum := sha256.Sum256([]byte(name))
	hash := hex.EncodeToString(sum[:4])
	return seg + "-" + hash
}

func artifactRelDir(name string) string {
	return "artifacts/" + SafeArtifactSegment(name)
}

type evidenceRecorder struct {
	enabled  bool
	report   string
	relDir   string
	absDir   string
	pg       core.Page
	errs     []string
	trace    core.TraceRecorder
	har      core.HARRecorder
	video    core.ScreencastRecorder
	trActive bool
	haActive bool
	viActive bool
}

func newEvidenceRecorder(ctx context.Context, pg core.Page, sc *Scenario, opt Options) *evidenceRecorder {
	er := &evidenceRecorder{pg: pg}
	if opt.DisableArtifacts || strings.TrimSpace(opt.ReportDir) == "" || pg == nil {
		return er
	}
	er.enabled = true
	er.report = opt.ReportDir
	er.relDir = artifactRelDir(sc.Name)
	er.absDir = filepath.Join(opt.ReportDir, filepath.FromSlash(er.relDir))
	if tr, ok := any(pg).(core.TraceRecorder); ok {
		if err := tr.StartTrace(ctx, core.TraceOptions{}); err == nil {
			er.trace = tr
			er.trActive = true
		} else if !isArtifactUnsupported(err) {
			er.errs = append(er.errs, "trace start: "+artifactErrText(err))
		}
	}
	if hr, ok := any(pg).(core.HARRecorder); ok {
		if err := hr.StartHAR(ctx, core.HAROptions{}); err == nil {
			er.har = hr
			er.haActive = true
		} else if !isArtifactUnsupported(err) {
			er.errs = append(er.errs, "har start: "+artifactErrText(err))
		}
	}
	if opt.CaptureVideo {
		if vr, ok := any(pg).(core.ScreencastRecorder); ok {
			if err := vr.StartScreencast(ctx, core.ScreencastOptions{}); err == nil {
				er.video = vr
				er.viActive = true
			} else if !isArtifactUnsupported(err) {
				er.errs = append(er.errs, "video start: "+artifactErrText(err))
			}
		}
	}
	return er
}

func isArtifactUnsupported(err error) bool {
	return core.IsCode(err, core.CodeUnsupported)
}

func artifactErrText(err error) string {
	if err == nil {
		return ""
	}
	s := redact.Text(err.Error())
	if len([]rune(s)) > 300 {
		s = string([]rune(s)[:300]) + "…"
	}
	return s
}

// discard 在场景成功时停止仍在内存中的采集器（不落盘）。
func (e *evidenceRecorder) discard() {
	if e == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if e.trActive && e.trace != nil {
		_, _ = e.trace.StopTrace(ctx)
		e.trActive = false
	}
	if e.haActive && e.har != nil {
		_, _ = e.har.StopHAR(ctx)
		e.haActive = false
	}
	if e.viActive && e.video != nil {
		_, _ = e.video.StopScreencast(ctx)
		e.viActive = false
	}
}

// captureFailure 在失败后 best-effort 导出 screenshot/trace/HAR/(video)。
// 导出失败只记入 Artifacts.Errors，不改变原场景失败错误。
func (e *evidenceRecorder) captureFailure() *ScenarioArtifacts {
	if e == nil || !e.enabled {
		return nil
	}
	arts := &ScenarioArtifacts{Errors: append([]string(nil), e.errs...)}
	if err := os.MkdirAll(e.absDir, 0o755); err != nil {
		arts.Errors = append(arts.Errors, "mkdir: "+artifactErrText(err))
		e.discard()
		return arts
	}
	ctx, cancel := context.WithTimeout(context.Background(), artifactCaptureTimeout)
	defer cancel()
	relFile := func(name string) string { return e.relDir + "/" + name }
	absFile := func(name string) string { return filepath.Join(e.absDir, name) }
	removeIfExists := func(path string) {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			arts.Errors = append(arts.Errors, "remove old artifact: "+artifactErrText(err))
		}
	}

	// 1) 截图（失败证据核心要求）
	shotPath := absFile("screenshot.png")
	removeIfExists(shotPath)
	if png, err := e.pg.Screenshot(ctx, core.ScreenshotOptions{Format: "png"}); err != nil {
		arts.Errors = append(arts.Errors, "screenshot: "+artifactErrText(err))
	} else if werr := os.WriteFile(shotPath, png, 0o644); werr != nil {
		arts.Errors = append(arts.Errors, "screenshot write: "+artifactErrText(werr))
	} else {
		arts.Screenshot = relFile("screenshot.png")
	}

	// 2) Trace
	if e.trActive && e.trace != nil {
		tracePath := absFile("trace.zip")
		removeIfExists(tracePath)
		if _, err := e.trace.StopTrace(ctx); err != nil {
			arts.Errors = append(arts.Errors, "trace stop: "+artifactErrText(err))
		} else if _, err := e.trace.ExportTrace(ctx, core.TraceExportOptions{Path: tracePath}); err != nil {
			arts.Errors = append(arts.Errors, "trace export: "+artifactErrText(err))
		} else {
			arts.Trace = relFile("trace.zip")
		}
		e.trActive = false
	}

	// 3) HAR
	if e.haActive && e.har != nil {
		harPath := absFile("har.har")
		removeIfExists(harPath)
		if _, err := e.har.StopHAR(ctx); err != nil {
			arts.Errors = append(arts.Errors, "har stop: "+artifactErrText(err))
		} else if _, err := e.har.ExportHAR(ctx, core.HARExportOptions{Path: harPath}); err != nil {
			arts.Errors = append(arts.Errors, "har export: "+artifactErrText(err))
		} else {
			arts.HAR = relFile("har.har")
		}
		e.haActive = false
	}

	// 4) 可选录屏（仅在成功抓到帧时导出）
	if e.viActive && e.video != nil {
		videoPath := absFile("video.zip")
		removeIfExists(videoPath)
		if sum, err := e.video.StopScreencast(ctx); err != nil {
			arts.Errors = append(arts.Errors, "video stop: "+artifactErrText(err))
		} else if sum.Frames > 0 {
			if _, err := e.video.ExportScreencast(ctx, core.ScreencastExportOptions{Path: videoPath}); err != nil {
				arts.Errors = append(arts.Errors, "video export: "+artifactErrText(err))
			} else {
				arts.Video = relFile("video.zip")
			}
		}
		e.viActive = false
	}
	if arts.Screenshot == "" && arts.Trace == "" && arts.HAR == "" && arts.Video == "" && len(arts.Errors) == 0 {
		return nil
	}
	return arts
}

func formatArtifactSummary(a *ScenarioArtifacts) string {
	if a == nil {
		return ""
	}
	var parts []string
	if a.Screenshot != "" {
		parts = append(parts, "screenshot="+a.Screenshot)
	}
	if a.Trace != "" {
		parts = append(parts, "trace="+a.Trace)
	}
	if a.HAR != "" {
		parts = append(parts, "har="+a.HAR)
	}
	if a.Video != "" {
		parts = append(parts, "video="+a.Video)
	}
	if len(a.Errors) > 0 {
		parts = append(parts, fmt.Sprintf("artifact_errors=%d", len(a.Errors)))
	}
	return strings.Join(parts, " ")
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}
