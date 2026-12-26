//go:build windows

package webchat

import "win7harness/internal/core"

func (b *Backend) themeList() map[string]interface{} {
	list, _ := core.ListUIThemes()
	if list == nil {
		list = []core.UITheme{}
	}
	active := "light"
	if b.cfg != nil && b.cfg.Theme != "" {
		active = b.cfg.Theme
	}
	return map[string]interface{}{
		"themes": list,
		"active": active,
		"dir":    core.ThemesDir(),
	}
}

func (b *Backend) themeSave(th core.UITheme) (map[string]interface{}, error) {
	saved, err := core.SaveUITheme(th)
	if err != nil {
		return nil, err
	}
	out := b.themeList()
	out["theme"] = saved
	return out, nil
}

func (b *Backend) themeDelete(id string) (map[string]interface{}, error) {
	norm := core.NormalizeThemeID(id)
	if err := core.DeleteUITheme(id); err != nil {
		return nil, err
	}
	if b.cfg != nil && b.cfg.Theme == "custom:"+norm {
		b.cfg.Theme = "light"
		_ = b.cfg.Save()
		core.PublishConfig(b.cfg)
	}
	out := b.themeList()
	out["ok"] = true
	return out, nil
}
