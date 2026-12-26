//go:build windows

package webchat

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"win7harness/internal/agent"
	"win7harness/internal/core"
	"win7harness/internal/remote"
)

func (b *Backend) remoteState() map[string]interface{} {
	b.remoteMu.Lock()
	srv := b.remote
	b.remoteMu.Unlock()
	cfg := b.cfg
	out := map[string]interface{}{
		"running": false,
		"url":     "",
		"pair":    "",
		"code":    "",
		"qr":      [][]bool{},
		"port":    cfg.RemotePort,
		"lan":     cfg.RemoteLAN,
		"https":   cfg.RemoteHTTPS,
		"note":    "",
	}
	if srv == nil {
		return out
	}
	out["running"] = true
	out["url"] = srv.BaseURL()
	out["pair"] = srv.PairURL()
	out["code"] = srv.PairCode()
	out["https"] = srv.HTTPS()
	if q, err := core.EncodeQR(srv.PairURL()); err == nil && q != nil {
		out["qr"] = q.Modules
	}
	return out
}

func (b *Backend) startRemote() (map[string]interface{}, error) {
	b.remoteMu.Lock()
	if b.remote != nil {
		b.remoteMu.Unlock()
		return b.remoteState(), nil
	}
	b.remoteMu.Unlock()
	cfg := b.cfg
	srv := remote.NewServer()
	srv.SetSessionDir(core.SessionsDir())
	srv.SetApprovalHub(cfg.RemoteApproval)
	srv.SetTheme(cfg.Theme)
	srv.SetStatus(func() remote.Status {
		busy := b.eng != nil && b.eng.Running()
		note := ""
		if b.eng == nil {
			note = "模型未配置"
		}
		return remote.Status{Version: core.Version, Model: b.model, WorkDir: b.workDir, Busy: busy, Note: note}
	})
	srv.SetSubmit(func(c remote.Command) {
		b.handleRemoteCommand(c)
	})
	srv.SetStopHandler(func() (string, bool) {
		if b.eng == nil || !b.eng.Running() {
			return "当前没有运行中的任务", false
		}
		// 统一走 b.stop()：除停止引擎外，还要暂停残留 steerQueue、推送队列变化并落盘。
		_ = b.stop()
		return "已请求停止当前任务", true
	})

	devices := core.LoadDevices(core.DevicesPath())
	srv.SetDeviceRegistry(func(name, tok string) {
		if _, err := devices.Add(name, tok, 7*24*time.Hour); err == nil {
			if err := devices.Save(); err != nil {
				core.Logf("webchat: 保存设备注册表失败：%v", err)
			}
		}
	}, func(tok string) bool {
		_, ok := devices.Verify(tok, time.Now())
		return ok
	})
	srv.SetDevicesHook(func(caller string) []remote.DeviceView {
		list := devices.List()
		out := make([]remote.DeviceView, 0, len(list))
		now := time.Now()
		for _, d := range list {
			state := "有效"
			if d.Expired(now) {
				state = "已过期"
			}
			seen := "从未连接"
			if !d.LastSeen.IsZero() {
				seen = d.LastSeen.Format("01-02 15:04")
			}
			current := caller != "" && subtle.ConstantTimeCompare([]byte(d.TokenHash), []byte(caller)) == 1
			out = append(out, remote.DeviceView{ID: d.ID, Name: d.Name + " · " + state, Seen: seen, Expires: d.ExpiresAt.Format("01-02 15:04"), Current: current})
		}
		return out
	}, func(key string) (string, bool) {
		if d, ok := devices.Revoke(key); ok {
			if err := devices.Save(); err != nil {
				core.Logf("webchat: 保存设备注册表失败：%v", err)
			}
			// 吊销必须同时作废本次进程内存里的 token，否则“已下线”的手机还能继续用。
			if d.Tok != "" {
				srv.ForgetToken(d.Tok)
			}
			return d.Name, true
		}
		return "", false
	})
	srv.SetPlansHook(func() []remote.PlanView {
		st := core.LoadSchedules(core.SchedulesPath())
		out := make([]remote.PlanView, 0, len(st.Items))
		for _, s := range st.Items {
			if s == nil {
				continue
			}
			when := scheduleWhen(*s)
			next := ""
			if !s.NextRun.IsZero() {
				next = s.NextRun.Format("01-02 15:04")
			}
			last := ""
			if !s.LastRun.IsZero() {
				last = s.LastRun.Format("01-02 15:04")
			}
			out = append(out, remote.PlanView{ID: s.ID, Name: s.Prompt, Spec: when, On: s.Enabled, Next: next, Last: last, Runs: s.Runs})
		}
		return out
	}, func(id string, on bool) (bool, string) {
		st := core.LoadSchedules(core.SchedulesPath())
		if _, ok := st.SetEnabled(id, on, time.Now()); !ok {
			return false, "任务不存在"
		}
		return true, ""
	})
	srv.SetMetricsHook(func() interface{} { return b.usage() })
	srv.SetSessionSwitchHook(func(id string) error {
		st, err := b.selectSession(id)
		if err != nil {
			return err
		}
		b.dispatch("sessionState", st)
		return nil
	}, func() (string, error) {
		st, err := b.newSession()
		if err != nil {
			return "", err
		}
		b.dispatch("sessionState", st)
		id, _ := st["session_id"].(string)
		return id, nil
	})

	addr := remote.ListenAddr(cfg.RemoteLAN, cfg.RemotePort)
	var err error
	if cfg.RemoteHTTPS {
		certPEM, keyPEM, cerr := remote.LoadOrCreateSelfSignedCert(remote.CertHosts(), remote.CertDays)
		if cerr != nil {
			return nil, fmt.Errorf("证书生成失败：%v", cerr)
		}
		_, err = srv.StartHTTPS(addr, certPEM, keyPEM)
	} else {
		_, err = srv.Start(addr)
	}
	if err != nil {
		return nil, err
	}
	b.remoteMu.Lock()
	b.remote = srv
	b.remoteSig = b.remoteListenSig(cfg)
	b.remoteMu.Unlock()
	core.Logf("webchat: remote console started at %s", srv.BaseURL())
	return b.remoteState(), nil
}

