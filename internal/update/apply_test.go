package update

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"win7harness/internal/core"
)

func TestApplyScriptRollback(t *testing.T) {
	s := ApplyScript(`C:\tools\harness.exe`, `C:\tools\updates\new.exe`, true)
	for _, want := range []string{
		`set "TARGET=C:\tools\harness.exe"`,
		`set "NEW=C:\tools\updates\new.exe"`,
		`set "OLD=%TARGET%.old"`,
		`set "HEALTH=`,
		`set /a TRIES+=1`,
		`:health`,
		`:healthfail`,
		`taskkill /f /im "%NAME%"`,
		`:rollback`,
		`:giveup`,
		`start "" "%TARGET%"`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("脚本缺少关键片段 %q\n%s", want, s)
		}
	}
	healthy := strings.Index(s, ":healthy")
	healthfail := strings.Index(s, ":healthfail")
	if healthy < 0 || healthfail < 0 || healthy > healthfail {
		t.Fatalf("脚本缺少 :healthy/:healthfail 顺序\n%s", s)
	}
	if between := s[healthy:healthfail]; !strings.Contains(between, "goto update_ok") {
		t.Fatalf(":healthy 未跳出到 :update_ok，会落入回滚分支：\n%s", between)
	}
	if !strings.Contains(s, ":update_ok") {
		t.Fatalf("脚本缺少 :update_ok 成功分支\n%s", s)
	}
	if s2 := ApplyScript("a.exe", "b.exe", false); strings.Contains(s2, `start "" "%TARGET%"`) {
		t.Fatal("relaunch=false 时不应启动新进程")
	}
}

func TestWriteApplyScriptAndCleanup(t *testing.T) {
	dir := t.TempDir()
	p, err := WriteApplyScript(dir, "@echo off\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p) != dir {
		t.Fatalf("脚本应写在指定目录，实际 %s", p)
	}
	if st, err := os.Stat(p); err != nil || st.Size() == 0 {
		t.Fatal("脚本文件应存在且非空")
	}
}

func TestMarkUpdateHealthy(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WIN7HARNESS_HOME", dir)
	if err := MarkUpdateHealthy(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(UpdateHealthPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), core.Version) {
		t.Fatalf("健康标记缺少版本号：%q", b)
	}
}

func TestExeArchRejectsBadFile(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.exe")
	if err := os.WriteFile(bad, []byte("not a pe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ExeArch(bad); err == nil {
		t.Fatal("非 PE 文件应报错，不能当成 unknown 放行")
	}
}
