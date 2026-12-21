package runner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"win7harness/internal/browser/core"
)

// Scenario 是校验后的 M7 场景模型（SPEC-073）。
type Scenario struct {
	Name       string
	Tags       []string
	TimeoutMS  int
	Retries    int
	RetriesSet bool
	Vars       map[string]string
	Fixture    map[string]string
	URL        string
	Context    ContextSpec
	Setup      []Step
	Teardown   []Step
	Steps      []Step

	SourcePath string
	BaseDir    string
}

// ContextSpec 是场景级隔离 Context 选项（M5 ContextOptions 的场景表达）。
type ContextSpec struct {
	Viewport          *core.Viewport
	Locale            string
	TimezoneID        string
	UserAgent         string
	AcceptLanguage    string
	Platform          string
	ColorScheme       string
	ReducedMotion     string
	Permissions       []string
	Geolocation       *core.Geolocation
	CPUThrottlingRate float64
	CPUThrottlingSet  bool
	StorageState      *core.StorageState
	StorageStatePath  string
}

// MockSpec 是一条场景内注册的 Fetch 路由规则。
type MockSpec struct {
	Rule core.RouteRule
}

// StorageStep 是一次 WebStorage 写操作组合。
type StorageStep struct {
	LocalSet      map[string]string
	SessionSet    map[string]string
	LocalRemove   []string
	SessionRemove []string
	ClearLocal    bool
	ClearSession  bool
}

// ExpectStorageStep 是一次 WebStorage 断言组合。
type ExpectStorageStep struct {
	Local         map[string]string
	Session       map[string]string
	AbsentLocal   []string
	AbsentSession []string
}

// Step 是场景中的一步（SPEC-073）。
type Step struct {
	Index   int
	Name    string
	Timeout int
	Soft    bool

	HasGoto bool
	Goto    string

	HasWait bool
	WaitMS  int

	Action    string
	Locator   string
	Frame     string
	Nth       *int
	Value     string
	HasValue  bool
	Option    string
	HasOption bool
	SelectBy  string
	Key       string
	Direction string
	Amount    int
	State     string
	Force     bool
	Button    string
	ClickCnt  int

	Expect    string
	Match     string
	Attribute string
	Count     int
	HasCount  bool

	Files             []string
	MaxFileSize       int64
	AllowedExtensions []string
	AllowedTypes      []string

	FileName  string
	Size      int64
	HasSize   bool
	Directory string

	Path string
	PDF  PDFSpec

	Mock      *MockSpec
	MockClear bool

	Storage       *StorageStep
	ExpectStorage *ExpectStorageStep
}

// PDFSpec 是 pdf 步骤的打印参数。
type PDFSpec struct {
	PaperWidth          float64
	PaperHeight         float64
	MarginTop           float64
	MarginBottom        float64
	MarginLeft          float64
	MarginRight         float64
	PrintBackground     bool
	DisplayHeaderFooter bool
	HeaderTemplate      string
	FooterTemplate      string
	PageRanges          string
	FrameID             string
}

// Parse 解析一份 YAML/JSON 场景文本并做严格校验。
func Parse(data []byte) (*Scenario, error) {
	return Load(data, "")
}

// Load 解析场景文本；sourcePath 用于 BaseDir 与错误定位。
func Load(data []byte, sourcePath string) (*Scenario, error) {
	if len(data) > 4<<20 {
		return nil, core.NewInvalidScenario("scenario", "场景文件超过 4 MiB 上限")
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, core.NewInvalidScenario("scenario", "场景内容为空")
	}
	var raw interface{}
	var err error
	if trimmed[0] == '{' || trimmed[0] == '[' {
		raw, err = parseJSONScenario(trimmed)
	} else {
		raw, err = parseYAML(string(data))
	}
	if err != nil {
		return nil, core.NewInvalidScenario("scenario", err.Error())
	}
	sc, err := decodeScenario(raw)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(sourcePath) != "" {
		abs, aerr := filepath.Abs(sourcePath)
		if aerr != nil {
			abs = sourcePath
		}
		sc.SourcePath = abs
		sc.BaseDir = filepath.Dir(abs)
	}
	if err := Validate(sc); err != nil {
		return nil, err
	}
	return sc, nil
}

// LoadFile 读取并解析场景文件。
func LoadFile(path string) (*Scenario, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, core.NewInvalidScenario("scenario.load", fmt.Sprintf("无法读取场景文件 %s: %v", path, err))
	}
	if info.IsDir() {
		return nil, core.NewInvalidScenario("scenario.load", fmt.Sprintf("场景路径 %s 是目录", path))
	}
	if info.Size() > 4<<20 {
		return nil, core.NewInvalidScenario("scenario.load", fmt.Sprintf("场景文件 %s 超过 4 MiB 上限", path))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, core.NewInvalidScenario("scenario.load", fmt.Sprintf("读取场景文件 %s 失败: %v", path, err))
	}
	return Load(data, path)
}

