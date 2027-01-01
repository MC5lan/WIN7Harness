package agent

// 多模态（图片输入）支持：把本地图片路径转成 llm 消息里的 image_url 段。
// 兼顾老服务端：纯文本消息不产生 Parts，请求体与 v1.7 完全一致。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"win7harness/internal/core"
	"win7harness/internal/llm"
)

// BuildUserMessage 构造一条可带图片的用户消息。images 为本地图片绝对路径。
// 返回的消息中 Content 为文本，Parts 为图片段。
func BuildUserMessage(text string, images []string) (llm.Message, error) {
	m := llm.Message{Role: "user", Content: text}
	if len(images) == 0 {
		return m, nil
	}
	if len(images) > core.MaxImagesPerMessage {
		images = images[:core.MaxImagesPerMessage]
	}
	var errs []string
	for _, p := range images {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			errs = append(errs, fmt.Sprintf("%s 不存在", filepath.Base(p)))
			continue
		}
		dataURL, err := core.ImageDataURL(p, core.MaxImageSide)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s 无法解析（%v）", filepath.Base(p), err))
			continue
		}
		m.Parts = append(m.Parts, llm.ImagePart(dataURL))
	}
	if len(errs) > 0 {
		if len(m.Parts) > 0 {
			return m, fmt.Errorf("部分图片未能附加：%s", strings.Join(errs, "；"))
		}
		return m, fmt.Errorf("图片未能附加：%s", strings.Join(errs, "；"))
	}
	return m, nil
}

// SendWithImages 发送一条带图片的用户消息（images 为本地图片路径，可为空）。
func (e *Engine) SendWithImages(userText string, images []string) {
	e.trySendWithImages(userText, images)
}

// TrySendWithImages 与 SendWithImages 相同，但当前正在生成时返回 false 而不是静默忽略。
// 供后台队列在 turn 结束后尝试启动下一轮时判断是否被用户抢先生成。
func (e *Engine) TrySendWithImages(userText string, images []string) bool {
	return e.trySendWithImages(userText, images)
}

func (e *Engine) trySendWithImages(userText string, images []string) bool {
	// 忙时不读取附件文件；处理期间可能有别的发送抢先，仍以最终加锁检查为准。
	if len(images) > 0 && e.Running() {
		return false
	}
	msg, err := BuildUserMessage(userText, images)
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return false
	}
	// 只在取得新一轮所有权后重置写状态，不能影响正在运行的那一轮。
	e.turnState.resetWrite()
	ctx, cancel := context.WithCancel(context.Background())
	e.running = true
	e.cancel = cancel
	e.turnID = e.nextTurnIDLocked()
	turnID := e.turnID
	e.stopReason = stopNone
	e.pendingSteer = nil
	e.pendingSoftSteer = nil
	e.inToolPhase = false
	e.userStopped = false
	e.Messages = append(e.Messages, msg)
	e.setTurnLabel(turnID)
	e.mu.Unlock()

	// 详细日志在消息入队后立即开始；这样崩溃时至少能恢复用户原始任务。
	e.beginTurnLog(msg)
	if err != nil {
		// 已接受发送：附件失败不阻塞文本，也不会作为旧 turn 的错误上报。
		e.emit(Event{Kind: "error", Text: err.Error(), TurnID: turnID})
	}
	e.emit(Event{Kind: "turn_start", TurnID: turnID})
	e.runAsync(ctx)
	return true
}

// releaseRun 在日志收尾后释放引擎；保留 userStopped 供上层处理待发队列。
func (e *Engine) releaseRun() {
	e.mu.Lock()
	cancel := e.cancel
	e.running = false
	e.finishing = false
	e.cancel = nil
	e.runCtx = nil
	e.stopReason = stopNone
	e.pendingSteer = nil
	e.pendingSoftSteer = nil
	e.inToolPhase = false
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// runAsync 在独立 goroutine 上跑 Agent 循环，负责收尾与 panic 兜底。
// Send 与 Retry 共用一份，避免两处收尾逻辑走偏。
// 收到插话时旧轮与新一轮在同一个 goroutine 内先后跑完，不存在“旧引擎还没退出就
// 启动新轮”的异步窗口，也不需要额外的 OnRunDone 协调。
func (e *Engine) runAsync(ctx context.Context) {
	core.SafeGo("agent/multimodal.go:86", func() {
		crashed := false
		// 最后才释放占用：下一轮可在 OnRunDone 里立即接手同一会话日志。
		defer func() {
			e.releaseRun()
			if cb := e.OnRunDone; cb != nil {
				cb()
			}
		}()
		// 正常结束（含用户停止/模型报错）先删日志；panic 时保留供恢复。
		defer func() {
			if !crashed {
				e.finishTurnLog()
			}
		}()
		// 引擎跑在自己的 goroutine 上，panic 会被 Go 直接抛成进程级崩溃。
		// 这里兜住：记录 + 落异常报告 + 给界面一个可读的错误，进程继续可用。
		defer func() {
			if r := recover(); r != nil {
				crashed = true
				e.mu.Lock()
				e.finishing = true
				e.mu.Unlock()
				stack := string(debug.Stack())
				core.Logf("引擎 goroutine 崩溃: %v\n%s", r, stack)
				core.WriteCrashReport("engine-panic", fmt.Sprintf("%v\n\n%s", r, stack))
				e.emit(Event{Kind: "error", Err: true,
					Text: fmt.Sprintf("内部错误：%v（已写入异常报告，可用 /crash 查看）", r)})
			}
		}()
		for {
			res := e.loop(ctx)
			next, ok := e.afterLoop(res)
			if !ok {
				break
			}
			ctx = next
		}
	})
}

// hasImagesInContext 判断当前上下文里是否有图片（用于给出针对性的报错提示）。
func (e *Engine) hasImagesInContext() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := len(e.Messages) - 1; i >= 0 && i >= len(e.Messages)-6; i-- {
		if e.Messages[i].HasImages() {
			return true
		}
	}
	return false
}

// visionHint 当带图请求失败时，追加一条可操作的提示。
// 绝大多数模型已支持原生图片输入，但自建/老模型可能仍只接受纯文本。
func visionHint(err error) string {
	s := ""
	if err != nil {
		s = strings.ToLower(err.Error())
	}
	if !strings.Contains(s, "image") && !strings.Contains(s, "content") &&
		!strings.Contains(s, "400") && !strings.Contains(s, "unsupported") {
		return ""
	}
	return "\n\n提示：当前模型可能不支持图片输入。换一个支持视觉的模型后重试，或去掉图片只发文字。"
}
