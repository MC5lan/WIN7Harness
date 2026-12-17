// configaudit 审计 core.Config 字段的消费者，找出“有写无读”的死开关。
//
// 一个字段被序列化、保存、在设置页读写，却没有任何产品代码消费它，
// 用户就会以为开关生效，实际什么都不发生（reasoning_on / show_inspector
// 都是这样被发现的）。本工具按以下口径判定：
//
//   - Go：排除配置管道文件后，代码里没有任何 X.Field 选择子；
//   - JS：app.js 里没有非设置管道的 snake_case 引用。
//
// 两边都为 0 才报告 DEAD。默认只报告，-strict 时以非零码退出。
//
// 局限：Go 侧只按字段名匹配选择子，不做类型检查；同名字段（如 core.Version
// 与 Config.Version）会互相掩盖。因此 DEAD 列表用于人工复核，而不是自动删除依据。
//
// 用法：go run ./cmd/configaudit [-root .] [-strict]
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

type field struct {
	Name   string
	Keys   []string // 配置 JSON key + 设置页使用的 key
	GoRefs int
	JSRefs int
	Skip   string // 非开关类字段的说明
}

// 配置管道：只负责定义、默认值、校验、读写和设置页映射，不算消费者。
var excludedGoFiles = map[string]bool{
	"internal/core/config_types.go":    true,
	"internal/core/config_defaults.go": true,
	"internal/core/config_validate.go": true,
	"internal/core/config_save.go":     true,
	"internal/core/config_load.go":     true,
	"internal/webchat/settings.go":     true,
}

// 非“用户开关”的字段：版本标记等，由配置迁移逻辑消费，不参与死开关判定。
var skipFields = map[string]string{
	"PresetVersion": "配置预置版本标记，由 config_load 迁移逻辑消费",
	"KeyBindings":   "键位子系统（core.MatchBinding）的配置入口；WebView2 前端当前用固定快捷键，暂无调用方",
}

func main() {
	root := flag.String("root", ".", "仓库根目录")
	strict := flag.Bool("strict", false, "存在无消费者字段时以非零码退出")
	flag.Parse()

	fields, err := configFields(filepath.Join(*root, "internal/core/config_types.go"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "configaudit:", err)
		os.Exit(2)
	}
	addSettingsKeys(filepath.Join(*root, "internal/webchat/settings.go"), fields)
	for _, f := range fields {
		if reason, ok := skipFields[f.Name]; ok {
			f.Skip = reason
		}
	}
	if err := countGoRefs(*root, fields); err != nil {
		fmt.Fprintln(os.Stderr, "configaudit:", err)
		os.Exit(2)
	}
	countJSRefs(filepath.Join(*root, "internal/webchat/web/app.js"), fields)

	sort.Slice(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name })
	dead := 0
	fmt.Printf("%-24s %-28s %5s %5s  %s\n", "字段", "JSON/UI key", "Go", "JS", "状态")
	for _, f := range fields {
		status := "ok"
		switch {
		case f.Skip != "":
			status = "skip"
		case f.GoRefs == 0 && f.JSRefs == 0:
			status = "DEAD"
			dead++
		}
		fmt.Printf("%-24s %-28s %5d %5d  %s\n", f.Name, strings.Join(f.Keys, ","), f.GoRefs, f.JSRefs, status)
	}
	fmt.Printf("\n共 %d 个字段，%d 个无消费者。\n", len(fields), dead)
	if *strict && dead > 0 {
		os.Exit(1)
	}
}

// configFields 从 Config 结构体提取带 json tag 的字段。
func configFields(path string) ([]*field, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return nil, err
	}
	var out []*field
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "Config" {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, fd := range st.Fields.List {
				if len(fd.Names) == 0 || fd.Tag == nil {
					continue
				}
				tag := reflect.StructTag(strings.Trim(fd.Tag.Value, "`")).Get("json")
				key := strings.Split(tag, ",")[0]
				if key == "" || key == "-" {
					continue
				}
				out = append(out, &field{Name: fd.Names[0].Name, Keys: []string{key}})
			}
		}
	}
	return out, nil
}

// addSettingsKeys 把设置页的 UI key 也挂到字段上：配置 JSON key 与界面 key
// 不一定相同（例如 Config.ShowInsp 的配置键是 show_insp，界面键是 show_inspector）。
func addSettingsKeys(path string, fields []*field) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	byName := make(map[string]*field, len(fields))
	for _, f := range fields {
		byName[f.Name] = f
	}
	add := func(name, key string) {
		f := byName[name]
		if f == nil || key == "" {
			return
		}
		for _, k := range f.Keys {
			if k == key {
				return
			}
		}
		f.Keys = append(f.Keys, key)
	}
	// settingsView: "show_inspector": cfg.ShowInsp
	viewRe := regexp.MustCompile(`"([a-z0-9_]+)"\s*:\s*cfg\.([A-Z]\w*)`)
	for _, m := range viewRe.FindAllStringSubmatch(string(data), -1) {
		add(m[2], m[1])
	}
	// 表单字段赋值: cfg.ShowInsp = f.ShowInspector，再找表单结构体的 json tag。
	assignRe := regexp.MustCompile(`cfg\.([A-Z]\w*)\s*=\s*f\.([A-Z]\w*)`)
	formTagRe := regexp.MustCompile(`(?m)^\s*([A-Z]\w*)\s+[^` + "`" + `\n]+` + "`" + `json:"([a-z0-9_]+)`)
	tags := map[string]string{}
	for _, m := range formTagRe.FindAllStringSubmatch(string(data), -1) {
		tags[m[1]] = m[2]
	}
	for _, m := range assignRe.FindAllStringSubmatch(string(data), -1) {
		if key := tags[m[2]]; key != "" {
			add(m[1], key)
		}
	}
}

// countGoRefs 统计排除管道后的 X.Field 选择子。
func countGoRefs(root string, fields []*field) error {
	byName := make(map[string]*field, len(fields))
	for _, f := range fields {
		byName[f.Name] = f
	}
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "third_party", "dist", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		if excludedGoFiles[filepath.ToSlash(rel)] {
			return nil
		}
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if fd := byName[sel.Sel.Name]; fd != nil {
					fd.GoRefs++
				}
			}
			return true
		})
		return nil
	})
}

// countJSRefs 统计 app.js 里的 snake_case 引用，排除设置页的读写管道。
func countJSRefs(path string, fields []*field) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	assignRe := regexp.MustCompile(`appSettings\.\w+\s*=`)
	// Go 的 regexp 不支持负向前瞻，手动排除 == / === 比较。
	isAssign := func(line string) bool {
		for _, loc := range assignRe.FindAllStringIndex(line, -1) {
			if loc[1] < len(line) && line[loc[1]] == '=' {
				continue
			}
			return true
		}
		return false
	}
	hasKey := func(line string, f *field) bool {
		for _, k := range f.Keys {
			if strings.Contains(line, k) {
				return true
			}
		}
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		// 设置页管道：开关行、引擎 key 列表、appSettings 赋值，
		// 以及同时出现大量字段的映射行（SETTINGS / 标签 / case 'look'）。
		if strings.Contains(line, "ENGINE_SETTING_KEYS") ||
			strings.Contains(line, "switchRowHTML(") ||
			isAssign(line) {
			continue
		}
		hits := 0
		for _, f := range fields {
			if hasKey(line, f) {
				hits++
			}
		}
		if hits >= 5 {
			continue
		}
		for _, f := range fields {
			if hasKey(line, f) {
				f.JSRefs++
			}
		}
	}
}