func parseJSONScenario(data []byte) (interface{}, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v interface{}
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("JSON 解析失败：%w", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("JSON 顶层存在多余内容")
	}
	return normalizeJSON(v), nil
}

func normalizeJSON(v interface{}) interface{} {
	switch x := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(x))
		for k, val := range x {
			out[k] = normalizeJSON(val)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(x))
		for i, val := range x {
			out[i] = normalizeJSON(val)
		}
		return out
	case json.Number:
		if n, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(string(x), 64); err == nil {
			return f
		}
		return string(x)
	default:
		return v
	}
}

func invalid(format string, args ...interface{}) error {
	return core.NewInvalidScenario("scenario", fmt.Sprintf(format, args...))
}

func hasVarPlaceholder(s string) bool {
	return strings.Contains(s, "${")
}

func asMap(v interface{}, path string) (map[string]interface{}, error) {
	if v == nil {
		return map[string]interface{}{}, nil
	}
	m, ok := v.(map[string]interface{})
	if !ok {
		return nil, invalid("%s 必须是对象", path)
	}
	return m, nil
}

func checkKeys(m map[string]interface{}, allowed map[string]bool, path string) error {
	for k := range m {
		if !allowed[k] {
			return invalid("%s 含未知字段 %q", path, k)
		}
	}
	return nil
}

func keySet(keys ...string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out
}

func asString(v interface{}, path string) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), nil
	case bool:
		if x {
			return "true", nil
		}
		return "false", nil
	default:
		return "", invalid("%s 必须是标量字符串", path)
	}
}

func asRequiredString(v interface{}, path string) (string, error) {
	if v == nil {
		return "", invalid("%s 不能为空", path)
	}
	s, err := asString(v, path)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(s) == "" {
		return "", invalid("%s 不能为空字符串", path)
	}
	return s, nil
}

func asBool(v interface{}, path string) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
	}
	return false, invalid("%s 必须是布尔值", path)
}

func asInt64(v interface{}, path string) (int64, error) {
	switch x := v.(type) {
	case int64:
		return x, nil
	case int:
		return int64(x), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x {
			return 0, invalid("%s 必须是整数", path)
		}
		return int64(x), nil
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return n, nil
		}
	}
	return 0, invalid("%s 必须是整数", path)
}

func asInt(v interface{}, path string) (int, error) {
	n, err := asInt64(v, path)
	if err != nil {
		return 0, err
	}
	if n > math.MaxInt32 || n < math.MinInt32 {
		return 0, invalid("%s 超出整数范围", path)
	}
	return int(n), nil
}

func asFloat(v interface{}, path string) (float64, error) {
	switch x := v.(type) {
	case int64:
		return float64(x), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, invalid("%s 必须是有限数值", path)
		}
		return x, nil
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f, nil
		}
	}
	return 0, invalid("%s 必须是数值", path)
}

func asStringList(v interface{}, path string) ([]string, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string:
		if strings.TrimSpace(x) == "" {
			return nil, nil
		}
		return []string{x}, nil
	case []interface{}:
		out := make([]string, 0, len(x))
		for i, it := range x {
			s, err := asString(it, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, nil
	default:
		return nil, invalid("%s 必须是字符串或字符串数组", path)
	}
}

func asStringMap(v interface{}, path string) (map[string]string, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]interface{})
	if !ok {
		return nil, invalid("%s 必须是键值对象", path)
	}
	out := make(map[string]string, len(m))
	for k, val := range m {
		s, err := asString(val, fmt.Sprintf("%s.%s", path, k))
		if err != nil {
			return nil, err
		}
		out[k] = s
	}
	return out, nil
}

