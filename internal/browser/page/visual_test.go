package page

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/browser/core"
)

func m6ShotPNG(t *testing.T, w, h int, dx, dy int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 10, G: 20, B: 30, A: 255}
			if x == dx && y == dy {
				c = color.NRGBA{R: 11, G: 20, B: 30, A: 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestCaptureLocatorClipParamsAndErrors(t *testing.T) {
	ctx := context.Background()
	root := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewProtoPage(t, root, core.EngineOptions{})
	conn.shot = m6ShotPNG(t, 20, 40, -1, -1)

	cap, err := p.CaptureLocator(ctx, "#go")
	if err != nil {
		t.Fatalf("CaptureLocator: %v", err)
	}
	if cap.Selector != "#go" || cap.Clip.X != 100 || cap.Clip.Y != 200 || cap.Clip.Width != 20 || cap.Clip.Height != 40 {
		t.Fatalf("clip 参数异常：%+v", cap)
	}
	if cap.Width != 20 || cap.Height != 40 || cap.Bytes != len(cap.PNG) {
		t.Fatalf("截图统计异常：%+v", cap)
	}
	sum := sha256.Sum256(cap.PNG)
	if cap.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("SHA256 不一致：%s", cap.SHA256)
	}
	shots := conn.callsBy("Page.captureScreenshot")
	if len(shots) != 1 {
		t.Fatalf("截图调用次数=%d", len(shots))
	}
	clip, _ := shots[0].Params["clip"].(map[string]interface{})
	if clip == nil || clip["x"] != float64(100) || clip["y"] != float64(200) || clip["width"] != float64(20) || clip["height"] != float64(40) || clip["scale"] != float64(1) {
		t.Fatalf("Page.captureScreenshot clip 参数异常：%+v", shots[0].Params)
	}
	if got := len(conn.callsBy("Runtime.evaluate")); got == 0 {
		t.Fatal("应读取滚动偏移（Runtime.evaluate）")
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Fatalf("CaptureLocator 不应落盘：%v", entries)
	}

	// 多匹配严格模式错误保留原错误码。
	p2, conn2 := m6NewProtoPage(t, normalizeExistingPathTree(t.TempDir()), core.EngineOptions{})
	conn2.matches = append(conn2.matches, protoMatch(conn2.rect))
	conn2.shot = m6ShotPNG(t, 20, 40, -1, -1)
	if _, err := p2.CaptureLocator(ctx, "#dup"); !core.IsCode(err, core.CodeStrictMode) {
		t.Fatalf("多匹配应 strict_mode_violation：%v", err)
	}
	// 隐藏元素超时保留 not_visible/timeout 结构化错误。
	conn2.matches = []map[string]interface{}{protoMatch(conn2.rect)}
	conn2.matches[0]["visible"] = false
	if _, err := p2.CaptureLocator(ctx, "#hidden"); err == nil || !core.IsCode(err, core.CodeTimeout) && !core.IsCode(err, core.CodeNotVisible) {
		t.Fatalf("隐藏元素应返回结构化可见性/超时错误：%v", err)
	}

	// 缺 CapabilityVisual fail closed 且零截图调用。
	p3, conn3 := m6NewProtoPage(t, normalizeExistingPathTree(t.TempDir()), core.EngineOptions{}, core.CapabilitiesM2|core.CapabilitiesM3)
	before := len(conn3.callsBy("Page.captureScreenshot"))
	if _, err := p3.CaptureLocator(ctx, "#go"); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityVisual 应 unsupported：%v", err)
	}
	if len(conn3.callsBy("Page.captureScreenshot")) != before {
		t.Fatal("缺能力不应调用截图")
	}
	// 取消/关闭。
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.CaptureLocator(cctx, "#go"); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消应 canceled：%v", err)
	}
	p4, _ := m6NewProtoPage(t, normalizeExistingPathTree(t.TempDir()), core.EngineOptions{})
	p4.markClosed("测试关闭")
	if _, err := p4.CaptureLocator(ctx, "#go"); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭页应 detached：%v", err)
	}

	// 截图 CDP 失败 -> visual_failed。
	p5, conn5 := m6NewProtoPage(t, normalizeExistingPathTree(t.TempDir()), core.EngineOptions{})
	conn5.failScreenshot = errors.New("screenshot cdp boom")
	if _, err := p5.CaptureLocator(ctx, "#go"); !core.IsCode(err, core.CodeVisualFailed) {
		t.Fatalf("截图失败应 visual_failed：%v", err)
	}
	// 空选择器 invalid_visual。
	if _, err := p5.CaptureLocator(ctx, "  "); !core.IsCode(err, core.CodeInvalidVisual) {
		t.Fatalf("空选择器应 invalid_visual：%v", err)
	}
}