// handleRemoteCommand 执行手机端提交的指令；带 session_id 时先切到目标会话，
// 这样手机可以从会话列表任选一个会话发送，而不必先让电脑端手动切换。
func (b *Backend) handleRemoteCommand(c remote.Command) {
	target := strings.TrimSpace(c.SessionID)
	if target != "" {
		rec := b.activeSession()
		if rec == nil || rec.ID != target {
			st, err := b.selectSession(target)
			if err != nil {
				core.Logf("webchat: remote switch session %s failed: %v", target, err)
				b.pushRemoteEvent("err", "切换会话失败："+err.Error())
				return
			}
			// 同步刷新桌面端页面，避免手机切了会话而电脑端还停在旧会话。
			b.dispatch("sessionState", st)
		}
	}
	rec := b.activeSession()
	if b.eng == nil || rec == nil {
		core.Logf("webchat: remote command ignored (engine unavailable)")
		b.pushRemoteEvent("notice", "模型未配置，手机指令未执行")
		return
	}
	rt := b.runtimeFor(rec.ID)
	if rt == nil || rt.eng == nil {
		core.Logf("webchat: remote command ignored (runtime unavailable)")
		b.pushRemoteEvent("notice", "电脑端会话尚未就绪，手机指令未执行")
		return
	}
	if rt.eng.Running() {
		// 目标会话正在生成：不再直接丢弃，按手机端选择的模式走 steer 插话 / 排队。
		mode := strings.ToLower(strings.TrimSpace(c.Mode))
		if mode == "" {
			mode = "inject_now"
		}
		payload, err := json.Marshal(steerRequest{
			SessionID:   rec.ID,
			Mode:        mode,
			Message:     c.Text,
			ClientMsgID: c.ID,
		})
		if err != nil {
			b.pushRemoteEvent("notice", "手机指令未执行："+err.Error())
			return
		}
		res, err := b.steer(string(payload))
		if err != nil {
			core.Logf("webchat: remote steer failed: %v", err)
			b.pushRemoteEvent("notice", "手机指令未执行："+err.Error())
			return
		}
		switch res["status"] {
		case "accepted":
			b.pushRemoteEvent("notice", "已插话：当前任务将立即转向")
		case "soft_accepted":
			b.pushRemoteEvent("notice", "已插话：当前工具执行完后转向")
		case "queued":
			b.pushRemoteEvent("notice", "已排入下一轮")
		case "sent_as_new":
			b.pushRemoteEvent("notice", "当前任务刚好结束，已作为新消息发送")
		case "queue_full":
			b.pushRemoteEvent("notice", "排队消息已达上限，手机指令未执行")
		case "duplicate":
			b.pushRemoteEvent("notice", "重复指令已忽略")
		default:
			if msg, _ := res["message"].(string); msg != "" {
				b.pushRemoteEvent("notice", "手机指令未执行："+msg)
			} else {
				b.pushRemoteEvent("notice", fmt.Sprintf("手机指令未执行（%v）", res["status"]))
			}
		}
		return
	}
	if _, err := b.sendPlainToRuntime(rt, rec.ID, c.Text, "", true); err != nil {
		core.Logf("webchat: remote command failed: %v", err)
		b.pushRemoteEvent("notice", "手机指令未执行："+err.Error())
	}
}

func (b *Backend) stopRemote() (map[string]interface{}, error) {
	b.flushRemoteStream()
	b.remoteMu.Lock()
	srv := b.remote
	b.remote = nil
	b.remoteSig = ""
	b.remoteMu.Unlock()
	if srv != nil {
		srv.AbortApprovals()
		_ = srv.Stop()
		core.Logf("webchat: remote console stopped")
	}
	return b.remoteState(), nil
}

func (b *Backend) remoteListenSig(cfg *core.Config) string {
	if cfg == nil {
		return ""
	}
	return fmt.Sprintf("%v|%d|%v", cfg.RemoteLAN, cfg.RemotePort, cfg.RemoteHTTPS)
}

