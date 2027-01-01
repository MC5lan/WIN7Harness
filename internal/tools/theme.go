package tools

import (
	"fmt"
	"path/filepath"
	"strings"

	"win7harness/internal/core"
)

func init() {
	register(Tool{
		Name: "theme_list",
		Desc: "列出 WIN7Harness 内置主题（light/dark/hc）、当前激活主题及 <DataDir>/themes/ 中已保存的声明式 JSON 自定义主题。",
		Schema: `{
  "type":"object",
  "properties":{}
}`,
		Run: runThemeList,
	})
	register(Tool{
		Name: "theme_save",
		Desc: "校验并保存一个声明式 JSON 界面主题到 <DataDir>/themes/<id>.json（纯 CSS 令牌配色，无壁纸/动画，兼容 Win7 与 WebView2 109）。" +
			"保存后不会强制切换当前主题，需提示用户在「设置 → 外观与交互」或 /theme 中点击应用。",
		Schema: `{
  "type":"object",
  "properties":{
    "id":{"type":"string","description":"主题唯一 ID，小写字母/数字/-/_，如 forest-term（不能为 light/dark/hc/custom/default）"},
    "name":{"type":"string","description":"显示名称，如 复古护眼绿"},
    "description":{"type":"string","description":"简短风格描述"},
    "base":{"type":"string","enum":["light","dark","hc"],"description":"基座主题；省略时根据 bg 明度自动推导"},
    "bg":{"type":"string","description":"页面背景色 #RRGGBB"},
    "panel":{"type":"string","description":"面板/抬升表面色 #RRGGBB"},
    "accent":{"type":"string","description":"强调色 #RRGGBB"},
    "tokens":{"type":"object","description":"可选：白名单 CSS 颜色变量覆写（如 --border-subtle、--status-ok、--tok-kw 等），值为 #RGB/#RRGGBB/#RRGGBBAA","additionalProperties":{"type":"string"}}
  },
  "required":["id","name","bg","panel","accent"]
}`,
		Run: runThemeSave,
	})
	register(Tool{
		Name: "theme_delete",
		Desc: "删除 <DataDir>/themes/ 中已保存的自定义 JSON 主题。",
		Schema: `{
  "type":"object",
  "properties":{
    "id":{"type":"string","description":"要删除的主题 ID"}
  },
  "required":["id"]
}`,
		Run: runThemeDelete,
	})
}

func runThemeList(_ *Context, _ map[string]interface{}) (Result, error) {
	active := "light"
	if cfg := core.Get(); cfg != nil && strings.TrimSpace(cfg.Theme) != "" {
		active = cfg.Theme
	}
	list, err := core.ListUIThemes()
	if err != nil {
		return Result{}, fmt.Errorf("读取主题目录失败：%w", err)
	}
	var b strings.Builder
	b.WriteString("内置主题：light（浅色）、dark（深色）、hc（高对比）\n")
	b.WriteString("当前主题：" + active + "\n")
	b.WriteString("主题目录：" + core.ThemesDir() + "\n")
	if len(list) == 0 {
		b.WriteString("已保存自定义主题：（暂无）")
	} else {
		fmt.Fprintf(&b, "已保存自定义主题（%d 个）：\n", len(list))
		for _, th := range list {
			fmt.Fprintf(&b, "- %s（%s，base=%s，bg=%s panel=%s accent=%s）",
				th.ID, th.Name, th.Base, th.Seeds.Bg, th.Seeds.Panel, th.Seeds.Accent)
			if th.Description != "" {
				b.WriteString(" · " + th.Description)
			}
			b.WriteByte('\n')
		}
	}
	return Result{Output: strings.TrimSpace(b.String()), Display: true, Title: "主题列表"}, nil
}

func runThemeSave(_ *Context, args map[string]interface{}) (Result, error) {
	th := core.UITheme{
		ID:          Get(args, "id"),
		Name:        Get(args, "name"),
		Description: Get(args, "description"),
		Base:        Get(args, "base"),
		Seeds: core.UIThemeSeeds{
			Bg:     Get(args, "bg"),
			Panel:  Get(args, "panel"),
			Accent: Get(args, "accent"),
		},
	}
	if rawTok, ok := args["tokens"]; ok && rawTok != nil {
		m, ok := rawTok.(map[string]interface{})
		if !ok {
			return Result{}, fmt.Errorf("tokens 必须是对象（CSS 变量名 → 颜色值）")
		}
		toks := make(map[string]string, len(m))
		for k, v := range m {
			sv, ok := v.(string)
			if !ok {
				return Result{}, fmt.Errorf("tokens[%s] 必须是字符串色值", k)
			}
			toks[k] = sv
		}
		th.Tokens = toks
	}
	saved, err := core.SaveUITheme(th)
	if err != nil {
		return Result{}, err
	}
	path := filepath.Join(core.ThemesDir(), saved.ID+".json")
	out := fmt.Sprintf("已保存主题「%s」（id=%s，base=%s，bg=%s panel=%s accent=%s）。\n文件：%s\n提示：请前往「设置 → 外观与交互」（或输入 /theme）点击「应用」启用该主题。",
		saved.Name, saved.ID, saved.Base, saved.Seeds.Bg, saved.Seeds.Panel, saved.Seeds.Accent, path)
	return Result{Output: out, Display: true, Title: "保存主题"}, nil
}

func runThemeDelete(_ *Context, args map[string]interface{}) (Result, error) {
	id := strings.TrimSpace(Get(args, "id"))
	if id == "" {
		return Result{}, fmt.Errorf("id 不能为空")
	}
	if err := core.DeleteUITheme(id); err != nil {
		return Result{}, err
	}
	return Result{Output: fmt.Sprintf("已删除自定义主题：%s", core.NormalizeThemeID(id)), Display: true, Title: "删除主题"}, nil
}
