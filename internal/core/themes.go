package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxThemeFileBytes = 32 * 1024
	maxUserThemes     = 64
	maxThemeIDLen     = 48
	maxThemeNameRunes = 48
	maxThemeDescRunes = 120
)

// UIThemeSeeds defines the three core seed colors used to derive the full CSS palette.
type UIThemeSeeds struct {
	Bg     string `json:"bg"`
	Panel  string `json:"panel"`
	Accent string `json:"accent"`
}

// UITheme represents a declarative JSON UI theme stored under <DataDir>/themes/.
type UITheme struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Base        string            `json:"base"` // light | dark | hc
	Seeds       UIThemeSeeds      `json:"seeds"`
	Tokens      map[string]string `json:"tokens,omitempty"`
	UpdatedAt   string            `json:"updated_at,omitempty"`
	Source      string            `json:"source,omitempty"`
}

var (
	themeIDPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	themeIDNonSafe      = regexp.MustCompile(`[^a-z0-9_-]+`)
	themeHex6Pattern    = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	themeHexAnyPattern  = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	reservedThemeIDsMap = map[string]bool{
		"light":         true,
		"dark":          true,
		"hc":            true,
		"high-contrast": true,
		"highcontrast":  true,
		"contrast":      true,
		"custom":        true,
		"default":       true,
	}
	allowedThemeTokens = map[string]bool{
		"--surface-page":    true,
		"--surface-raised":  true,
		"--surface-sunken":  true,
		"--surface-overlay": true,
		"--border-subtle":   true,
		"--border-strong":   true,
		"--text-primary":    true,
		"--text-secondary":  true,
		"--text-tertiary":   true,
		"--text-on-accent":  true,
		"--accent":          true,
		"--accent-hover":    true,
		"--accent-soft":     true,
		"--accent-border":   true,
		"--status-ok":       true,
		"--status-ok-soft":  true,
		"--status-bad":      true,
		"--status-bad-soft": true,
		"--status-warn":     true,
		"--status-warn-soft": true,
		"--tok-kw":          true,
		"--tok-str":         true,
		"--tok-num":         true,
		"--tok-tag":         true,
		"--tok-attr":        true,
	}

	themesCacheMu      sync.Mutex
	themesCacheDir     string
	themesCacheModTime time.Time
	themesCacheExists  bool
	themesCacheRev     uint64
	themesCacheLoaded  uint64
	themesCacheList    []UITheme
)

// ThemesDir returns the directory storing user/AI-generated UI theme JSON files.
func ThemesDir() string { return filepath.Join(DataDir(), "themes") }

// IsAllowedThemeToken reports whether name is a whitelisted CSS color token.
func IsAllowedThemeToken(name string) bool {
	return allowedThemeTokens[strings.TrimSpace(name)]
}

