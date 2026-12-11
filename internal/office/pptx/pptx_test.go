package pptx

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteAll11ArchetypesAndLinter(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "arch.png")
	im := image.NewRGBA(image.Rect(0, 0, 320, 180))
	im.Set(0, 0, color.RGBA{R: 15, G: 41, B: 74, A: 255})
	var imgBuf bytes.Buffer
	if err := png.Encode(&imgBuf, im); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, imgBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "高管汇报.pptx")
	deck := DeckSpec{
		Theme:  "executive_navy",
		Title:  "2026 Q4 业务与技术汇报",
		Author: "架构组",
		Date:   "2026-12-11",
		Slides: []SlideSpec{
			{Layout: "cover", Title: "2026 Q4 业务与技术汇报", Subtitle: "稳态交付与 Win7 兼容性专项"},
			{Layout: "section", SectionNum: "01", Title: "核心经营指标", Subtitle: "整体达成率 112%"},
			{
				Layout:   "kpi_cards",
				Title:    "四大核心指标全面超预期",
				Subtitle: "营收与交付效率双双创年度新高",
				Cards: []KPICardSpec{
					{Label: "年度营收", Value: "¥3,280万", Delta: "+18.4% YoY", Trend: "up", Caption: "超出年度预算目标"},
					{Label: "交付准时率", Value: "98.6%", Delta: "+3.1 pts", Trend: "up", Caption: "连续三个季度提升"},
					{Label: "平均响应耗时", Value: "42ms", Delta: "-65%", Trend: "up", Caption: "纯 Go 引擎上线后"},
					{Label: "故障率", Value: "0.08%", Delta: "+0.01%", Trend: "down", Caption: "需持续关注边缘场景"},
				},
				Notes: "强调纯 Go 引擎带来的耗时下降。",
			},
			{
				Layout:   "two_column",
				Title:    "现状痛点与改造方案对比",
				Subtitle: "通过双引擎架构兼顾速度与高保真",
				Left:     &ColumnSpec{Heading: "改造前痛点", Bullets: []string{"纯文本输出无样式", "COM 逐行写入易超时"}},
				Right:    &ColumnSpec{Heading: "改造后收益", Bullets: []string{"纯 Go 50ms 级生成", "支持公式与原生图表"}},
			},
			{
				Layout:   "table",
				Title:    "各产品线交付明细",
				Subtitle: "华东与华南区贡献主要增量",
				Table: &TableSpec{
					Headers:      []string{"区域", "目标", "实际", "达成率"},
					Rows:         [][]string{{"华东", "1000", "1180", "118%"}, {"华南", "800", "860", "107.5%"}},
					HighlightCol: 4,
				},
			},
			{
				Layout:   "chart",
				Title:    "季度营收增长趋势",
				Subtitle: "Q3 至 Q4 增速显著加快",
				Chart: &ChartSpec{
					Type:           "col",
					Title:          "季度对比",
					Categories:     []string{"Q1", "Q2", "Q3", "Q4"},
					Series:         []ChartSeries{{Name: "2026", Values: []float64{620, 740, 890, 1030}}},
					InsightHeading: "关键洞察",
					Insights:       []string{"Q4 环比增长 15.7%", "大客户续约率达 95%"},
				},
			},
			{
				Layout: "timeline",
				Title:  "四阶段实施路线图",
				Steps: []StepSpec{
					{Label: "P1", Title: "Excel 引擎", Desc: "公式与原生图表"},
					{Label: "P2", Title: "Word 引擎", Desc: "封面目录与公文"},
					{Label: "P3", Title: "PPT 引擎", Desc: "11 种咨询版式"},
					{Label: "P4", Title: "Visio 引擎", Desc: "正交布线与 SVG"},
				},
			},
			{
				Layout: "matrix",
				Title:  "能力矩阵评估",
				Cells: []MatrixCellSpec{
					{Title: "高性能", Badge: "Core", Body: "32 位低内存安全运行"},
					{Title: "离线可用", Badge: "Core", Body: "无 Office 裸机零依赖"},
					{Title: "高颜值", Badge: "UX", Body: "5 套主题统一视觉"},
					{Title: "可自检", Badge: "QA", Body: "OOXML 校验 + 视觉抽检"},
				},
			},
			{
				Layout:       "image_text",
				Title:        "系统架构示意图",
				ImagePath:    imgPath,
				ImageCaption: "图 1：双引擎架构",
				Bullets:      []string{"纯 Go 负责结构生成", "COM 负责轻量导出"},
			},
			{
				Layout:  "bullets",
				Title:   "过密文本触发自动预警测试",
				Bullets: []string{strings.Repeat("这是一段非常长的汇报要点用于测试字数密度与溢出预警机制是否生效。", 10)},
			},
			{Layout: "closing", Title: "感谢聆听", Subtitle: "欢迎提问与交流", Bullets: []string{"WIN7Harness 团队"}},
		},
	}

	res, err := WriteDeck(out, deck)
	if err != nil {
		t.Fatalf("WriteDeck failed: %v", err)
	}
	if !res.Lint.Valid {
		t.Fatalf("Lint errors: %v", res.Lint.Errors)
	}
	if res.Slides != 11 || res.Charts != 1 || res.Images != 1 {
		t.Fatalf("unexpected stats: %+v", res)
	}
	if len(res.Lint.Warnings) == 0 {
		t.Fatalf("expected density warning on overcrowded slide 10")
	}
	for _, w := range res.Lint.Warnings {
		if strings.Contains(w, "超出画布边界") || strings.Contains(w, "重叠率") {
			t.Fatalf("unexpected geometric layout warning in standard 11 archetypes: %s", w)
		}
	}

	// Verify title does NOT have bullet char and has buNone
	slide3 := readZipText(t, out, "ppt/slides/slide3.xml")
	if !strings.Contains(slide3, `<a:buNone/>`) {
		t.Fatalf("expected <a:buNone/> on slide3 title/labels")
	}

	// Test template filling
	tplOut := filepath.Join(dir, "模板填充.pptx")
	tres, err := FillTemplate(out, tplOut, map[string]string{"2026 Q4": "2027 Q1"})
	if err != nil || !tres.Lint.Valid || tres.Replacements == 0 {
		t.Fatalf("FillTemplate failed: err=%v res=%+v", err, tres)
	}
}

func readZipText(t *testing.T, zipPath, name string) string {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == name {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			return string(b)
		}
	}
	t.Fatalf("%s not found", name)
	return ""
}