// syncRemoteSettings 把“启用远程指挥台 / 审批开关 / 监听参数”立即落到运行中的服务。
// 监听参数变化会导致配对地址变化，需要重启监听；审批开关则热更新。
func (b *Backend) syncRemoteSettings() {
	cfg := b.cfg
	if cfg == nil {
		return
	}
	wantSig := b.remoteListenSig(cfg)
	b.remoteMu.Lock()
	srv := b.remote
	curSig := b.remoteSig
	enabled := cfg.RemoteEnabled
	approval := cfg.RemoteApproval
	b.remoteMu.Unlock()
	if srv != nil {
		srv.SetApprovalHub(approval)
		srv.SetTheme(cfg.Theme)
	}
	switch {
	case !enabled && srv != nil:
		_, _ = b.stopRemote()
	case enabled && srv == nil:
		if _, err := b.startRemote(); err != nil {
			core.Logf("webchat: 自动启动远程指挥台失败：%v", err)
		}
	case enabled && srv != nil && curSig != wantSig:
		_, _ = b.stopRemote()
		if _, err := b.startRemote(); err != nil {
			core.Logf("webchat: 重启远程指挥台失败：%v", err)
		}
	}
}

// remoteSessionActive 只把当前显示会话的事件推到手机，避免后台定时任务刷屏。
func (b *Backend) remoteSessionActive(sid string) bool {
	rec := b.activeSession()
	if rec == nil || sid == "" {
		return true
	}
	return rec.ID == sid
}

func (b *Backend) pushRemoteEvent(kind, text string) {
	if strings.TrimSpace(text) == "" && kind != "turn" {
		return
	}
	b.remoteMu.Lock()
	srv := b.remote
	b.remoteMu.Unlock()
	if srv == nil {
		return
	}
	srv.PushEvent(kind, text)
}

const (
	remoteStreamFlushDelay = 1200 * time.Millisecond
	remoteStreamMaxBytes   = 1500
)

func (b *Backend) takeRemoteStreamLocked() (string, string) {
	if b.remoteStreamTimer != nil {
		b.remoteStreamTimer.Stop()
		b.remoteStreamTimer = nil
	}
	kind := b.remoteStreamKind
	text := b.remoteStreamBuf.String()
	b.remoteStreamBuf.Reset()
	b.remoteStreamKind = ""
	b.remoteStreamSID = ""
	return kind, text
}

// pushRemoteDelta 合并流式正文再推给手机：逐 token 推会让手机端变成几十条碎片消息。
func (b *Backend) pushRemoteDelta(sid, kind, text string) {
	if kind != "content" || text == "" || !b.remoteSessionActive(sid) {
		return
	}
	b.remoteMu.Lock()
	has := b.remote != nil
	b.remoteMu.Unlock()
	if !has {
		return
	}
	b.remoteStreamMu.Lock()
	var flushKind, flushText string
	if b.remoteStreamKind != "" && (b.remoteStreamSID != sid || b.remoteStreamKind != kind) {
		flushKind, flushText = b.takeRemoteStreamLocked()
	}
	if b.remoteStreamKind == "" {
		b.remoteStreamKind = kind
		b.remoteStreamSID = sid
	}
	b.remoteStreamBuf.WriteString(text)
	if b.remoteStreamBuf.Len() >= remoteStreamMaxBytes {
		k, t := b.takeRemoteStreamLocked()
		if flushText == "" {
			flushKind, flushText = k, t
		} else {
			flushText += t
		}
	}
	if b.remoteStreamKind != "" && b.remoteStreamTimer == nil {
		b.remoteStreamTimer = time.AfterFunc(remoteStreamFlushDelay, b.flushRemoteStream)
	}
	b.remoteStreamMu.Unlock()
	if flushText != "" {
		b.pushRemoteEvent(flushKind, flushText)
	}
}

func (b *Backend) flushRemoteStream() {
	b.remoteStreamMu.Lock()
	kind, text := b.takeRemoteStreamLocked()
	b.remoteStreamMu.Unlock()
	if text != "" {
		b.pushRemoteEvent(kind, text)
	}
}

// pushRemoteBoundary 把工具调用、报错与通知推到手机实时流。
func (b *Backend) pushRemoteBoundary(sid string, ev agent.Event) {
	if !b.remoteSessionActive(sid) {
		return
	}
	switch ev.Kind {
	case "turn_start", "turn_end":
		// 轮次边界标记：手机端据此把上一段流式正文收成独立气泡。
		b.pushRemoteEvent("turn", "")
	case "tool_start":
		name := strings.TrimSpace(ev.Name)
		if name == "" {
			name = "工具调用"
		}
		if args := strings.TrimSpace(ev.Args); args != "" {
			if r := []rune(args); len(r) > 300 {
				args = string(r[:300]) + "…"
			}
			name += " " + args
		}
		b.pushRemoteEvent("tool", name)
	case "tool_end":
		name := strings.TrimSpace(ev.Name)
		state := "完成"
		if ev.Err {
			state = "失败"
		}
		b.pushRemoteEvent("tool", name+" "+state)
	case "error", "budget":
		b.pushRemoteEvent("err", ev.Text)
	case "notice":
		b.pushRemoteEvent("notice", ev.Text)
	}
}
