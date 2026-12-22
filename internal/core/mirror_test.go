package core

import (
	"reflect"
	"testing"
)

func TestGitHubMirrorURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://github.com/MC5lan/WIN7Harness/releases/download/v1.0.0/a.exe", GitHubMirrorPrefix + "https://github.com/MC5lan/WIN7Harness/releases/download/v1.0.0/a.exe"},
		{"https://raw.githubusercontent.com/owner/repo/main/index.json", GitHubMirrorPrefix + "https://raw.githubusercontent.com/owner/repo/main/index.json"},
		{"https://api.github.com/repos/MC5lan/WIN7Harness/releases/latest", GitHubMirrorPrefix + "https://api.github.com/repos/MC5lan/WIN7Harness/releases/latest"},
		{"https://example.com/a.exe", ""},
		{"http://github.com/owner/repo", ""},
		{"https://github.com.evil.com/owner/repo", ""},
		{"", ""},
		// 已带镜像前缀不再二次包裹。
		{GitHubMirrorPrefix + "https://github.com/owner/repo/x.zip", ""},
	}
	for _, c := range cases {
		if got := GitHubMirrorURL(c.in); got != c.want {
			t.Errorf("GitHubMirrorURL(%q)=%q, want %q", c.in, got, c.want)
		}
	}
}

func TestGitHubMirrorCandidates(t *testing.T) {
	mirror := GitHubMirrorPrefix + "https://github.com/owner/repo/releases/download/v1/x.exe"
	if got := GitHubMirrorCandidates("https://github.com/owner/repo/releases/download/v1/x.exe"); !reflect.DeepEqual(got, []string{
		mirror,
		"https://github.com/owner/repo/releases/download/v1/x.exe",
	}) {
		t.Errorf("GitHub 地址候选顺序错误：%v", got)
	}
	if got := GitHubMirrorCandidates(mirror); !reflect.DeepEqual(got, []string{
		mirror,
		"https://github.com/owner/repo/releases/download/v1/x.exe",
	}) {
		t.Errorf("镜像地址应回落原始地址：%v", got)
	}
	for _, u := range []string{"https://example.com/x.exe", "http://github.com/x", ""} {
		if got := GitHubMirrorCandidates(u); u == "" {
			if got != nil {
				t.Errorf("空地址候选=%v", got)
			}
		} else if !reflect.DeepEqual(got, []string{u}) {
			t.Errorf("非 GitHub 地址 %q 候选=%v", u, got)
		}
	}
}
