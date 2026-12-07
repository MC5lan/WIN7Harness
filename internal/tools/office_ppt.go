package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"win7harness/internal/coreutil"
)

func init() {
	register(Tool{
		Name: "ppt_deck",
		Desc: "读写 Microsoft PowerPoint 演示文稿（.pptx）。纯 Go 直读，创建标题+要点版式不依赖本机 PowerPoint；复杂母版/动画请用 PowerPoint。",
		Schema: `{
  "type":"object",
  "properties":{
    "action":{"type":"string","enum":["create","read"],"description":"create 生成/覆盖演示文稿，read 提取文字"},
    "path":{"type":"string","description":"文件路径（create 时可作 output_path 的别名）"},
    "output_path":{"type":"string","description":"输出 .pptx 路径"},
    "title":{"type":"string","description":"演示文稿标题（可选）"},
    "slides":{"type":"array","description":"幻灯片数组：{title, bullets}","items":{"type":"object"}}
  },
  "required":["action"]
}`,
		Run: runPPTDeck,
	})
}

func runPPTDeck(ctx *Context, args map[string]interface{}) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(Get(args, "action")))
	switch action {
	case "read":
		p, err := prepareOfficeReadPath(ctx, firstNonBlank(Get(args, "path"), Get(args, "output_path")), "读取 PowerPoint 演示文稿")
		if err != nil {
			return Result{}, err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return Result{}, err
		}
		txt, err := coreutil.ExtractPPTXText(raw)
		if err != nil {
			return Result{}, err
		}
		return Result{Output: txt, Display: true, Title: "读取 PowerPoint：" + filepath.Base(p)}, nil

	case "create":
		rawOut := firstNonBlank(Get(args, "output_path"), Get(args, "path"))
		outPath, err := prepareOfficeWritePath(ctx, rawOut, ".pptx", "生成 PowerPoint 演示文稿")
		if err != nil {
			return Result{}, err
		}
		slides := collectPPTXSlides(args["slides"])
		if len(slides) == 0 {
			title := strings.TrimSpace(Get(args, "title"))
			if title == "" {
				return Result{}, fmt.Errorf("create 动作需要提供 slides 或 title")
			}
			slides = []coreutil.PPTXSlide{{Title: title}}
		}
		if err := coreutil.WritePPTX(outPath, strings.TrimSpace(Get(args, "title")), slides); err != nil {
			return Result{}, err
		}
		return Result{
			Output:  fmt.Sprintf("已生成 PowerPoint：%s\n共 %d 页", outPath, len(slides)),
			Display: true,
			Title:   "已生成 PowerPoint：" + filepath.Base(outPath),
		}, nil
	default:
		return Result{}, fmt.Errorf("不支持的 ppt_deck action=%q（支持 create/read）", action)
	}
}

func collectPPTXSlides(raw interface{}) []coreutil.PPTXSlide {
	arr, ok := raw.([]interface{})
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]coreutil.PPTXSlide, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		var bullets []string
		if rawBullets, ok := m["bullets"].([]interface{}); ok {
			for _, b := range rawBullets {
				bullets = append(bullets, fmt.Sprint(b))
			}
		}
		out = append(out, coreutil.PPTXSlide{
			Title:   strings.TrimSpace(fmt.Sprint(m["title"])),
			Bullets: bullets,
		})
	}
	return out
}