func decodeScenario(raw interface{}) (*Scenario, error) {
	m, ok := raw.(map[string]interface{})
	if !ok {
		return nil, invalid("场景顶层必须是对象（YAML 映射或 JSON object）")
	}
	if err := checkKeys(m, keySet("name", "tags", "timeout_ms", "retries", "vars", "fixture", "url", "context", "setup", "teardown", "steps"), "scenario"); err != nil {
		return nil, err
	}
	sc := &Scenario{Vars: map[string]string{}, Fixture: map[string]string{}}
	nameRaw, ok := m["name"]
	if !ok {
		return nil, invalid("scenario.name 必填")
	}
	name, err := asRequiredString(nameRaw, "scenario.name")
	if err != nil {
		return nil, err
	}
	sc.Name = name
	if v, ok := m["tags"]; ok {
		tags, err := asStringList(v, "scenario.tags")
		if err != nil {
			return nil, err
		}
		sc.Tags = tags
	}
	if v, ok := m["timeout_ms"]; ok {
		n, err := asInt(v, "scenario.timeout_ms")
		if err != nil {
			return nil, err
		}
		if n < 0 || n > 3600000 {
			return nil, invalid("scenario.timeout_ms 必须在 0..3600000 之间")
		}
		sc.TimeoutMS = n
	}
	if v, ok := m["retries"]; ok {
		n, err := asInt(v, "scenario.retries")
		if err != nil {
			return nil, err
		}
		if n < 0 || n > 10 {
			return nil, invalid("scenario.retries 必须在 0..10 之间")
		}
		sc.Retries = n
		sc.RetriesSet = true
	}
	if v, ok := m["vars"]; ok {
		vm, err := asStringMap(v, "scenario.vars")
		if err != nil {
			return nil, err
		}
		if vm != nil {
			sc.Vars = vm
		}
	}
	if v, ok := m["fixture"]; ok {
		fm, err := asStringMap(v, "scenario.fixture")
		if err != nil {
			return nil, err
		}
		if fm != nil {
			sc.Fixture = fm
		}
	}
	if v, ok := m["url"]; ok {
		u, err := asString(v, "scenario.url")
		if err != nil {
			return nil, err
		}
		sc.URL = strings.TrimSpace(u)
	}
	if v, ok := m["context"]; ok {
		cs, err := decodeContextSpec(v)
		if err != nil {
			return nil, err
		}
		sc.Context = *cs
	}
	if v, ok := m["setup"]; ok {
		steps, err := decodeSteps(v, "setup")
		if err != nil {
			return nil, err
		}
		sc.Setup = steps
	}
	if v, ok := m["teardown"]; ok {
		steps, err := decodeSteps(v, "teardown")
		if err != nil {
			return nil, err
		}
		sc.Teardown = steps
	}
	if v, ok := m["steps"]; ok {
		steps, err := decodeSteps(v, "steps")
		if err != nil {
			return nil, err
		}
		sc.Steps = steps
	}
	return sc, nil
}

