package pptx

import "strings"

type themePalette struct {
	Name       string
	CanvasBg   string
	CoverBg    string
	CoverText  string
	Primary    string
	Accent     string
	Accent2    string
	CardBg     string
	CardBorder string
	TitleText  string
	BodyText   string
	MutedText  string
	TableHead  string
	TableZebra string
	GoodColor  string
	BadColor   string
}

var pptThemes = map[string]themePalette{
	"executive_navy": {
		Name:       "executive_navy",
		CanvasBg:   "FFFFFF",
		CoverBg:    "0F294A",
		CoverText:  "FFFFFF",
		Primary:    "0F294A",
		Accent:     "2563EB",
		Accent2:    "D97706",
		CardBg:     "F8FAFC",
		CardBorder: "CBD5E1",
		TitleText:  "0F172A",
		BodyText:   "1E293B",
		MutedText:  "64748B",
		TableHead:  "0F294A",
		TableZebra: "F1F5F9",
		GoodColor:  "16A34A",
		BadColor:   "DC2626",
	},
	"consulting_slate": {
		Name:       "consulting_slate",
		CanvasBg:   "FFFFFF",
		CoverBg:    "111827",
		CoverText:  "FFFFFF",
		Primary:    "111827",
		Accent:     "1D4ED8",
		Accent2:    "0D9488",
		CardBg:     "F9FAFB",
		CardBorder: "E5E7EB",
		TitleText:  "111827",
		BodyText:   "374151",
		MutedText:  "6B7280",
		TableHead:  "1F2937",
		TableZebra: "F3F4F6",
		GoodColor:  "059669",
		BadColor:   "DC2626",
	},
	"tech_dark": {
		Name:       "tech_dark",
		CanvasBg:   "0F172A",
		CoverBg:    "020617",
		CoverText:  "F8FAFC",
		Primary:    "38BDF8",
		Accent:     "38BDF8",
		Accent2:    "818CF8",
		CardBg:     "1E293B",
		CardBorder: "334155",
		TitleText:  "F8FAFC",
		BodyText:   "E2E8F0",
		MutedText:  "94A3B8",
		TableHead:  "1E293B",
		TableZebra: "172033",
		GoodColor:  "4ADE80",
		BadColor:   "F87171",
	},
	"editorial_warm": {
		Name:       "editorial_warm",
		CanvasBg:   "FAF7F2",
		CoverBg:    "1E3A2F",
		CoverText:  "FAF7F2",
		Primary:    "1E3A2F",
		Accent:     "C2410C",
		Accent2:    "B45309",
		CardBg:     "FFFFFF",
		CardBorder: "E7E0D6",
		TitleText:  "1C1917",
		BodyText:   "44403C",
		MutedText:  "78716C",
		TableHead:  "1E3A2F",
		TableZebra: "F5F0E6",
		GoodColor:  "15803D",
		BadColor:   "B91C1C",
	},
	"gov_formal": {
		Name:       "gov_formal",
		CanvasBg:   "FFFFFF",
		CoverBg:    "991B1B",
		CoverText:  "FFFFFF",
		Primary:    "991B1B",
		Accent:     "B91C1C",
		Accent2:    "B45309",
		CardBg:     "FEF2F2",
		CardBorder: "FECACA",
		TitleText:  "111827",
		BodyText:   "1F2937",
		MutedText:  "6B7280",
		TableHead:  "991B1B",
		TableZebra: "FFF5F5",
		GoodColor:  "15803D",
		BadColor:   "B91C1C",
	},
}

func resolveTheme(name string) themePalette {
	if t, ok := pptThemes[strings.ToLower(strings.TrimSpace(name))]; ok {
		return t
	}
	return pptThemes["executive_navy"]
}
