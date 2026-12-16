package webchat

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"win7harness/internal/core"
	"win7harness/internal/mcp"
	"win7harness/pkg/plugin"
)

// pluginSettingsGet 返回插件声明式设置表单与当前值；secret 只返回是否已设置。
func (b *Backend) pluginSettingsGet(id string) (map[string]interface{}, error) {
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	b.pluginMu.RLock()
	rec, ok := plugin.Find(b.cfg, id)
	b.pluginMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("插件 %s 未安装", id)
	}
	m, err := plugin.ManifestFor(rec)
	if err != nil {
		return nil, err
	}
	fields := make([]map[string]interface{}, 0, len(m.Settings))
	for _, f := range m.Settings {
		v, has := core.PluginSetting(rec, f.Key)
		if !has && f.Default != "" {
			v, has = f.Default, true
		}
		item := map[string]interface{}{
			"key": f.Key, "label": f.Label, "type": f.Type, "required": f.Required,
			"help": f.Help, "enum": f.Enum, "has_value": has,
		}
		if f.Type != "secret" {
			item["value"] = v
		}
		fields = append(fields, item)
	}
	return map[string]interface{}{
		"id": m.ID, "name": m.Name, "provides": m.Provides, "settings": fields,
	}, nil
}

// pluginSettingsSave 保存清单声明过的设置键；空值表示删除。
func (b *Backend) pluginSettingsSave(id string, values map[string]string) (map[string]interface{}, error) {
	if err := b.pluginBusyError("settings"); err != nil {
		return nil, err
	}
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	b.pluginMu.RLock()
	rec, ok := plugin.Find(b.cfg, id)
	b.pluginMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("插件 %s 未安装", id)
	}
	m, err := plugin.ManifestFor(rec)
	if err != nil {
		return nil, err
	}
	declared := map[string]bool{}
	for _, f := range m.Settings {
		declared[f.Key] = true
	}
	filtered := make(map[string]string, len(values))
	for k, v := range values {
		if !declared[k] {
			return nil, fmt.Errorf("未声明的设置键：%s", k)
		}
		filtered[k] = v
	}
	b.pluginMu.Lock()
	err = core.SetPluginSettings(b.cfg, id, filtered)
	if err == nil {
		err = b.cfg.Save()
	}
	if err == nil {
		core.PublishConfig(b.cfg)
	}
	b.pluginMu.Unlock()
	if err != nil {
		return nil, err
	}
	core.Logf("webchat: 插件 %s 设置已更新（%d 项）", id, len(filtered))
	// 设置文件在 MCP 启动时注入，重启后插件才能读到新值。
	b.bootMCP(true)
	b.restartActiveEngine()
	return b.pluginView(), nil
}

// pluginServiceView 返回某插件可提供的服务名。
func pluginServiceView(m *plugin.Manifest) []string {
	if m == nil {
		return nil
	}
	return append([]string(nil), m.Provides...)
}

// pluginServiceList 返回全部服务、候选插件与当前选择。
func (b *Backend) pluginServiceList() []map[string]interface{} {
	out := make([]map[string]interface{}, 0)
	if b.cfg == nil {
		return out
	}
	b.pluginMu.RLock()
	defer b.pluginMu.RUnlock()
	for _, name := range plugin.ServiceNames() {
		spec, _ := plugin.LookupService(name)
		candidates := make([]map[string]interface{}, 0)
		for _, rec := range b.cfg.Plugins {
			m, err := plugin.ManifestFor(rec)
			if err != nil || !containsString(m.Provides, name) {
				continue
			}
			candidates = append(candidates, map[string]interface{}{
				"id": rec.ID, "name": m.Name, "version": rec.Version, "enabled": rec.Enabled,
			})
		}
		out = append(out, map[string]interface{}{
			"service": name, "summary": spec.Summary, "sensitive": spec.Sensitive,
			"selected": b.cfg.PluginServices[name], "candidates": candidates,
		})
	}
	return out
}