// AllowedThemeTokens returns a sorted list of allowed CSS color token names.
func AllowedThemeTokens() []string {
	out := make([]string, 0, len(allowedThemeTokens))
	for k := range allowedThemeTokens {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// NormalizeThemeID converts raw text into a lowercase filesystem-safe theme ID.
func NormalizeThemeID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	s = themeIDNonSafe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if len(s) > maxThemeIDLen {
		s = strings.TrimRight(s[:maxThemeIDLen], "-_")
	}
	return s
}

// IsValidThemeID reports whether id is a valid non-reserved custom theme ID.
func IsValidThemeID(id string) bool {
	if !themeIDPattern.MatchString(id) {
		return false
	}
	return !reservedThemeIDsMap[id]
}

// NormalizeThemeRef normalizes a config theme value ("light", "dark", "hc", or "custom:<id>").
func NormalizeThemeRef(raw string) string {
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	switch low {
	case "light":
		return "light"
	case "hc", "high-contrast", "highcontrast", "contrast":
		return "hc"
	case "dark":
		return "dark"
	}
	if strings.HasPrefix(low, "custom:") {
		id := strings.TrimSpace(low[len("custom:"):])
		if IsValidThemeID(id) {
			return "custom:" + id
		}
	}
	return "dark"
}

func themeRelLum(hex6 string) float64 {
	if !themeHex6Pattern.MatchString(hex6) {
		return 1
	}
	var rgb [3]float64
	for i := 0; i < 3; i++ {
		var v int
		fmt.Sscanf(hex6[1+i*2:3+i*2], "%x", &v)
		c := float64(v) / 255.0
		if c <= 0.04045 {
			rgb[i] = c / 12.92
		} else {
			rgb[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*rgb[0] + 0.7152*rgb[1] + 0.0722*rgb[2]
}

func clipThemeRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func normalizeThemeBase(base, bg string) string {
	switch strings.ToLower(strings.TrimSpace(base)) {
	case "light":
		return "light"
	case "dark":
		return "dark"
	case "hc", "high-contrast", "highcontrast", "contrast":
		return "hc"
	}
	if themeRelLum(bg) < 0.5 {
		return "dark"
	}
	return "light"
}

// ValidateUITheme validates and normalizes a theme strictly (for saving).
func ValidateUITheme(th *UITheme) error {
	if th == nil {
		return errors.New("主题不能为空")
	}
	id := NormalizeThemeID(th.ID)
	if !IsValidThemeID(id) {
		return fmt.Errorf("主题 ID 无效或为保留名：%q（仅允许小写字母、数字、- 和 _，且不能为 light/dark/hc/custom/default）", th.ID)
	}
	th.ID = id
	th.Name = clipThemeRunes(strings.TrimSpace(th.Name), maxThemeNameRunes)
	if th.Name == "" {
		th.Name = th.ID
	}
	th.Description = clipThemeRunes(strings.TrimSpace(th.Description), maxThemeDescRunes)

	bg := strings.ToUpper(strings.TrimSpace(th.Seeds.Bg))
	panel := strings.ToUpper(strings.TrimSpace(th.Seeds.Panel))
	accent := strings.ToUpper(strings.TrimSpace(th.Seeds.Accent))
	if !themeHex6Pattern.MatchString(bg) {
		return fmt.Errorf("背景色 bg 必须是 #RRGGBB 格式：%q", th.Seeds.Bg)
	}
	if !themeHex6Pattern.MatchString(panel) {
		return fmt.Errorf("面板色 panel 必须是 #RRGGBB 格式：%q", th.Seeds.Panel)
	}
	if !themeHex6Pattern.MatchString(accent) {
		return fmt.Errorf("强调色 accent 必须是 #RRGGBB 格式：%q", th.Seeds.Accent)
	}
	th.Seeds = UIThemeSeeds{Bg: bg, Panel: panel, Accent: accent}
	th.Base = normalizeThemeBase(th.Base, bg)

	if len(th.Tokens) > 0 {
		clean := make(map[string]string, len(th.Tokens))
		for k, v := range th.Tokens {
			key := strings.TrimSpace(k)
			val := strings.ToUpper(strings.TrimSpace(v))
			if !allowedThemeTokens[key] {
				return fmt.Errorf("不允许覆盖的 CSS 变量：%q", k)
			}
			if !themeHexAnyPattern.MatchString(val) {
				return fmt.Errorf("CSS 变量 %s 的颜色值无效（仅允许 #RGB/#RRGGBB/#RRGGBBAA）：%q", key, v)
			}
			clean[key] = val
		}
		th.Tokens = clean
	} else {
		th.Tokens = nil
	}
	return nil
}

// sanitizeLoadedTheme validates a theme loaded from disk while tolerating unknown/invalid token entries.
func sanitizeLoadedTheme(th *UITheme, fallbackID string) bool {
	if th == nil {
		return false
	}
	id := NormalizeThemeID(th.ID)
	if id == "" {
		id = NormalizeThemeID(fallbackID)
	}
	if !IsValidThemeID(id) {
		return false
	}
	bg := strings.ToUpper(strings.TrimSpace(th.Seeds.Bg))
	panel := strings.ToUpper(strings.TrimSpace(th.Seeds.Panel))
	accent := strings.ToUpper(strings.TrimSpace(th.Seeds.Accent))
	if !themeHex6Pattern.MatchString(bg) || !themeHex6Pattern.MatchString(panel) || !themeHex6Pattern.MatchString(accent) {
		return false
	}
	th.ID = id
	th.Name = clipThemeRunes(strings.TrimSpace(th.Name), maxThemeNameRunes)
	if th.Name == "" {
		th.Name = id
	}
	th.Description = clipThemeRunes(strings.TrimSpace(th.Description), maxThemeDescRunes)
	th.Seeds = UIThemeSeeds{Bg: bg, Panel: panel, Accent: accent}
	th.Base = normalizeThemeBase(th.Base, bg)
	if len(th.Tokens) > 0 {
		clean := make(map[string]string, len(th.Tokens))
		for k, v := range th.Tokens {
			key := strings.TrimSpace(k)
			val := strings.ToUpper(strings.TrimSpace(v))
			if allowedThemeTokens[key] && themeHexAnyPattern.MatchString(val) {
				clean[key] = val
			}
		}
		if len(clean) > 0 {
			th.Tokens = clean
		} else {
			th.Tokens = nil
		}
	} else {
		th.Tokens = nil
	}
	th.Source = "user"
	return true
}

func cloneUIThemes(in []UITheme) []UITheme {
	out := make([]UITheme, len(in))
	for i, th := range in {
		if len(th.Tokens) > 0 {
			toks := make(map[string]string, len(th.Tokens))
			for k, v := range th.Tokens {
				toks[k] = v
			}
			th.Tokens = toks
		}
		out[i] = th
	}
	return out
}

func invalidateThemesCache() {
	themesCacheMu.Lock()
	themesCacheRev++
	themesCacheMu.Unlock()
}

// ListUIThemes returns all valid declarative JSON themes from ThemesDir(), cached by dir ModTime.
func ListUIThemes() ([]UITheme, error) {
	dir := ThemesDir()
	info, statErr := os.Stat(dir)
	exists := statErr == nil && info.IsDir()
	var modTime time.Time
	if exists {
		modTime = info.ModTime()
	}

	themesCacheMu.Lock()
	if themesCacheDir == dir && themesCacheExists == exists && themesCacheLoaded == themesCacheRev &&
		(!exists || themesCacheModTime.Equal(modTime)) {
		out := cloneUIThemes(themesCacheList)
		themesCacheMu.Unlock()
		return out, nil
	}
	rev := themesCacheRev
	themesCacheMu.Unlock()

	if statErr != nil {
		if os.IsNotExist(statErr) {
			themesCacheMu.Lock()
			if themesCacheRev == rev {
				themesCacheDir = dir
				themesCacheExists = false
				themesCacheModTime = time.Time{}
				themesCacheLoaded = rev
				themesCacheList = nil
			}
			themesCacheMu.Unlock()
			return []UITheme{}, nil
		}
		return []UITheme{}, statErr
	}
	if !exists {
		return []UITheme{}, nil
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return []UITheme{}, err
	}
	seen := make(map[string]bool, len(entries))
	list := make([]UITheme, 0, len(entries))
	for _, e := range entries {
		if len(list) >= maxUserThemes {
			break
		}
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > maxThemeFileBytes {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var th UITheme
		if err := json.Unmarshal(data, &th); err != nil {
			continue
		}
		fallbackID := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if !sanitizeLoadedTheme(&th, fallbackID) {
			continue
		}
		if seen[th.ID] {
			continue
		}
		seen[th.ID] = true
		list = append(list, th)
	}
	sort.SliceStable(list, func(i, j int) bool {
		ni := strings.ToLower(list[i].Name)
		nj := strings.ToLower(list[j].Name)
		if ni != nj {
			return ni < nj
		}
		return list[i].ID < list[j].ID
	})

	themesCacheMu.Lock()
	if themesCacheRev == rev {
		themesCacheDir = dir
		themesCacheExists = true
		themesCacheModTime = modTime
		themesCacheLoaded = rev
		themesCacheList = cloneUIThemes(list)
	}
	themesCacheMu.Unlock()
	return list, nil
}

// GetUITheme looks up a saved user theme by ID.
func GetUITheme(id string) (*UITheme, bool) {
	norm := NormalizeThemeID(id)
	if !IsValidThemeID(norm) {
		return nil, false
	}
	list, err := ListUIThemes()
	if err != nil {
		return nil, false
	}
	for i := range list {
		if list[i].ID == norm {
			th := list[i]
			return &th, true
		}
	}
	return nil, false
}

// SaveUITheme validates and atomically writes a UI theme JSON file into ThemesDir().
func SaveUITheme(th UITheme) (UITheme, error) {
	if err := ValidateUITheme(&th); err != nil {
		return UITheme{}, err
	}
	dir := ThemesDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return UITheme{}, err
	}
	th.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	th.Source = "user"
	data, err := json.MarshalIndent(th, "", "  ")
	if err != nil {
		return UITheme{}, err
	}
	data = append(data, '\n')
	if len(data) > maxThemeFileBytes {
		return UITheme{}, fmt.Errorf("主题文件超过 %d 字节上限", maxThemeFileBytes)
	}
	path := filepath.Join(dir, th.ID+".json")
	if err := WriteFileAtomic(path, data, 0600); err != nil {
		return UITheme{}, err
	}
	invalidateThemesCache()
	return th, nil
}

// DeleteUITheme removes a saved user theme JSON file from ThemesDir().
func DeleteUITheme(id string) error {
	norm := NormalizeThemeID(id)
	if !IsValidThemeID(norm) {
		return fmt.Errorf("无效的主题 ID：%q", id)
	}
	path := filepath.Join(ThemesDir(), norm+".json")
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("未找到主题：%s", norm)
		}
		return err
	}
	invalidateThemesCache()
	return nil
}
