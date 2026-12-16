package xlsx

import (
	"strings"

	"github.com/xuri/excelize/v2"
)

type themePalette struct {
	Name         string
	BannerFill   string
	BannerFont   string
	SubtitleFont string
	HeaderFill   string
	HeaderFont   string
	ZebraFill    string
	SummaryFill  string
	BorderColor  string
	AccentColor  string
}

var themes = map[string]themePalette{
	"corporate_blue": {
		Name:         "corporate_blue",
		BannerFill:   "0F294A",
		BannerFont:   "FFFFFF",
		SubtitleFont: "475569",
		HeaderFill:   "1E3A5F",
		HeaderFont:   "FFFFFF",
		ZebraFill:    "F8FAFC",
		SummaryFill:  "EFF6FF",
		BorderColor:  "CBD5E1",
		AccentColor:  "2563EB",
	},
	"finance_green": {
		Name:         "finance_green",
		BannerFill:   "14532D",
		BannerFont:   "FFFFFF",
		SubtitleFont: "475569",
		HeaderFill:   "166534",
		HeaderFont:   "FFFFFF",
		ZebraFill:    "F0FDF4",
		SummaryFill:  "DCFCE7",
		BorderColor:  "BBF7D0",
		AccentColor:  "16A34A",
	},
	"slate_minimal": {
		Name:         "slate_minimal",
		BannerFill:   "1E293B",
		BannerFont:   "FFFFFF",
		SubtitleFont: "64748B",
		HeaderFill:   "334155",
		HeaderFont:   "FFFFFF",
		ZebraFill:    "F8FAFC",
		SummaryFill:  "F1F5F9",
		BorderColor:  "CBD5E1",
		AccentColor:  "0F172A",
	},
}

func resolveTheme(name string) themePalette {
	if p, ok := themes[strings.ToLower(strings.TrimSpace(name))]; ok {
		return p
	}
	return themes["corporate_blue"]
}

func resolveCustomNumFmt(fmtSpec string) string {
	switch strings.ToLower(strings.TrimSpace(fmtSpec)) {
	case "", "auto", "general", "text":
		return ""
	case "integer", "int":
		return "#,##0"
	case "decimal", "float", "number":
		return "#,##0.00"
	case "currency_cny", "cny", "rmb":
		return `¥#,##0.00`
	case "currency_usd", "usd":
		return `$#,##0.00`
	case "percent", "pct":
		return "0.0%"
	case "date":
		return "yyyy-mm-dd"
	case "datetime":
		return "yyyy-mm-dd hh:mm"
	default:
		return fmtSpec
	}
}

type styleCache struct {
	f          *excelize.File
	pal        themePalette
	banner     int
	subtitle   int
	header     int
	dataCache  map[string]int
	sumCache   map[string]int
	badgeCache map[string]int
}

func newStyleCache(f *excelize.File, pal themePalette) (*styleCache, error) {
	sc := &styleCache{
		f:          f,
		pal:        pal,
		dataCache:  map[string]int{},
		sumCache:   map[string]int{},
		badgeCache: map[string]int{},
	}
	var err error
	sc.banner, err = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Microsoft YaHei", Size: 14, Bold: true, Color: pal.BannerFont},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{pal.BannerFill}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center", Indent: 1},
	})
	if err != nil {
		return nil, err
	}
	sc.subtitle, err = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Microsoft YaHei", Size: 9.5, Italic: true, Color: pal.SubtitleFont},
		Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center", Indent: 1},
	})
	if err != nil {
		return nil, err
	}
	sc.header, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Family: "Microsoft YaHei", Size: 10.5, Bold: true, Color: pal.HeaderFont},
		Fill: excelize.Fill{Type: "pattern", Color: []string{pal.HeaderFill}, Pattern: 1},
		Border: []excelize.Border{
			{Type: "top", Color: pal.HeaderFill, Style: 1},
			{Type: "bottom", Color: pal.HeaderFill, Style: 2},
			{Type: "left", Color: pal.BorderColor, Style: 1},
			{Type: "right", Color: pal.BorderColor, Style: 1},
		},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return nil, err
	}
	return sc, nil
}

func (sc *styleCache) dataStyle(zebra bool, align, fmtSpec string, bold bool, fillHex, fontHex string) (int, error) {
	key := strings.Join([]string{
		map[bool]string{true: "Z", false: "N"}[zebra],
		align, fmtSpec,
		map[bool]string{true: "B", false: "R"}[bold],
		fillHex, fontHex,
	}, "|")
	if id, ok := sc.dataCache[key]; ok {
		return id, nil
	}
	st := &excelize.Style{
		Font: &excelize.Font{Family: "Microsoft YaHei", Size: 10, Bold: bold, Color: "1F2937"},
		Border: []excelize.Border{
			{Type: "top", Color: sc.pal.BorderColor, Style: 1},
			{Type: "bottom", Color: sc.pal.BorderColor, Style: 1},
			{Type: "left", Color: sc.pal.BorderColor, Style: 1},
			{Type: "right", Color: sc.pal.BorderColor, Style: 1},
		},
		Alignment: &excelize.Alignment{Horizontal: align, Vertical: "center", WrapText: true},
	}
	if fontHex != "" {
		st.Font.Color = fontHex
	}
	if fillHex != "" {
		st.Fill = excelize.Fill{Type: "pattern", Color: []string{fillHex}, Pattern: 1}
	} else if zebra {
		st.Fill = excelize.Fill{Type: "pattern", Color: []string{sc.pal.ZebraFill}, Pattern: 1}
	}
	if nf := resolveCustomNumFmt(fmtSpec); nf != "" {
		st.CustomNumFmt = &nf
	}
	id, err := sc.f.NewStyle(st)
	if err != nil {
		return 0, err
	}
	sc.dataCache[key] = id
	return id, nil
}

func (sc *styleCache) summaryStyle(align, fmtSpec string) (int, error) {
	key := align + "|" + fmtSpec
	if id, ok := sc.sumCache[key]; ok {
		return id, nil
	}
	st := &excelize.Style{
		Font: &excelize.Font{Family: "Microsoft YaHei", Size: 10.5, Bold: true, Color: "0F172A"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{sc.pal.SummaryFill}, Pattern: 1},
		Border: []excelize.Border{
			{Type: "top", Color: sc.pal.HeaderFill, Style: 1},
			{Type: "bottom", Color: sc.pal.HeaderFill, Style: 6}, // double bottom border
			{Type: "left", Color: sc.pal.BorderColor, Style: 1},
			{Type: "right", Color: sc.pal.BorderColor, Style: 1},
		},
		Alignment: &excelize.Alignment{Horizontal: align, Vertical: "center"},
	}
	if nf := resolveCustomNumFmt(fmtSpec); nf != "" {
		st.CustomNumFmt = &nf
	}
	id, err := sc.f.NewStyle(st)
	if err != nil {
		return 0, err
	}
	sc.sumCache[key] = id
	return id, nil
}

func (sc *styleCache) badgeColors(styleName string) (fill, font string) {
	switch strings.ToLower(strings.TrimSpace(styleName)) {
	case "good", "ok", "pass":
		return "DCFCE7", "166534"
	case "warn", "warning":
		return "FEF3C7", "92400E"
	case "bad", "err", "fail", "danger":
		return "FEE2E2", "991B1B"
	case "accent", "highlight":
		return "DBEAFE", "1E40AF"
	case "muted":
		return "F1F5F9", "64748B"
	default:
		return "", ""
	}
}
