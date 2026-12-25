//go:build windows

package webchat

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"win7harness/internal/core"
)

// Only presentation preferences are accepted, never paths, secrets or security settings.
var uiPrefsMu sync.Mutex

const maxUIPrefs = 1 << 20

func validUIPrefKey(k string) bool {
	switch k {
	case "win7h.steer.mode", "win7h.hero.act.collapsed", "win7h.side.collapsed", "win7h.drawer.collapsed", "win7h.rail.expanded", "win7h.default.group", "win7h.usage.currency", "win7h.side.collapsedgroups", "win7h.notice.seen", "win7h.theme.custom", "win7h.accent":
		return true
	}
	return strings.HasPrefix(k, "w7h.tools.") && len(k) > len("w7h.tools.") && len(k) <= 180
}
func readUIPrefs() (map[string]string, error) {
	m := map[string]string{}
	f, err := os.Open(filepath.Join(core.LocalDataDir(), "web-ui-prefs.json"))
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxUIPrefs+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUIPrefs {
		return nil, errors.New("界面偏好数据过大")
	}
	if err = json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]string{}
	}
	for k, v := range m {
		if !validUIPrefKey(k) || len(v) > 64<<10 {
			delete(m, k)
		}
	}
	return m, nil
}
func initialUIPrefsJSON() string {
	uiPrefsMu.Lock()
	defer uiPrefsMu.Unlock()
	m, err := readUIPrefs()
	if err != nil {
		core.Logf("读取界面偏好失败：%v", err)
		return "{}"
	}
	// Keep JSON's default HTML escaping when embedding in the nonce script.
	body, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(body)
}

// deleteUIPref 删除一项界面偏好；不存在时也安全，绝不阻断调用方主流程。
func deleteUIPref(k string) {
	if !validUIPrefKey(k) {
		return
	}
	_ = saveUIPref(k, "")
}

func saveUIPref(k, v string) error {
	if !validUIPrefKey(k) || len(v) > 64<<10 {
		return errors.New("无效的界面偏好")
	}
	uiPrefsMu.Lock()
	defer uiPrefsMu.Unlock()
	m, err := readUIPrefs()
	if err != nil {
		return err
	}
	if v == "" {
		delete(m, k)
	} else {
		m[k] = v
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(data) > maxUIPrefs {
		return errors.New("界面偏好数据过大")
	}
	dir := core.LocalDataDir()
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return core.WriteFileAtomic(filepath.Join(dir, "web-ui-prefs.json"), data, 0600)
}