func decodeContextSpec(v interface{}) (*ContextSpec, error) {
	m, err := asMap(v, "scenario.context")
	if err != nil {
		return nil, err
	}
	if err := checkKeys(m, keySet("viewport", "locale", "timezone", "user_agent", "accept_language", "platform", "color_scheme", "reduced_motion", "permissions", "geolocation", "cpu_throttling_rate", "storage_state"), "scenario.context"); err != nil {
		return nil, err
	}
	cs := &ContextSpec{}
	if vpRaw, ok := m["viewport"]; ok {
		vm, err := asMap(vpRaw, "context.viewport")
		if err != nil {
			return nil, err
		}
		if err := checkKeys(vm, keySet("width", "height", "device_scale_factor", "mobile", "has_touch"), "context.viewport"); err != nil {
			return nil, err
		}
		vp := &core.Viewport{}
		if w, ok := vm["width"]; ok {
			vp.Width, err = asInt(w, "context.viewport.width")
			if err != nil {
				return nil, err
			}
		}
		if h, ok := vm["height"]; ok {
			vp.Height, err = asInt(h, "context.viewport.height")
			if err != nil {
				return nil, err
			}
		}
		if d, ok := vm["device_scale_factor"]; ok {
			vp.DeviceScaleFactor, err = asFloat(d, "context.viewport.device_scale_factor")
			if err != nil {
				return nil, err
			}
		}
		if b, ok := vm["mobile"]; ok {
			vp.Mobile, err = asBool(b, "context.viewport.mobile")
			if err != nil {
				return nil, err
			}
		}
		if b, ok := vm["has_touch"]; ok {
			vp.HasTouch, err = asBool(b, "context.viewport.has_touch")
			if err != nil {
				return nil, err
			}
		}
		norm, nerr := core.NormalizeViewport(vp)
		if nerr != nil {
			return nil, invalid("context.viewport 无效：%v", nerr)
		}
		cs.Viewport = norm
	}
	readStr := func(key string) (string, error) {
		v, ok := m[key]
		if !ok {
			return "", nil
		}
		s, err := asString(v, "context."+key)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(s), nil
	}
	if cs.Locale, err = readStr("locale"); err != nil {
		return nil, err
	}
	if cs.TimezoneID, err = readStr("timezone"); err != nil {
		return nil, err
	}
	if cs.UserAgent, err = readStr("user_agent"); err != nil {
		return nil, err
	}
	if cs.AcceptLanguage, err = readStr("accept_language"); err != nil {
		return nil, err
	}
	if cs.Platform, err = readStr("platform"); err != nil {
		return nil, err
	}
	if cs.ColorScheme, err = readStr("color_scheme"); err != nil {
		return nil, err
	}
	if cs.ReducedMotion, err = readStr("reduced_motion"); err != nil {
		return nil, err
	}
	if cs.Locale != "" && !hasVarPlaceholder(cs.Locale) {
		if err := core.ValidateLocale(cs.Locale); err != nil {
			return nil, invalid("context.locale 无效：%v", err)
		}
	}
	if cs.TimezoneID != "" && !hasVarPlaceholder(cs.TimezoneID) {
		if err := core.ValidateTimezoneID(cs.TimezoneID); err != nil {
			return nil, invalid("context.timezone 无效：%v", err)
		}
	}
	for _, kv := range []struct{ name, val string }{
		{"user_agent", cs.UserAgent}, {"accept_language", cs.AcceptLanguage}, {"platform", cs.Platform},
	} {
		if kv.val != "" && !hasVarPlaceholder(kv.val) {
			if err := core.ValidateEmulationText(kv.name, kv.val); err != nil {
				return nil, invalid("context.%s 无效：%v", kv.name, err)
			}
		}
	}
	if !hasVarPlaceholder(cs.ColorScheme) {
		if cs.ColorScheme, err = core.NormalizeColorScheme(cs.ColorScheme); err != nil {
			return nil, invalid("context.color_scheme 无效：%v", err)
		}
	}
	if !hasVarPlaceholder(cs.ReducedMotion) {
		if cs.ReducedMotion, err = core.NormalizeReducedMotion(cs.ReducedMotion); err != nil {
			return nil, invalid("context.reduced_motion 无效：%v", err)
		}
	}
	if pv, ok := m["permissions"]; ok {
		list, err := asStringList(pv, "context.permissions")
		if err != nil {
			return nil, err
		}
		hasPlaceholder := false
		for _, p := range list {
			if hasVarPlaceholder(p) {
				hasPlaceholder = true
				break
			}
		}
		if len(list) > 0 && !hasPlaceholder {
			perms := make([]core.Permission, 0, len(list))
			for _, p := range list {
				perms = append(perms, core.Permission(p))
			}
			if _, err := core.PermissionCDPNames(perms); err != nil {
				return nil, invalid("context.permissions 无效：%v", err)
			}
		}
		cs.Permissions = list
	}
	if gv, ok := m["geolocation"]; ok {
		gm, err := asMap(gv, "context.geolocation")
		if err != nil {
			return nil, err
		}
		if err := checkKeys(gm, keySet("latitude", "longitude", "accuracy"), "context.geolocation"); err != nil {
			return nil, err
		}
		geo := &core.Geolocation{}
		lat, okLat := gm["latitude"]
		lon, okLon := gm["longitude"]
		if !okLat || !okLon {
			return nil, invalid("context.geolocation 需要 latitude 与 longitude")
		}
		if geo.Latitude, err = asFloat(lat, "context.geolocation.latitude"); err != nil {
			return nil, err
		}
		if geo.Longitude, err = asFloat(lon, "context.geolocation.longitude"); err != nil {
			return nil, err
		}
		if av, ok := gm["accuracy"]; ok {
			if geo.Accuracy, err = asFloat(av, "context.geolocation.accuracy"); err != nil {
				return nil, err
			}
		}
		if err := core.ValidateGeolocation(geo); err != nil {
			return nil, invalid("context.geolocation 无效：%v", err)
		}
		cs.Geolocation = geo
	}
	if cv, ok := m["cpu_throttling_rate"]; ok {
		rate, err := asFloat(cv, "context.cpu_throttling_rate")
		if err != nil {
			return nil, err
		}
		if err := core.ValidateCPUThrottlingRate(rate); err != nil {
			return nil, invalid("context.cpu_throttling_rate 无效：%v", err)
		}
		cs.CPUThrottlingRate = rate
		cs.CPUThrottlingSet = true
	}
	if sv, ok := m["storage_state"]; ok {
		switch x := sv.(type) {
		case string:
			if strings.TrimSpace(x) == "" {
				return nil, invalid("context.storage_state 路径不能为空")
			}
			cs.StorageStatePath = strings.TrimSpace(x)
		case map[string]interface{}:
			data, jerr := json.Marshal(x)
			if jerr != nil {
				return nil, invalid("context.storage_state 无法序列化：%v", jerr)
			}
			state, perr := core.ParseStorageState(data, core.StorageStateFormatPlaywright)
			if perr != nil {
				return nil, invalid("context.storage_state 无效：%v", perr)
			}
			cs.StorageState = state
		default:
			return nil, invalid("context.storage_state 必须是文件路径或内联对象")
		}
	}
	return cs, nil
}

func decodeSteps(v interface{}, path string) ([]Step, error) {
	list, ok := v.([]interface{})
	if !ok {
		if v == nil {
			return nil, nil
		}
		return nil, invalid("%s 必须是步骤数组", path)
	}
	out := make([]Step, 0, len(list))
	for i, it := range list {
		sp := fmt.Sprintf("%s[%d]", path, i)
		step, err := decodeStep(it, sp)
		if err != nil {
			return nil, err
		}
		step.Index = i
		out = append(out, step)
	}
	return out, nil
}

