package plugin

import (
	"strings"
	"testing"

	"win7harness/internal/core"
)

func validManifestJSON() string {
	return `{
  "schema_version": 1,
  "id": "demo-plugin",
  "name": "Demo Plugin",
  "version": "1.2.3",
  "description": "demo",
  "author": "tester",
  "api_version": 1,
  "min_app_version": "3.7.0",
  "permissions": ["process.exec", "fs.read"],
  "mcp": {"command": "node", "args": ["server.js"], "env": ["DEMO=1"]},
  "tags": ["demo"]
}`
}

func TestParseManifestValid(t *testing.T) {
	m, err := ParseManifest([]byte(validManifestJSON()))
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if m.ID != "demo-plugin" || m.Version != "1.2.3" || len(m.Permissions) != 2 {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	spec := m.ToMCPServer()
	if spec.Name != "plugin_demo-plugin" || spec.Command != "node" || !spec.Enabled {
		t.Fatalf("unexpected spec: %+v", spec)
	}
}

func TestParseManifestRejectsUnknownField(t *testing.T) {
	bad := strings.Replace(validManifestJSON(), `"tags": ["demo"]`, `"tags": ["demo"], "extra": true`, 1)
	if _, err := ParseManifest([]byte(bad)); err == nil {
		t.Fatal("未知字段应被拒绝")
	}
}

func TestParseManifestRejectsBadID(t *testing.T) {
	bad := strings.Replace(validManifestJSON(), `"demo-plugin"`, `"Demo Plugin"`, 1)
	if _, err := ParseManifest([]byte(bad)); err == nil {
		t.Fatal("非法 id 应被拒绝")
	}
}

func TestParseManifestRejectsBadVersion(t *testing.T) {
	bad := strings.Replace(validManifestJSON(), `"version": "1.2.3"`, `"version": "one"`, 1)
	if _, err := ParseManifest([]byte(bad)); err == nil {
		t.Fatal("非法版本应被拒绝")
	}
}

func TestParseManifestRejectsMinAppTooHigh(t *testing.T) {
	bad := strings.Replace(validManifestJSON(), `"min_app_version": "3.7.0"`, `"min_app_version": "99.0.0"`, 1)
	_, err := ParseManifest([]byte(bad))
	if err == nil || !strings.Contains(err.Error(), "要求 WIN7 Harness") {
		t.Fatalf("应拒绝过高 min_app_version，got %v", err)
	}
}

func TestParseManifestRejectsUnknownPermission(t *testing.T) {
	bad := strings.Replace(validManifestJSON(), `"process.exec"`, `"root"`, 1)
	if _, err := ParseManifest([]byte(bad)); err == nil {
		t.Fatal("未知权限应被拒绝")
	}
}

func TestValidateRejectsPathEscape(t *testing.T) {
	dir := t.TempDir()
	bad := strings.Replace(validManifestJSON(), `"command": "node"`, `"command": "../evil.exe"`, 1)
	m, err := ParseManifest([]byte(bad))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := m.Validate(dir); err == nil {
		t.Fatal("相对命令逃逸应被拒绝")
	}
}

func TestValidateRejectsCwdEscape(t *testing.T) {
	dir := t.TempDir()
	bad := strings.Replace(validManifestJSON(), `"mcp": {"command": "node", "args": ["server.js"], "env": ["DEMO=1"]}`,
		`"mcp": {"command": "node", "args": ["server.js"], "cwd": "../..", "env": ["DEMO=1"]}`, 1)
	m, err := ParseManifest([]byte(bad))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := m.Validate(dir); err == nil {
		t.Fatal("cwd 逃逸应被拒绝")
	}
}

func TestValidateRejectsAbsoluteCommand(t *testing.T) {
	bad := strings.Replace(validManifestJSON(), `"command": "node"`, `"command": "C:\\\\Windows\\\\system32\\\\cmd.exe"`, 1)
	if _, err := ParseManifest([]byte(bad)); err == nil {
		t.Fatal("绝对路径命令应被拒绝")
	}
}

func TestValidateRejectsForbiddenEnv(t *testing.T) {
	bad := strings.Replace(validManifestJSON(), `"env": ["DEMO=1"]`, `"env": ["PATH=C:\\evil"]`, 1)
	if _, err := ParseManifest([]byte(bad)); err == nil {
		t.Fatal("覆盖 PATH 应被拒绝")
	}
}

func TestPermissionLabel(t *testing.T) {
	if PermissionLabel("fs.write") == "fs.write" {
		t.Fatal("权限应有中文说明")
	}
}

func TestManifestAcceptsCurrentVersionMinimum(t *testing.T) {
	// 防止 core.Version 升级后默认示例失效。
	bad := strings.Replace(validManifestJSON(), `"min_app_version": "3.7.0"`,
		`"min_app_version": "`+core.Version+`"`, 1)
	if _, err := ParseManifest([]byte(bad)); err != nil {
		t.Fatalf("当前版本应被接受：%v", err)
	}
}