// pluginServiceSet 设置某类服务的默认插件；id 为空表示清除。
func (b *Backend) pluginServiceSet(service, id string) (map[string]interface{}, error) {
	if b.cfg == nil {
		return nil, errors.New("配置未加载")
	}
	if _, ok := plugin.LookupService(service); !ok {
		return nil, fmt.Errorf("未知服务：%s", service)
	}
	if id != "" {
		b.pluginMu.RLock()
		rec, ok := plugin.Find(b.cfg, id)
		b.pluginMu.RUnlock()
		if !ok {
			return nil, fmt.Errorf("插件 %s 未安装", id)
		}
		m, err := plugin.ManifestFor(rec)
		if err != nil {
			return nil, err
		}
		if !containsString(m.Provides, service) {
			return nil, fmt.Errorf("插件 %s 未声明服务 %s", id, service)
		}
	}
	b.pluginMu.Lock()
	if b.cfg.PluginServices == nil {
		b.cfg.PluginServices = map[string]string{}
	}
	if id == "" {
		delete(b.cfg.PluginServices, service)
	} else {
		b.cfg.PluginServices[service] = id
	}
	err := b.cfg.Save()
	if err == nil {
		core.PublishConfig(b.cfg)
	}
	b.pluginMu.Unlock()
	if err != nil {
		return nil, err
	}
	return b.pluginView(), nil
}

// pluginServiceTest 用一段短静音 WAV 调一次服务，验证插件能启动并响应。
func (b *Backend) pluginServiceTest(service string) (string, error) {
	spec, ok := plugin.LookupService(service)
	if !ok {
		return "", fmt.Errorf("未知服务：%s", service)
	}
	if b.cfg == nil {
		return "", errors.New("配置未加载")
	}
	b.pluginMu.RLock()
	id := b.cfg.PluginServices[service]
	rec, found := plugin.Find(b.cfg, id)
	b.pluginMu.RUnlock()
	if !found {
		return "", errors.New("尚未选择服务插件")
	}
	if !rec.Enabled {
		return "", errors.New("插件未启用")
	}
	mcpSpec, err := plugin.MCPSpec(rec)
	if err != nil {
		return "", err
	}
	client, err := mcp.Start(mcpSpec, b.cfg.SandboxMode)
	if err != nil {
		return "", fmt.Errorf("插件启动失败：%w", err)
	}
	defer client.Close()

	audio, err := writeProbeWAV(b.workDir)
	if err != nil {
		return "", err
	}
	defer os.Remove(audio)

	ctx, cancel := context.WithTimeout(context.Background(), spec.Timeout)
	defer cancel()
	out, err := client.CallToolContext(ctx, spec.Tool, map[string]interface{}{
		"audio_path": audio, "language": "zh", "format": "wav", "sample_rate": 16000,
	})
	if err != nil {
		return "", err
	}
	return out, nil
}

// writeProbeWAV 在插件可读目录写一段 0.5 秒静音 WAV，返回路径。
// WASM 插件的读能力限制在工作区内，因此优先用工作区。
func writeProbeWAV(workDir string) (string, error) {
	dir := strings.TrimSpace(workDir)
	if dir == "" {
		dir = os.TempDir()
	}
	dir = filepath.Join(dir, ".win7h-speech-probe")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("probe-%d.wav", time.Now().UnixNano()))
	if err := os.WriteFile(path, silentWAV(500), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// silentWAV 生成 16 kHz 单声道 16 位静音 WAV。
func silentWAV(ms int) []byte {
	const rate = 16000
	n := rate * ms / 1000
	data := make([]byte, n*2)
	buf := make([]byte, 44+len(data))
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:], uint32(36+len(data)))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:], 16)
	binary.LittleEndian.PutUint16(buf[20:], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:], rate)
	binary.LittleEndian.PutUint32(buf[28:], rate*2)
	binary.LittleEndian.PutUint16(buf[32:], 2)
	binary.LittleEndian.PutUint16(buf[34:], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:], uint32(len(data)))
	return buf
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