func decodeStep(v interface{}, path string) (Step, error) {
	m, err := asMap(v, path)
	if err != nil {
		return Step{}, err
	}
	if err := checkKeys(m, keySet(
		"name", "timeout_ms", "soft", "goto", "wait", "wait_ms", "action", "locator", "frame", "nth",
		"value", "text", "option", "select_by", "key", "direction", "amount", "state",
		"force", "button", "click_count", "expect", "match", "attribute", "count",
		"files", "file", "file_name", "size", "directory", "max_file_size",
		"allowed_extensions", "allowed_types", "path",
		"paper_width", "paper_height", "margin_top", "margin_bottom", "margin_left", "margin_right",
		"print_background", "display_header_footer", "header_template", "footer_template", "page_ranges", "frame_id",
		"mock", "mock_clear", "storage", "expect_storage",
	), path); err != nil {
		return Step{}, err
	}
	st := Step{}
	if nv, ok := m["name"]; ok {
		s, err := asString(nv, path+".name")
		if err != nil {
			return st, err
		}
		st.Name = strings.TrimSpace(s)
	}
	if tv, ok := m["timeout_ms"]; ok {
		n, err := asInt(tv, path+".timeout_ms")
		if err != nil {
			return st, err
		}
		if n < 0 || n > 3600000 {
			return st, invalid("%s.timeout_ms 必须在 0..3600000 之间", path)
		}
		st.Timeout = n
	}
	if sv, ok := m["soft"]; ok {
		b, err := asBool(sv, path+".soft")
		if err != nil {
			return st, err
		}
		st.Soft = b
	}

	if gv, ok := m["goto"]; ok {
		u, err := asRequiredString(gv, path+".goto")
		if err != nil {
			return st, err
		}
		st.HasGoto = true
		st.Goto = u
	}
	if wv, ok := m["wait"]; ok {
		switch x := wv.(type) {
		case map[string]interface{}:
			if err := checkKeys(x, keySet("locator", "state", "timeout_ms"), path+".wait"); err != nil {
				return st, err
			}
			if st.Action != "" {
				return st, invalid("%s 不能同时指定 action 与 wait 对象", path)
			}
			st.Action = "wait"
			if lv, ok := x["locator"]; ok {
				s, err := asRequiredString(lv, path+".wait.locator")
				if err != nil {
					return st, err
				}
				st.Locator = s
			}
			if sv, ok := x["state"]; ok {
				s, err := asString(sv, path+".wait.state")
				if err != nil {
					return st, err
				}
				st.State = strings.ToLower(strings.TrimSpace(s))
			}
			if tv, ok := x["timeout_ms"]; ok {
				n, err := asInt(tv, path+".wait.timeout_ms")
				if err != nil {
					return st, err
				}
				if n < 0 || n > 3600000 {
					return st, invalid("%s.wait.timeout_ms 必须在 0..3600000 之间", path)
				}
				if st.Timeout != 0 && st.Timeout != n {
					return st, invalid("%s 同时指定了冲突的 timeout_ms", path)
				}
				st.Timeout = n
			}
		default:
			n, err := asInt(x, path+".wait")
			if err != nil {
				return st, err
			}
			if n < 0 || n > 3600000 {
				return st, invalid("%s.wait 必须在 0..3600000 毫秒之间", path)
			}
			st.HasWait = true
			st.WaitMS = n
		}
	}
	if wv, ok := m["wait_ms"]; ok {
		if st.HasWait {
			return st, invalid("%s 同时指定了 wait 与 wait_ms", path)
		}
		n, err := asInt(wv, path+".wait_ms")
		if err != nil {
			return st, err
		}
		if n < 0 || n > 3600000 {
			return st, invalid("%s.wait_ms 必须在 0..3600000 毫秒之间", path)
		}
		st.HasWait = true
		st.WaitMS = n
	}
	if av, ok := m["action"]; ok {
		if st.Action != "" {
			return st, invalid("%s 同时指定了 action 与 wait 对象", path)
		}
		s, err := asRequiredString(av, path+".action")
		if err != nil {
			return st, err
		}
		st.Action = strings.ToLower(strings.TrimSpace(s))
	}
	if lv, ok := m["locator"]; ok {
		s, err := asRequiredString(lv, path+".locator")
		if err != nil {
			return st, err
		}
		st.Locator = s
	}
	if fv, ok := m["frame"]; ok {
		s, err := asRequiredString(fv, path+".frame")
		if err != nil {
			return st, err
		}
		st.Frame = s
	}
	if nv, ok := m["nth"]; ok {
		n, err := asInt(nv, path+".nth")
		if err != nil {
			return st, err
		}
		st.Nth = &n
	}
	valRaw, hasVal := m["value"]
	if tv, ok := m["text"]; ok {
		if hasVal {
			return st, invalid("%s 不能同时指定 value 与 text", path)
		}
		valRaw, hasVal = tv, true
	}
	if hasVal {
		s, err := asString(valRaw, path+".value")
		if err != nil {
			return st, err
		}
		st.Value = s
		st.HasValue = true
	}
	if ov, ok := m["option"]; ok {
		s, err := asString(ov, path+".option")
		if err != nil {
			return st, err
		}
		st.Option = s
		st.HasOption = true
	}
	if sv, ok := m["select_by"]; ok {
		s, err := asString(sv, path+".select_by")
		if err != nil {
			return st, err
		}
		st.SelectBy = strings.ToLower(strings.TrimSpace(s))
	}
	if kv, ok := m["key"]; ok {
		s, err := asRequiredString(kv, path+".key")
		if err != nil {
			return st, err
		}
		st.Key = s
	}
	if dv, ok := m["direction"]; ok {
		s, err := asString(dv, path+".direction")
		if err != nil {
			return st, err
		}
		st.Direction = strings.ToLower(strings.TrimSpace(s))
	}
	if av, ok := m["amount"]; ok {
		n, err := asInt(av, path+".amount")
		if err != nil {
			return st, err
		}
		if n < 0 {
			return st, invalid("%s.amount 不能为负数", path)
		}
		st.Amount = n
	}
	if sv, ok := m["state"]; ok {
		s, err := asString(sv, path+".state")
		if err != nil {
			return st, err
		}
		st.State = strings.ToLower(strings.TrimSpace(s))
	}
	if fv, ok := m["force"]; ok {
		st.Force, err = asBool(fv, path+".force")
		if err != nil {
			return st, err
		}
	}
	if bv, ok := m["button"]; ok {
		s, err := asString(bv, path+".button")
		if err != nil {
			return st, err
		}
		st.Button = strings.ToLower(strings.TrimSpace(s))
	}
	if cv, ok := m["click_count"]; ok {
		n, err := asInt(cv, path+".click_count")
		if err != nil {
			return st, err
		}
		if n < 0 || n > 3 {
			return st, invalid("%s.click_count 必须在 0..3 之间", path)
		}
		st.ClickCnt = n
	}
	if ev, ok := m["expect"]; ok {
		s, err := asRequiredString(ev, path+".expect")
		if err != nil {
			return st, err
		}
		st.Expect = strings.ToLower(strings.TrimSpace(s))
	}
	if mv, ok := m["match"]; ok {
		s, err := asString(mv, path+".match")
		if err != nil {
			return st, err
		}
		st.Match = strings.ToLower(strings.TrimSpace(s))
	}
	if av, ok := m["attribute"]; ok {
		s, err := asRequiredString(av, path+".attribute")
		if err != nil {
			return st, err
		}
		st.Attribute = s
	}
	if cv, ok := m["count"]; ok {
		n, err := asInt(cv, path+".count")
		if err != nil {
			return st, err
		}
		if n < 0 {
			return st, invalid("%s.count 不能为负数", path)
		}
		st.Count = n
		st.HasCount = true
	}
	if fv, ok := m["files"]; ok {
		list, err := asStringList(fv, path+".files")
		if err != nil {
			return st, err
		}
		st.Files = list
	}
	if fv, ok := m["file"]; ok {
		if len(st.Files) > 0 {
			return st, invalid("%s 不能同时指定 file 与 files", path)
		}
		list, err := asStringList(fv, path+".file")
		if err != nil {
			return st, err
		}
		st.Files = list
	}
	if mv, ok := m["max_file_size"]; ok {
		n, err := asInt64(mv, path+".max_file_size")
		if err != nil {
			return st, err
		}
		if n < 0 {
			return st, invalid("%s.max_file_size 不能为负数", path)
		}
		st.MaxFileSize = n
	}
	if av, ok := m["allowed_extensions"]; ok {
		list, err := asStringList(av, path+".allowed_extensions")
		if err != nil {
			return st, err
		}
		st.AllowedExtensions = list
	}
	if av, ok := m["allowed_types"]; ok {
		list, err := asStringList(av, path+".allowed_types")
		if err != nil {
			return st, err
		}
		st.AllowedTypes = list
	}
	if fv, ok := m["file_name"]; ok {
		s, err := asString(fv, path+".file_name")
		if err != nil {
			return st, err
		}
		st.FileName = strings.TrimSpace(s)
	}
	if sv, ok := m["size"]; ok {
		n, err := asInt64(sv, path+".size")
		if err != nil {
			return st, err
		}
		if n < 0 {
			return st, invalid("%s.size 不能为负数", path)
		}
		st.Size = n
		st.HasSize = true
	}
	if dv, ok := m["directory"]; ok {
		s, err := asString(dv, path+".directory")
		if err != nil {
			return st, err
		}
		st.Directory = strings.TrimSpace(s)
	}
	if pv, ok := m["path"]; ok {
		s, err := asRequiredString(pv, path+".path")
		if err != nil {
			return st, err
		}
		st.Path = s
	}
	// PDF 选项
	pdf := &st.PDF
	if fv, ok := m["paper_width"]; ok {
		if pdf.PaperWidth, err = asFloat(fv, path+".paper_width"); err != nil {
			return st, err
		}
	}
	if fv, ok := m["paper_height"]; ok {
		if pdf.PaperHeight, err = asFloat(fv, path+".paper_height"); err != nil {
			return st, err
		}
	}
	for key, dst := range map[string]*float64{
		"margin_top": &pdf.MarginTop, "margin_bottom": &pdf.MarginBottom,
		"margin_left": &pdf.MarginLeft, "margin_right": &pdf.MarginRight,
	} {
		if fv, ok := m[key]; ok {
			*dst, err = asFloat(fv, path+"."+key)
			if err != nil {
				return st, err
			}
		}
	}
	if bv, ok := m["print_background"]; ok {
		if pdf.PrintBackground, err = asBool(bv, path+".print_background"); err != nil {
			return st, err
		}
	}
	if bv, ok := m["display_header_footer"]; ok {
		if pdf.DisplayHeaderFooter, err = asBool(bv, path+".display_header_footer"); err != nil {
			return st, err
		}
	}
	if sv, ok := m["header_template"]; ok {
		if pdf.HeaderTemplate, err = asString(sv, path+".header_template"); err != nil {
			return st, err
		}
	}
	if sv, ok := m["footer_template"]; ok {
		if pdf.FooterTemplate, err = asString(sv, path+".footer_template"); err != nil {
			return st, err
		}
	}
	if sv, ok := m["page_ranges"]; ok {
		if pdf.PageRanges, err = asString(sv, path+".page_ranges"); err != nil {
			return st, err
		}
	}
	if sv, ok := m["frame_id"]; ok {
		if pdf.FrameID, err = asString(sv, path+".frame_id"); err != nil {
			return st, err
		}
	}
	if mv, ok := m["mock"]; ok {
		spec, err := decodeMock(mv, path+".mock")
		if err != nil {
			return st, err
		}
		st.Mock = spec
	}
	if cv, ok := m["mock_clear"]; ok {
		b, err := asBool(cv, path+".mock_clear")
		if err != nil {
			return st, err
		}
		st.MockClear = b
	}
	if sv, ok := m["storage"]; ok {
		ss, err := decodeStorageStep(sv, path+".storage")
		if err != nil {
			return st, err
		}
		st.Storage = ss
	}
	if sv, ok := m["expect_storage"]; ok {
		es, err := decodeExpectStorageStep(sv, path+".expect_storage")
		if err != nil {
			return st, err
		}
		st.ExpectStorage = es
	}
	return st, nil
}

