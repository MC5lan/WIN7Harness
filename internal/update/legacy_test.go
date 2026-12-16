package update

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLegacyCandidateRules(t *testing.T) {
	cases := []struct {
		current, candidate string
		want               bool
	}{
		{"1.0.0", "3.8.0", true},
		{"1.0.1", "3.9.0", true},
		{"3.7.0", "3.8.0", false}, // 老客户端必须能收到迁移更新
		{"1.0.0", "1.0.1", false},
		{"1.0.0", "2.0.0", false}, // 未来的 2.x 不是旧版本线
		{"2.0.0", "3.0.0", false}, // 规则只在 1.x 生效
	}
	for _, tc := range cases {
		if got := IsLegacyCandidate(tc.current, tc.candidate); got != tc.want {
			t.Errorf("IsLegacyCandidate(%q,%q)=%v want %v", tc.current, tc.candidate, got, tc.want)
		}
	}
}

func TestCheckUpdateIgnoresLegacyLine(t *testing.T) {
	manifest := func(version string) []byte {
		b, err := json.Marshal(UpdateManifest{
			Version: version,
			Files: map[string]UpdateFile{
				"amd64": {URL: "https://example.com/WIN7Harness-amd64.exe", SHA256: strings.Repeat("a", 64)},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	fetch := func(string) ([]byte, error) { return manifest("3.8.0"), nil }

	// 1.0.0 客户端忽略 3.x 迁移影子版本。
	if _, newer, err := CheckUpdate("1.0.0", "http://example.com/latest.json", fetch); err != nil || newer {
		t.Fatalf("1.0.0 不应接受 3.x：newer=%v err=%v", newer, err)
	}
	// 仍停在 3.x 的老客户端必须能收到。
	if _, newer, err := CheckUpdate("3.7.0", "http://example.com/latest.json", fetch); err != nil || !newer {
		t.Fatalf("3.7.0 应接受 3.x：newer=%v err=%v", newer, err)
	}
	// 1.x 正常升级不受影响。
	fetch = func(string) ([]byte, error) { return manifest("1.0.1"), nil }
	if _, newer, err := CheckUpdate("1.0.0", "http://example.com/latest.json", fetch); err != nil || !newer {
		t.Fatalf("1.0.0 应接受 1.0.1：newer=%v err=%v", newer, err)
	}
}
