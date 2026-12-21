package page

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/browser/core"
	"win7harness/internal/browser/redact"
)

func writeFailureFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(path)
		return werr
	}
	return nil
}

func redactedFailureError(err error) string {
	if err == nil {
		return ""
	}
	return truncateUTF8(redact.Text(err.Error()), 512)
}

func traceFailureAction(op string) string {
	op = strings.TrimSpace(redact.Text(op))
	if op == "" {
		return "failure"
	}
	return truncateUTF8(op, 128)
}

func minimalFailureTraceDocument(p *Page, arts *Artifacts, op, selector string, code core.Code, shot []byte, now time.Time) (core.TraceDocument, map[string][]byte) {
	pageID, targetID := "", ""
	if p != nil {
		pageID = p.target.ID
		targetID = p.target.ID
	}
	opts, _ := (core.TraceOptions{}).Normalize()
	action := traceFailureAction(op)
	url := ""
	title := ""
	if arts != nil {
		url = truncateUTF8(redact.URL(arts.URL), 2000)
		title = truncateUTF8(redact.Text(arts.Title), 256)
	}
	files := map[string][]byte{}
	step := core.TraceStep{
		Index:        1,
		Action:       action,
		Selector:     truncateUTF8(redact.Text(selector), 512),
		TargetID:     targetID,
		PageID:       pageID,
		URL:          url,
		StartedAt:    now,
		Success:      false,
		ErrorCode:    code,
		ConsoleTail:  append([]string(nil), arts.ConsoleTail...),
		ConsoleCount: len(arts.ConsoleTail),
	}
	if len(shot) > 0 {
		step.Screenshot = "steps/001-failure.png"
		files[step.Screenshot] = append([]byte(nil), shot...)
	} else if arts != nil && arts.ScreenshotError != "" {
		step.ScreenshotError = truncateUTF8(redact.Text(arts.ScreenshotError), 512)
	}
	if arts != nil && arts.DOMExcerpt != "" {
		step.DOMFile = "steps/001-failure.html"
		step.DOMExcerpt = arts.DOMExcerpt
		files[step.DOMFile] = []byte(arts.DOMExcerpt)
	}
	startEv := core.TraceEvent{
		Seq: 1, Time: now, Type: core.TraceEventActionStart, Action: action, Step: 1,
		Selector: step.Selector, URL: url, TargetID: targetID, PageID: pageID,
	}
	endEv := core.TraceEvent{
		Seq: 2, Time: now, Type: core.TraceEventActionEnd, Action: action, Step: 1,
		URL: url, TargetID: targetID, PageID: pageID, ErrorCode: code,
	}
	doc := core.TraceDocument{
		Version:   core.TraceVersion,
		Creator:   core.TraceCreator{Name: core.TraceCreatorName, Version: core.TraceCreatorVersion},
		StartedAt: now,
		EndedAt:   now,
		PageID:    pageID,
		TargetID:  targetID,
		URL:       url,
		Title:     title,
		Options:   opts,
		Steps:     []core.TraceStep{step},
		Events:    []core.TraceEvent{startEv, endEv},
	}
	doc.Summary = doc.SummaryOf()
	return doc, files
}

func (p *Page) failureTraceZipBytes(arts *Artifacts, op, selector string, code core.Code, shot []byte, now time.Time) ([]byte, error) {
	if doc, files, ok := p.snapshotTraceForFailure(); ok {
		return buildTraceZipBytes(doc, files)
	}
	doc, files := minimalFailureTraceDocument(p, arts, op, selector, code, shot, now)
	return buildTraceZipBytes(doc, files)
}

func minimalFailureHARDocument(arts *Artifacts, now time.Time) core.HAR {
	pageID := "page_failure"
	title := ""
	if arts != nil {
		title = truncateUTF8(redact.Text(arts.Title), 256)
		if title == "" && arts.URL != "" {
			title = redact.URL(arts.URL)
		}
	}
	if title == "" {
		title = "about:blank"
	}
	return core.HAR{Log: core.HARLog{
		Version: core.HARVersion,
		Creator: core.HARCreator{Name: core.HARCreatorName, Version: core.HARCreatorVersion},
		Pages: []core.HARPage{{
			StartedDateTime: harTime(now),
			ID:              pageID,
			Title:           title,
			PageTimings:     core.HARPageTimings{OnContentLoad: -1, OnLoad: -1},
		}},
		Entries: []core.HAREntry{},
	}}
}

func (p *Page) failureHARBytes(arts *Artifacts, now time.Time) ([]byte, error) {
	if doc, summary, ok := p.snapshotHARForFailure(); ok {
		data, err := json.MarshalIndent(doc, "", "  ")
		if err == nil {
			err = core.ValidateHAR(data, summary)
		}
		if err == nil {
			return data, nil
		}
		return nil, err
	}
	doc := minimalFailureHARDocument(arts, now)
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := core.ValidateHAR(data, core.HARSummary{Entries: 0, Pages: 1}); err != nil {
		return nil, err
	}
	return data, nil
}

// archiveFailureM6 在声明 CapabilityTrace 的引擎上追加 trace.zip / har.har /（有帧时）video.zip。
// 所有写入均为 best-effort：单类失败只记录脱敏 *_error，不影响原动作错误与其他归档。
func (p *Page) archiveFailureM6(dir string, arts *Artifacts, op, selector string, code core.Code, shot []byte, now time.Time) {
	if p == nil || arts == nil || !p.hasCapability(core.CapabilityTrace) {
		return
	}
	// Trace 快照或最小失败 trace。
	if data, err := p.failureTraceZipBytes(arts, op, selector, code, shot, now); err != nil {
		arts.TraceError = redactedFailureError(err)
	} else if werr := writeFailureFile(filepath.Join(dir, "trace.zip"), data); werr != nil {
		arts.TraceError = redactedFailureError(fmt.Errorf("写入 trace.zip 失败: %w", werr))
	} else {
		arts.TracePath = filepath.Join(dir, "trace.zip")
	}
	// HAR 非停止快照或最小合法 HAR 1.2。
	if data, err := p.failureHARBytes(arts, now); err != nil {
		arts.HARError = redactedFailureError(err)
	} else if werr := writeFailureFile(filepath.Join(dir, "har.har"), data); werr != nil {
		arts.HARError = redactedFailureError(fmt.Errorf("写入 har.har 失败: %w", werr))
	} else {
		arts.HARPath = filepath.Join(dir, "har.har")
	}
	// 仅当 screencast 已捕获帧时保存帧序列快照（不打断活动录制）。
	if idx, frames, ok := p.snapshotScreencastForFailure(); ok {
		if data, err := buildScreencastZipBytes(idx, frames); err != nil {
			arts.VideoError = redactedFailureError(err)
		} else if werr := writeFailureFile(filepath.Join(dir, "video.zip"), data); werr != nil {
			arts.VideoError = redactedFailureError(fmt.Errorf("写入 video.zip 失败: %w", werr))
		} else {
			arts.VideoPath = filepath.Join(dir, "video.zip")
		}
	}
}
