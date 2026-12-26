package agent

import (
	"strings"
	"testing"
)

func TestCollectImagesFromDesktopScreenshot(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	out := "已截取桌面：主屏幕全屏\n[[img:data:image/png;base64,AAAA]]"
	e.collectImages("desktop_screenshot", out)
	if len(e.pendingImgs) != 1 || e.pendingImgs[0] != "data:image/png;base64,AAAA" {
		t.Fatalf("desktop_screenshot 图片未收集：%v", e.pendingImgs)
	}
	// 不返回图片的工具即使带标记也不应收集。
	e.collectImages("run_command", out)
	if len(e.pendingImgs) != 1 {
		t.Fatalf("非图片工具不应收集图片：%v", e.pendingImgs)
	}
	stripped := stripImageMarkers(out)
	if strings.Contains(stripped, "[[img:") || !strings.Contains(stripped, "已截取桌面") {
		t.Fatalf("stripImageMarkers 结果不符：%q", stripped)
	}
	var events []Event
	e.Emit = func(ev Event) { events = append(events, ev) }
	e.flushPendingImages()
	if len(e.Messages) == 0 {
		t.Fatal("flushPendingImages 应追加多模态消息")
	}
	last := e.Messages[len(e.Messages)-1]
	if last.Role != "user" || !last.HasImages() {
		t.Fatalf("最后一条消息应是带图 user 消息：%+v", last)
	}
	if len(e.pendingImgs) != 0 {
		t.Fatalf("flush 后 pendingImgs 应清空：%v", e.pendingImgs)
	}
	found := false
	for _, ev := range events {
		if ev.Kind == "tool_images" {
			found = true
			if ev.MsgIdx != len(e.Messages)-1 || ev.Count != 1 {
				t.Fatalf("tool_images 元数据不符：%+v (msgs=%d)", ev, len(e.Messages))
			}
			if strings.Contains(ev.Text, "data:image/") || strings.Contains(ev.Detail, "data:image/") {
				t.Fatalf("tool_images 不应携带 base64：%+v", ev)
			}
		}
	}
	if !found {
		t.Fatalf("flushPendingImages 应发出 tool_images 事件：%v", events)
	}
}

func TestCollectImagesFromBrowserObserve(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	e.collectImages("browser_observe", "页面正文\n[[img:data:image/png;base64,BBBB]]")
	if len(e.pendingImgs) != 1 {
		t.Fatalf("browser_observe 截图未收集：%v", e.pendingImgs)
	}
}

func TestCollectImagesFromDesktopClipboard(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	e.collectImages("desktop_clipboard", "剪贴板图片\n[[img:data:image/png;base64,CCCC]]")
	if len(e.pendingImgs) != 1 || e.pendingImgs[0] != "data:image/png;base64,CCCC" {
		t.Fatalf("desktop_clipboard 图片未收集：%v", e.pendingImgs)
	}
}

func TestCollectImagesFromDesktopActionScreenshot(t *testing.T) {
	e := New(nil, "m", t.TempDir())
	e.collectImages("desktop_mouse", "click\n动作后验证截图\n[[img:data:image/png;base64,DDDD]]")
	if len(e.pendingImgs) != 1 {
		t.Fatalf("desktop_mouse 动作后截图未收集：%v", e.pendingImgs)
	}
}

func TestPermDetailDesktopTools(t *testing.T) {
	detail := permDetail("desktop_mouse", map[string]interface{}{
		"action": "click", "x": float64(10), "y": float64(20),
	})
	for _, want := range []string{"鼠标动作：click", "坐标：(10,20)"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("desktop_mouse 确认详情缺少 %q：%s", want, detail)
		}
	}
	detail = permDetail("desktop_uia", map[string]interface{}{
		"action": "set_value", "name": "文件名", "text": "报告.txt",
	})
	for _, want := range []string{"控件动作：set_value", "控件名称：文件名", "报告.txt"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("desktop_uia 确认详情缺少 %q：%s", want, detail)
		}
	}
	detail = permDetail("desktop_window", map[string]interface{}{"action": "move", "x": float64(100), "width": float64(800)})
	for _, want := range []string{"窗口动作：move", "当前前台窗口", "x=100", "width=800"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("desktop_window 确认详情缺少 %q：%s", want, detail)
		}
	}
}
