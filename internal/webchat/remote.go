//go:build windows

package webchat

import (
	"fmt"
	"time"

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
	srv.SetStatus(func() remote.Status {
		busy := b.eng != nil && b.eng.Running()
		note := ""
		if b.eng == nil {
			note = "模型未配置"
		}
		return remote.Status{Version: core.Version, Model: b.model, WorkDir: b.workDir, Busy: busy, Note: note}
	})
	srv.SetSubmit(func(c remote.Command) {
		b.runGate.Lock()
		defer b.runGate.Unlock()
		if b.eng == nil || b.eng.Running() {
			core.Logf("webchat: remote command ignored (engine busy/unavailable)")
			return
		}
		b.eng.Send(c.Text)
	})
	srv.SetStopHandler(func() (string, bool) {
		if b.eng == nil || !b.eng.Running() {
			return "当前没有运行中的任务", false
		}
		b.eng.Stop()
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
			out = append(out, remote.DeviceView{ID: d.ID, Name: d.Name + " · " + state, Seen: seen, Expires: d.ExpiresAt.Format("01-02 15:04")})
		}
		return out
	}, func(key string) (string, bool) {
		if d, ok := devices.Revoke(key); ok {
			if err := devices.Save(); err != nil {
				core.Logf("webchat: 保存设备注册表失败：%v", err)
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
		_, err := b.selectSession(id)
		return err
	}, func() (string, error) {
		st, err := b.newSession()
		if err != nil {
			return "", err
		}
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
	b.remoteMu.Unlock()
	core.Logf("webchat: remote console started at %s", srv.BaseURL())
	return b.remoteState(), nil
}

func (b *Backend) stopRemote() (map[string]interface{}, error) {
	b.remoteMu.Lock()
	srv := b.remote
	b.remote = nil
	b.remoteMu.Unlock()
	if srv != nil {
		_ = srv.Stop()
		core.Logf("webchat: remote console stopped")
	}
	return b.remoteState(), nil
}
