package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunGrepCapsMaxResults(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 0; i < 1500; i++ {
		b.WriteString("hit line\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "many.txt"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := runGrep(&Context{WorkDir: dir}, map[string]interface{}{
		"pattern": "hit", "max_results": 100000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(res.Output, "hit line"); n > 1000 {
		t.Fatalf("max_results 未封顶：返回 %d 条", n)
	}
}

func TestRunGrepSkipsSymlinkFiles(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("SECRET_TOKEN\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("当前环境不能创建符号链接：%v", err)
	}
	res, err := runGrep(&Context{WorkDir: dir}, map[string]interface{}{"pattern": "SECRET"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "SECRET_TOKEN") {
		t.Fatalf("grep 跟随了工作区外的符号链接：%s", res.Output)
	}
}
