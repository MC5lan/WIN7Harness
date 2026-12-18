//go:build windows

package webchat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/bootstrap"
	"win7harness/internal/core"
	"win7harness/internal/selftest"
	"win7harness/internal/tools"
)

type doctorForm struct {
	ProviderID string `json:"provider_id"`
	BaseURL    string `json:"base_url"`
	Protocol   string `json:"protocol"`
	APIKey     string `json:"api_key"`
	ClearKey   bool   `json:"clear_key"`
	NoAuth     bool   `json:"no_auth"`
	Model      string `json:"model"`
	ModelsOnly bool   `json:"models_only"`
}

// diagnostics runs the same offline 81-case suite as selftest_run. It is
// synchronous because the suite takes a few seconds and the WebView page shows
// a disabled button while waiting.
func (b *Backend) diagnostics() (map[string]interface{}, error) {
	dir := filepath.Join(core.LocalDataDir(), "webui-diagnostics")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	rep := selftest.Run(selftest.Options{
		WorkDir: dir,
		Timeout: 60 * time.Second,
	})
	ocr := "未检测到 tesseract（read_image 仍可直接把图片交给视觉模型）"
	if name, p := tools.OCREngineName(); name != "" {
		ocr = name + " 可用：" + p
	}
	return map[string]interface{}{
		"ok":    rep.OK(),
		"pass":  rep.Count(selftest.StatusPass),
		"fail":  rep.Count(selftest.StatusFail),
		"skip":  rep.Count(selftest.StatusSkip),
		"total": rep.Total(),
		"text":  rep.Text(),
		"ocr":   ocr,
	}, nil
}

// probeEndpointAsync 立即返回，把 HTTP 探测放到后台协程，结束后通过
// WebView 消息循环回调页面。同步版本会阻塞 Win32 消息循环 25 秒，
// 用户看到的就是「测试连接时整个界面短时间未响应」。
func (b *Backend) probeEndpointAsync(f doctorForm, token int64) error {
	core.SafeGo("webchat/probeEndpoint", func() {
		res, err := b.probeEndpoint(f)
		msg := map[string]interface{}{"token": token, "result": res}
		if err != nil {
			msg["error"] = err.Error()
		}
		b.dispatch("probeEndpointResult", msg)
	})
	return nil
}

// probeEndpoint uses the current settings form values (even before Save) to
// test /models or run the full 3-step llm.Doctor endpoint probe.
func (b *Backend) probeEndpoint(f doctorForm) (map[string]interface{}, error) {
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	cfg := b.cfg.Clone()
	p := cfg.Provider()
	for _, cand := range cfg.Providers {
		if cand.ID == strings.TrimSpace(f.ProviderID) {
			p = cand
			break
		}
	}
	if strings.TrimSpace(f.Protocol) != "" {
		p.Protocol = core.NormalizeProtocol(f.Protocol)
	}
	base := strings.TrimSpace(f.BaseURL)
	if base != "" {
		base = core.NormalizeBaseURL(base)
		if !strings.HasPrefix(base, "http") {
			base = "http://" + base
		}
		p.BaseURL = base
	}
	if strings.TrimSpace(p.BaseURL) == "" {
		return nil, errors.New("请先填写 Base URL")
	}
	p.NoAuth = f.NoAuth
	if f.ClearKey {
		p.APIKey = ""
	} else if k := strings.TrimSpace(f.APIKey); k != "" {
		p.APIKey = k
	}
	model := core.NormalizeModelID(p.BaseURL, strings.TrimSpace(f.Model))
	if model == "" {
		model = p.Model
	}
	p.Model = model

	client, _, _ := bootstrap.NewClientFor(cfg, p, model)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	var models []string
	var caps map[string]core.ModelCapabilities
	if infos, merr := client.ListModelsWithMeta(ctx); merr == nil && len(infos) > 0 {
		caps = map[string]core.ModelCapabilities{}
		for _, info := range infos {
			models = append(models, info.ID)
			if info.ContextWindow > 0 || info.MaxOutput > 0 {
				caps[info.ID] = core.ModelCapabilities{
					ContextWindow: info.ContextWindow,
					MaxOutput:     info.MaxOutput,
					Source:        "端点 /models 元数据",
				}
			}
		}
		// 不在探测线程里写回 b.cfg：配置对象由 UI 线程持有，页面会根据返回的
		// models/model_caps 自己更新内存态，保存时再统一落盘。
	} else if f.ModelsOnly && merr != nil {
		return nil, merr
	}

	if f.ModelsOnly {
		return map[string]interface{}{
			"ok":         true,
			"models":     models,
			"model_caps": caps,
		}, nil
	}

	rep := client.Doctor(ctx)
	return map[string]interface{}{
		"ok":         rep.OK(),
		"text":       rep.Text(),
		"models":     models,
		"model_caps": caps,
	}, nil
}
