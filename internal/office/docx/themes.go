package docx

import "strings"

type themeConfig struct {
	Name          string
	BodyFont      string
	HeadingFont   string
	CodeFont      string
	BodySizeHalf  int // half-points: 21 = 10.5pt, 32 = 16pt
	LineSpacing   int // 240 = 1.0x, 280 = ~1.17x; or exact twips when ExactLine=true
	ExactLine     bool
	PrimaryColor  string
	AccentColor   string
	MutedColor    string
	TableHeadFill string
	TableZebra    string
	TableBorder   string
	CodeBg        string
	CalloutBg     string
	MarginTop     int // twips (1440 = 1 inch, 56.7 = 1mm)
	MarginBottom  int
	MarginLeft    int
	MarginRight   int
	H1Bar         bool
	GovRedLine    bool
}

var docxThemes = map[string]themeConfig{
	"business_blue": {
		Name:          "business_blue",
		BodyFont:      "Microsoft YaHei",
		HeadingFont:   "Microsoft YaHei",
		CodeFont:      "Consolas",
		BodySizeHalf:  21, // 10.5pt
		LineSpacing:   300,
		PrimaryColor:  "1B365D",
		AccentColor:   "2B6CB0",
		MutedColor:    "64748B",
		TableHeadFill: "1B365D",
		TableZebra:    "F8FAFC",
		TableBorder:   "CBD5E1",
		CodeBg:        "F1F5F9",
		CalloutBg:     "EFF6FF",
		MarginTop:     1440,
		MarginBottom:  1440,
		MarginLeft:    1440,
		MarginRight:   1440,
		H1Bar:         true,
	},
	"gov_gb9704": {
		Name:          "gov_gb9704",
		BodyFont:      "FangSong_GB2312",
		HeadingFont:   "SimHei",
		CodeFont:      "Consolas",
		BodySizeHalf:  32,  // 三号 16pt
		LineSpacing:   560, // 28pt 固定行距 (28 * 20 = 560 twips)
		ExactLine:     true,
		PrimaryColor:  "C00000",
		AccentColor:   "C00000",
		MutedColor:    "4B5563",
		TableHeadFill: "991B1B",
		TableZebra:    "FEF2F2",
		TableBorder:   "9CA3AF",
		CodeBg:        "F3F4F6",
		CalloutBg:     "FEF2F2",
		MarginTop:     2098, // 37mm
		MarginBottom:  1984, // 35mm
		MarginLeft:    1588, // 28mm
		MarginRight:   1474, // 26mm
		GovRedLine:    true,
	},
	"tech_spec": {
		Name:          "tech_spec",
		BodyFont:      "Microsoft YaHei",
		HeadingFont:   "Microsoft YaHei",
		CodeFont:      "Consolas",
		BodySizeHalf:  21,
		LineSpacing:   288,
		PrimaryColor:  "0F172A",
		AccentColor:   "0284C7",
		MutedColor:    "64748B",
		TableHeadFill: "0F172A",
		TableZebra:    "F8FAFC",
		TableBorder:   "CBD5E1",
		CodeBg:        "F1F5F9",
		CalloutBg:     "F0F9FF",
		MarginTop:     1300,
		MarginBottom:  1300,
		MarginLeft:    1300,
		MarginRight:   1300,
		H1Bar:         true,
	},
	"executive_clean": {
		Name:          "executive_clean",
		BodyFont:      "Microsoft YaHei",
		HeadingFont:   "Microsoft YaHei",
		CodeFont:      "Consolas",
		BodySizeHalf:  22, // 11pt
		LineSpacing:   312,
		PrimaryColor:  "1E293B",
		AccentColor:   "0D9488",
		MutedColor:    "64748B",
		TableHeadFill: "1E293B",
		TableZebra:    "F8FAFC",
		TableBorder:   "E2E8F0",
		CodeBg:        "F8FAFC",
		CalloutBg:     "F0FDFA",
		MarginTop:     1440,
		MarginBottom:  1440,
		MarginLeft:    1500,
		MarginRight:   1500,
	},
}

func resolveTheme(name string) themeConfig {
	if t, ok := docxThemes[strings.ToLower(strings.TrimSpace(name))]; ok {
		return t
	}
	return docxThemes["business_blue"]
}
