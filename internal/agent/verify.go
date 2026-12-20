package agent

import (
	"context"
	"os"
	"strings"
	"time"
	"win7harness/internal/policy"

	"win7harness/internal/core"
	"win7harness/internal/tools"
)

// 验证闭环（auto-verify）。
//
// 竞品普遍在做这件事的原因很实在：模型"改完了"和"改对了"是两件事。
// 只靠模型自查，最常见的结果是它宣布完成，而代码根本编译不过。
// 这里的做法是把"构建 + 测试"变成模型回合的一部分：
//
//	本轮发生过写盘/执行类工具 → 模型准备收尾时自动跑一次验证
//	→ 失败就把精简后的失败报告回灌成一条新消息，让模型在同一轮里继续修
//	→ 默认最多 3 次，避免和环境问题死磕烧 token。
//
// 开关：VerifyMode = "off" | "auto"，未设置时看环境变量 W7H_VERIFY=1。

// DefaultMaxVerifyRounds 自动验证的默认最大轮数。
const DefaultMaxVerifyRounds = 3

// VerifyModeOff / VerifyModeAuto 是合法的模式值。
const (
	VerifyModeOff  = "off"
	VerifyModeAuto = "auto"
)

// verifyEnabled 判断是否应对本引擎启用自动验证。
func (e *Engine) verifyEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(e.VerifyMode)) {
	case VerifyModeOff:
		return false
	case VerifyModeAuto:
		return true
	}
	return strings.TrimSpace(os.Getenv("W7H_VERIFY")) == "1"
}

// VerifyEnabled 供界面查询当前是否启用自动验证。
func (e *Engine) VerifyEnabled() bool { return e.verifyEnabled() }

// VerifyLimit 返回自动验证的最大轮数（含默认值）。
func (e *Engine) VerifyLimit() int {
	if e.MaxVerifyRounds > 0 {
		return e.MaxVerifyRounds
	}
	return DefaultMaxVerifyRounds
}

// CurrentRound 返回当前请求内正在执行的工具循环轮次（1 起），供恢复日志记录进度。
func (e *Engine) CurrentRound() int { return e.turnState.round() }

// MarkWrite 记录本轮发生过写类操作，供自动验证判断"有没有必要跑"。
// paths 可选：能定位到具体文件时，自动验证只跑受影响包。
func (e *Engine) MarkWrite(name string, paths ...string) {
	e.turnState.markWrite(name, paths...)
}

// verifyBudget 返回单次验证的步超时。
func (e *Engine) verifyBudget() time.Duration {
	if e.VerifyTimeout > 0 {
		return e.VerifyTimeout
	}
	return 5 * time.Minute
}

// runVerify 执行一次构建 + 测试验证。
func (e *Engine) runVerify(ctx context.Context) tools.VerifyResult {
	tctx := &tools.Context{
		WorkDir: e.WorkDir,
		Ctx:     ctx, // 用户点“停止”时杀掉构建/测试的整棵进程树，而不是空转到完
		// 自动验证也是执行项目代码，必须与 run_command 共用同一档沙箱。
		SandboxMode: e.SandboxMode,
		Progress: func(s string) {
			e.emit(Event{Kind: "status", Text: s})
		},
	}
	if e.Confirm != nil {
		tctx.Confirm = e.confirmGate
	}
	// 用户点了停止时不要继续跑构建，否则"停止"要等几分钟才生效。
	// 能定位到改动文件时只跑受影响包；run_command 等不可定位的改动退回全量。
	done := make(chan tools.VerifyResult, 1)
	targets := e.turnState.changed()
	core.SafeGo("agent/verify.go:113", func() {
		done <- tools.VerifyProjectTargets(tctx, e.WorkDir, "", e.verifyBudget(), targets)
	})
	select {
	case res := <-done:
		return res
	case <-ctx.Done():
		return tools.VerifyResult{Skipped: "用户已停止"}
	}
}

// autoVerifyApproved 在 ask 模式下为自动验证加一次会话级授权。
// auto 模式是用户显式选择“自动跑构建/测试”，不再额外弹框；
// ask 模式代表用户希望执行类操作逐个确认，因此第一次验证前问一次。
func (e *Engine) autoVerifyApproved() bool {
	if e.Policy == nil || e.Policy.Mode != policy.PermAsk {
		return true
	}
	if e.turnState.trusted() {
		return true
	}
	if e.Confirm == nil {
		e.emit(Event{Kind: "notice", Text: "自动验证已跳过：当前没有确认通道，无法授权执行构建/测试。"})
		return false
	}
	ok := e.confirmGate("自动验证（构建/测试）",
		"本轮改动了代码。是否授权在工作区执行项目构建/测试？\n\n"+
			"构建/测试命令来自项目文件（go.mod / package.json / Cargo.toml 等），"+
			"会以当前用户权限运行；授权后本会话不再重复询问。")
	if !ok {
		e.emit(Event{Kind: "notice", Text: "自动验证已跳过：用户未授权执行构建/测试。"})
		return false
	}
	e.turnState.trust()
	return true
}

// autoVerify 在模型准备收尾时决定是否插入一轮验证。
// 返回值 report 非空表示需要把失败报告回灌给模型继续。
func (e *Engine) autoVerify(ctx context.Context, tries *int) (report string, ran bool) {
	if !e.verifyEnabled() || !e.turnState.wrote() {
		return "", false
	}
	limit := e.MaxVerifyRounds
	if limit <= 0 {
		limit = DefaultMaxVerifyRounds
	}
	if *tries >= limit {
		e.emit(Event{Kind: "notice", Text: "自动验证已达上限（" +
			itoa(limit) + " 次），仍未全绿。请查看上面的失败摘要后自行决定是否继续。"})
		return "", false
	}
	if !e.autoVerifyApproved() {
		return "", false
	}
	*tries++
	if len(e.turnState.changed()) > 0 {
		e.emit(Event{Kind: "status", Text: "自动验证中（构建 + 受影响包测试）…"})
	} else {
		e.emit(Event{Kind: "status", Text: "自动验证中（构建 + 全量测试）…"})
	}
	res := e.runVerify(ctx)
	if ctx.Err() != nil && e.isSteerStop() {
		// 插话取消自动验证：不发“用户已停止”这类误导性 notice，直接交给续跑逻辑。
		return "", false
	}
	if res.Skipped != "" {
		e.emit(Event{Kind: "notice", Text: res.VerifySummary()})
		return "", false
	}
	e.emit(Event{Kind: "notice", Text: res.VerifySummary()})
	if res.OK {
		return "", true
	}
	return res.Report + "\n\n" + tools.HumanVerifyHint, true
}

// itoa 避免为一个整数格式化引入 strconv 到热点路径（可读性优先，量级极小）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