func decodeMock(v interface{}, path string) (*MockSpec, error) {
	m, err := asMap(v, path)
	if err != nil {
		return nil, err
	}
	if err := checkKeys(m, keySet("pattern", "action", "route_action", "method", "resource_type",
		"response_code", "status", "body", "content_type", "headers", "delay_ms",
		"rewrite_url", "rewrite_method", "rewrite_headers", "rewrite_post_data"), path); err != nil {
		return nil, err
	}
	pattern, err := asRequiredString(m["pattern"], path+".pattern")
	if err != nil {
		return nil, err
	}
	act := "fulfill"
	if av, ok := m["action"]; ok {
		s, err := asRequiredString(av, path+".action")
		if err != nil {
			return nil, err
		}
		act = strings.ToLower(strings.TrimSpace(s))
	}
	if av, ok := m["route_action"]; ok {
		s, err := asRequiredString(av, path+".route_action")
		if err != nil {
			return nil, err
		}
		if act != "fulfill" && act != strings.ToLower(strings.TrimSpace(s)) {
			return nil, invalid("%s 同时指定了冲突的 action/route_action", path)
		}
		act = strings.ToLower(strings.TrimSpace(s))
	}
	rule := core.RouteRule{Pattern: pattern, Action: core.RouteAction(act)}
	if mv, ok := m["method"]; ok {
		if rule.Method, err = asString(mv, path+".method"); err != nil {
			return nil, err
		}
	}
	if rv, ok := m["resource_type"]; ok {
		if rule.ResourceType, err = asString(rv, path+".resource_type"); err != nil {
			return nil, err
		}
	}
	switch rule.Action {
	case core.RouteActionFulfill:
		f := &core.FulfillOptions{ResponseCode: 200}
		if cv, ok := m["response_code"]; ok {
			f.ResponseCode, err = asInt(cv, path+".response_code")
			if err != nil {
				return nil, err
			}
		}
		if cv, ok := m["status"]; ok {
			n, err := asInt(cv, path+".status")
			if err != nil {
				return nil, err
			}
			if f.ResponseCode != 200 && f.ResponseCode != n {
				return nil, invalid("%s 同时指定了冲突的 response_code/status", path)
			}
			f.ResponseCode = n
		}
		bodyRaw, hasBody := m["body"]
		if !hasBody {
			return nil, invalid("%s.body 必填（action=fulfill）", path)
		}
		body, err := asString(bodyRaw, path+".body")
		if err != nil {
			return nil, err
		}
		if body == "" {
			return nil, invalid("%s.body 不能为空", path)
		}
		f.Body = []byte(body)
		if ct, ok := m["content_type"]; ok {
			if f.ContentType, err = asString(ct, path+".content_type"); err != nil {
				return nil, err
			}
		}
		if hv, ok := m["headers"]; ok {
			hm, err := asStringMap(hv, path+".headers")
			if err != nil {
				return nil, err
			}
			for k, val := range hm {
				f.Headers = append(f.Headers, core.HARNameValue{Name: k, Value: val})
			}
			sortNameValues(f.Headers)
		}
		if dv, ok := m["delay_ms"]; ok {
			n, err := asInt(dv, path+".delay_ms")
			if err != nil {
				return nil, err
			}
			if n < 0 {
				return nil, invalid("%s.delay_ms 不能为负数", path)
			}
			f.Delay = time.Duration(n) * time.Millisecond
		}
		rule.Fulfill = f
	case core.RouteActionContinue:
		rw := &core.RewriteOptions{}
		has := false
		if uv, ok := m["rewrite_url"]; ok {
			rw.URL, err = asString(uv, path+".rewrite_url")
			if err != nil {
				return nil, err
			}
			has = true
		}
		if uv, ok := m["rewrite_method"]; ok {
			rw.Method, err = asString(uv, path+".rewrite_method")
			if err != nil {
				return nil, err
			}
			has = true
		}
		if uv, ok := m["rewrite_post_data"]; ok {
			rw.PostData, err = asString(uv, path+".rewrite_post_data")
			if err != nil {
				return nil, err
			}
			has = true
		}
		if hv, ok := m["rewrite_headers"]; ok {
			hm, err := asStringMap(hv, path+".rewrite_headers")
			if err != nil {
				return nil, err
			}
			for k, val := range hm {
				rw.Headers = append(rw.Headers, core.HARNameValue{Name: k, Value: val})
			}
			sortNameValues(rw.Headers)
			has = true
		}
		if has {
			rule.Rewrite = rw
		}
	case core.RouteActionAllow, core.RouteActionBlock:
	default:
		return nil, invalid("%s.action 不支持 %q（支持 allow/block/fulfill/continue）", path, act)
	}
	norm, nerr := rule.Normalize()
	if nerr != nil {
		return nil, invalid("%s 无效：%v", path, nerr)
	}
	return &MockSpec{Rule: norm}, nil
}