func TestVisualCompareApproveWorkflowAndAudit(t *testing.T) {
	ctx := context.Background()
	root := normalizeExistingPathTree(t.TempDir())
	p, conn := m6NewProtoPage(t, root, core.EngineOptions{})
	pngA := m6ShotPNG(t, 20, 40, -1, -1)
	pngB := m6ShotPNG(t, 20, 40, 3, 5)
	conn.shot = pngA
	shaA := sha256Hex(pngA)
	shaB := sha256Hex(pngB)
	basePath := filepath.Join(root, "vis", "base.png")
	diffPath := filepath.Join(root, "diffs", "first.png")

	// baseline 缺失 -> visual_failed，并记录 baseline 读审计失败。
	if _, err := p.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: basePath, DiffPath: diffPath}); !core.IsCode(err, core.CodeVisualFailed) {
		t.Fatalf("baseline 缺失应 visual_failed：%v", err)
	}
	if _, err := os.Stat(basePath); !os.IsNotExist(err) {
		t.Fatal("compare 不应创建 baseline")
	}
	// Approver 为空 -> invalid_visual。
	if _, err := p.ApproveBaseline(ctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: basePath}); !core.IsCode(err, core.CodeInvalidVisual) {
		t.Fatalf("缺 Approver 应 invalid_visual：%v", err)
	}
	// 首次审批创建 baseline（自动创建父目录）。
	res, err := p.ApproveBaseline(ctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: basePath, Approver: "alice", Note: "initial"})
	if err != nil {
		t.Fatalf("ApproveBaseline create: %v", err)
	}
	if res.Replaced || res.PreviousSHA256 != "" || res.SHA256 != shaA || res.Size != int64(len(pngA)) || res.Width != 20 || res.Height != 40 ||
		res.Artifact.Kind != core.ArtifactBaseline || res.ApprovedBy != "alice" {
		t.Fatalf("首次审批结果异常：%+v", res)
	}
	if string(m6ReadFile(t, basePath)) != string(pngA) {
		t.Fatal("baseline 文件内容不符")
	}

	// 相同图匹配：不写 diff 文件。
	match, err := p.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: basePath, DiffPath: diffPath})
	if err != nil {
		t.Fatalf("CompareVisual match: %v", err)
	}
	if !match.Matched || match.DimensionMismatch || match.DiffPixels != 0 || match.DiffWritten || match.DiffPath != "" ||
		match.BaselineSHA256 != shaA || match.ActualSHA256 != shaA {
		t.Fatalf("匹配结果异常：%+v", match)
	}
	if _, err := os.Stat(diffPath); !os.IsNotExist(err) {
		t.Fatal("匹配时不应写 diff 文件")
	}

	// 1px 改动检出 + 差分图 + baseline 不变。
	conn.shot = pngB
	mis, err := p.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: basePath, DiffPath: diffPath})
	if err != nil {
		t.Fatalf("CompareVisual mismatch: %v", err)
	}
	if mis.Matched || mis.DiffPixels != 1 || mis.DiffWritten == false || mis.DiffPath != diffPath || mis.DiffRatio <= 0 || mis.MaxChannelDiff != 1 {
		t.Fatalf("1px 改动结果异常：%+v", mis)
	}
	diffData := m6ReadFile(t, diffPath)
	if w, h, err := core.VisualPNGSize(diffData); err != nil || w != 20 || h != 40 {
		t.Fatalf("差分图异常：%dx%d err=%v", w, h, err)
	}
	if string(m6ReadFile(t, basePath)) != string(pngA) {
		t.Fatal("compare 不应修改 baseline")
	}

	// 阈值容忍：MaxDiffPixels=1 或 MaxDiffRatio 足够大均匹配；DiffPath 存在也不写。
	tolerated, err := p.CompareVisual(ctx, core.VisualCompareOptions{
		Selector: "#go", BaselinePath: basePath, DiffPath: filepath.Join(root, "diffs", "tol.png"),
		Threshold: core.VisualThreshold{MaxDiffPixels: 1},
	})
	if err != nil {
		t.Fatalf("CompareVisual tolerated: %v", err)
	}
	if !tolerated.Matched || tolerated.DiffWritten || tolerated.DiffPixels != 1 {
		t.Fatalf("MaxDiffPixels 容忍异常：%+v", tolerated)
	}

	// 无 DiffPath 的 mismatch 仍返回 mismatch 但不写文件。
	noDiff, err := p.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: basePath})
	if err != nil {
		t.Fatalf("CompareVisual no diff: %v", err)
	}
	if noDiff.Matched || noDiff.DiffWritten || noDiff.DiffPath != "" || noDiff.DiffPixels != 1 {
		t.Fatalf("无 DiffPath mismatch 结果异常：%+v", noDiff)
	}

	// 审批更新 baseline：atomic replace，返回 PreviousSHA256。
	res2, err := p.ApproveBaseline(ctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: basePath, Approver: "bob", Note: "approve"})
	if err != nil {
		t.Fatalf("ApproveBaseline update: %v", err)
	}
	if !res2.Replaced || res2.PreviousSHA256 != shaA || res2.SHA256 != shaB || res2.ApprovedBy != "bob" {
		t.Fatalf("更新审批结果异常：%+v", res2)
	}
	if string(m6ReadFile(t, basePath)) != string(pngB) {
		t.Fatal("baseline 未更新为 pngB")
	}
	after, err := p.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: basePath})
	if err != nil || !after.Matched {
		t.Fatalf("审批更新后应匹配：res=%+v err=%v", after, err)
	}

	// 尺寸不一致。
	conn.shot = m6ShotPNG(t, 22, 40, -1, -1)
	dim, err := p.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: basePath, DiffPath: filepath.Join(root, "diffs", "dim.png")})
	if err != nil {
		t.Fatalf("CompareVisual dimension mismatch: %v", err)
	}
	if dim.Matched || !dim.DimensionMismatch || !dim.DiffWritten || dim.Width != 22 || dim.BaselineWidth != 20 {
		t.Fatalf("尺寸不一致结果异常：%+v", dim)
	}

	// 错误路径：目标为目录、白名单外、损坏 baseline。
	dirBaseline := filepath.Join(root, "dirbase")
	if err := os.MkdirAll(dirBaseline, 0o755); err != nil {
		t.Fatal(err)
	}
	conn.shot = pngA
	if _, err := p.ApproveBaseline(ctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: dirBaseline, Approver: "alice"}); !core.IsCode(err, core.CodeVisualFailed) {
		t.Fatalf("baseline 目标为目录应 visual_failed：%v", err)
	}
	outside := filepath.Join(normalizeExistingPathTree(t.TempDir()), "base.png")
	if _, err := p.ApproveBaseline(ctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: outside, Approver: "alice"}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外审批应 path_not_allowed：%v", err)
	}
	if _, err := p.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: outside}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外比较应 path_not_allowed：%v", err)
	}
	corrupt := filepath.Join(root, "corrupt.png")
	if err := os.WriteFile(corrupt, []byte("not-png"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: corrupt}); !core.IsCode(err, core.CodeVisualFailed) {
		t.Fatalf("损坏 baseline 应 visual_failed：%v", err)
	}
	// diff 目标已存在 -> path_not_allowed（不覆盖）。
	conn.shot = pngA
	existingDiff := filepath.Join(root, "existing-diff.png")
	if err := os.WriteFile(existingDiff, []byte("KEEP"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: basePath, DiffPath: existingDiff}); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("diff 已有文件应 path_not_allowed：%v", err)
	}
	if string(m6ReadFile(t, existingDiff)) != "KEEP" {
		t.Fatal("已有 diff 文件被覆盖")
	}

	// 审计动作与固定字段（不含路径/审批人内容）。
	audits := p.engine.opts.Observer.(*core.Recorder).Audits()
	counts := map[string]int{}
	for _, ev := range audits {
		if ev.Action == string(core.LocalFileVisualBaseline) || ev.Action == string(core.LocalFileVisualDiff) {
			counts[ev.Action]++
		}
	}
	if counts[string(core.LocalFileVisualBaseline)] == 0 || counts[string(core.LocalFileVisualDiff)] == 0 {
		t.Fatalf("缺少 visual 审计动作：%+v", counts)
	}
	raw, _ := json.Marshal(audits)
	for _, forbidden := range []string{"alice", "bob", "base.png", "#go", "initial"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("审计事件泄漏可变内容 %q：%s", forbidden, raw)
		}
	}

	// 只读引擎拒绝 baseline 读/写。
	roRoot := normalizeExistingPathTree(t.TempDir())
	pRO, _ := m6NewProtoPage(t, roRoot, core.EngineOptions{ReadOnly: true})
	if _, err := pRO.ApproveBaseline(ctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: filepath.Join(roRoot, "ro.png"), Approver: "alice"}); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读审批应 read_only：%v", err)
	}
	if _, err := pRO.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: filepath.Join(roRoot, "ro.png")}); !core.IsCode(err, core.CodeReadOnly) {
		t.Fatalf("只读比较应 read_only：%v", err)
	}
}

