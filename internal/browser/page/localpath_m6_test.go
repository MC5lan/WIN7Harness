package page

import (
	"os"
	"path/filepath"
	"testing"

	"win7harness/internal/browser/core"
)

func TestM6LocalFileActionsMappingAndReadOnly(t *testing.T) {
	for _, tc := range []struct {
		action core.LocalFileAction
		read   bool
		write  bool
	}{
		{core.LocalFileTrace, false, true},
		{core.LocalFileVideo, false, true},
		{core.LocalFileVisualBaseline, true, true},
		{core.LocalFileVisualDiff, false, true},
	} {
		if !tc.action.Valid() {
			t.Fatalf("M6 动作 %q 应有效", tc.action)
		}
		if got := validLocalActionAccess(tc.action, core.LocalFileRead); got != tc.read {
			t.Fatalf("%s read access=%v，期望 %v", tc.action, got, tc.read)
		}
		if got := validLocalActionAccess(tc.action, core.LocalFileWrite); got != tc.write {
			t.Fatalf("%s write access=%v，期望 %v", tc.action, got, tc.write)
		}
	}
	for _, tc := range []struct {
		kind   core.ArtifactKind
		action core.LocalFileAction
	}{
		{core.ArtifactTrace, core.LocalFileTrace},
		{core.ArtifactVideo, core.LocalFileVideo},
		{core.ArtifactBaseline, core.LocalFileVisualBaseline},
		{core.ArtifactDiff, core.LocalFileVisualDiff},
	} {
		got, ok := artifactKindAction(tc.kind)
		if !ok || got != tc.action {
			t.Fatalf("artifactKindAction(%s)=%q/%v，期望 %q", tc.kind, got, ok, tc.action)
		}
	}

	root := normalizeExistingPathTree(t.TempDir())
	roEngine := newProtoEngine(core.EngineOptions{ReadOnly: true, AllowedLocalPaths: []string{root}}.Normalize(), m6AllCaps())
	for _, action := range []core.LocalFileAction{core.LocalFileTrace, core.LocalFileVideo, core.LocalFileVisualDiff} {
		if _, err := roEngine.localPathDecision(action, core.LocalFileWrite, filepath.Join(root, "out.bin")); !core.IsCode(err, core.CodeReadOnly) {
			t.Fatalf("只读引擎 %s 写应 read_only：%v", action, err)
		}
	}
	for _, access := range []core.LocalFileAccess{core.LocalFileRead, core.LocalFileWrite} {
		if _, err := roEngine.localPathDecision(core.LocalFileVisualBaseline, access, filepath.Join(root, "base.png")); !core.IsCode(err, core.CodeReadOnly) {
			t.Fatalf("只读引擎 visual_baseline %s 应 read_only：%v", access, err)
		}
	}
	// 动作与访问方向不匹配（如 trace 读）在只读判断前拒绝；交互引擎下白名单外同样拒绝。
	inEngine := newProtoEngine(core.EngineOptions{AllowedLocalPaths: []string{root}}.Normalize(), m6AllCaps())
	if _, err := inEngine.localPathDecision(core.LocalFileTrace, core.LocalFileRead, filepath.Join(root, "trace.zip")); err == nil || core.IsCode(err, core.CodePathNotAllowed) == false {
		t.Fatalf("错误访问方向应被拒绝：%v", err)
	}
	outside := filepath.Join(normalizeExistingPathTree(t.TempDir()), "outside.zip")
	if _, err := inEngine.localPathDecision(core.LocalFileTrace, core.LocalFileWrite, outside); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("白名单外 trace 应 path_not_allowed：%v", err)
	}
	// 失败产物保留目录仍禁止用户 M6 产物写入。
	failureRoot := filepath.Join(root, "failures")
	eng := newProtoEngine(core.EngineOptions{AllowedLocalPaths: []string{root}, ArtifactsDir: failureRoot}.Normalize(), m6AllCaps())
	if _, err := eng.localPathDecision(core.LocalFileVideo, core.LocalFileWrite, filepath.Join(failureRoot, "video.zip")); !core.IsCode(err, core.CodePathNotAllowed) {
		t.Fatalf("用户 video 写入失败产物目录应 path_not_allowed：%v", err)
	}
	if _, err := os.Stat(failureRoot); !os.IsNotExist(err) {
		t.Fatalf("路径判定不应创建目录：%v", err)
	}
}