func decodeStorageStep(v interface{}, path string) (*StorageStep, error) {
	m, err := asMap(v, path)
	if err != nil {
		return nil, err
	}
	if err := checkKeys(m, keySet("local_set", "session_set", "local_remove", "session_remove", "clear_local", "clear_session"), path); err != nil {
		return nil, err
	}
	if len(m) == 0 {
		return nil, invalid("%s 不能为空对象", path)
	}
	st := &StorageStep{}
	if lv, ok := m["local_set"]; ok {
		if st.LocalSet, err = asStringMap(lv, path+".local_set"); err != nil {
			return nil, err
		}
	}
	if sv, ok := m["session_set"]; ok {
		if st.SessionSet, err = asStringMap(sv, path+".session_set"); err != nil {
			return nil, err
		}
	}
	if lv, ok := m["local_remove"]; ok {
		if st.LocalRemove, err = asStringList(lv, path+".local_remove"); err != nil {
			return nil, err
		}
	}
	if sv, ok := m["session_remove"]; ok {
		if st.SessionRemove, err = asStringList(sv, path+".session_remove"); err != nil {
			return nil, err
		}
	}
	if cv, ok := m["clear_local"]; ok {
		if st.ClearLocal, err = asBool(cv, path+".clear_local"); err != nil {
			return nil, err
		}
	}
	if cv, ok := m["clear_session"]; ok {
		if st.ClearSession, err = asBool(cv, path+".clear_session"); err != nil {
			return nil, err
		}
	}
	return st, nil
}

func decodeExpectStorageStep(v interface{}, path string) (*ExpectStorageStep, error) {
	m, err := asMap(v, path)
	if err != nil {
		return nil, err
	}
	if err := checkKeys(m, keySet("local", "session", "absent_local", "absent_session"), path); err != nil {
		return nil, err
	}
	if len(m) == 0 {
		return nil, invalid("%s 不能为空对象", path)
	}
	es := &ExpectStorageStep{}
	if lv, ok := m["local"]; ok {
		if es.Local, err = asStringMap(lv, path+".local"); err != nil {
			return nil, err
		}
	}
	if sv, ok := m["session"]; ok {
		if es.Session, err = asStringMap(sv, path+".session"); err != nil {
			return nil, err
		}
	}
	if lv, ok := m["absent_local"]; ok {
		if es.AbsentLocal, err = asStringList(lv, path+".absent_local"); err != nil {
			return nil, err
		}
	}
	if sv, ok := m["absent_session"]; ok {
		if es.AbsentSession, err = asStringList(sv, path+".absent_session"); err != nil {
			return nil, err
		}
	}
	return es, nil
}

func sortNameValues(items []core.HARNameValue) {
	sort.SliceStable(items, func(i, j int) bool { return items[i].Name < items[j].Name })
}