func TestVisualOptionsCapabilityAndCanceled(t *testing.T) {
	ctx := context.Background()
	root := normalizeExistingPathTree(t.TempDir())
	p, _ := m6NewProtoPage(t, root, core.EngineOptions{})

	for _, tc := range []core.VisualCompareOptions{
		{},
		{Selector: "", BaselinePath: "a.png"},
		{Selector: "#go", BaselinePath: ""},
		{Selector: "#go", BaselinePath: "a.png", Threshold: core.VisualThreshold{PixelThreshold: 300}},
	} {
		if _, err := p.CompareVisual(ctx, tc); !core.IsCode(err, core.CodeInvalidVisual) {
			t.Fatalf("非法 compare 选项应 invalid_visual：%+v err=%v", tc, err)
		}
	}
	if _, err := p.ApproveBaseline(ctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: "a.png", Approver: "  "}); !core.IsCode(err, core.CodeInvalidVisual) {
		t.Fatalf("空白 Approver 应 invalid_visual：%v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.CaptureLocator(cctx, "#go"); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消 CaptureLocator 应 canceled：%v", err)
	}
	if _, err := p.CompareVisual(cctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: "a.png"}); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消 CompareVisual 应 canceled：%v", err)
	}
	if _, err := p.ApproveBaseline(cctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: "a.png", Approver: "alice"}); !core.IsCode(err, core.CodeCanceled) {
		t.Fatalf("取消 ApproveBaseline 应 canceled：%v", err)
	}
	p2, _ := m6NewProtoPage(t, normalizeExistingPathTree(t.TempDir()), core.EngineOptions{}, core.CapabilitiesM2|core.CapabilitiesM3)
	if _, err := p2.CaptureLocator(ctx, "#go"); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityVisual Capture 应 unsupported：%v", err)
	}
	if _, err := p2.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: "a.png"}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityVisual Compare 应 unsupported：%v", err)
	}
	if _, err := p2.ApproveBaseline(ctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: "a.png", Approver: "alice"}); !core.IsCode(err, core.CodeUnsupported) {
		t.Fatalf("缺 CapabilityVisual Approve 应 unsupported：%v", err)
	}
	p3, _ := m6NewProtoPage(t, normalizeExistingPathTree(t.TempDir()), core.EngineOptions{})
	p3.markClosed("测试关闭")
	if _, err := p3.CompareVisual(ctx, core.VisualCompareOptions{Selector: "#go", BaselinePath: "a.png"}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭页 Compare 应 detached：%v", err)
	}
	if _, err := p3.ApproveBaseline(ctx, core.VisualApproveOptions{Selector: "#go", BaselinePath: "a.png", Approver: "alice"}); !core.IsCode(err, core.CodeDetached) {
		t.Fatalf("关闭页 Approve 应 detached：%v", err)
	}
}
