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
	orig := "https://github.com/owner/repo/releases/download/v1/x.exe"
	want := make([]string, 0, len(GitHubMirrorPrefixes)+1)
	for _, p := range GitHubMirrorPrefixes {
		want = append(want, p+orig)
	}
	want = append(want, orig)
	if got := GitHubMirrorCandidates(orig); !reflect.DeepEqual(got, want) {
		t.Errorf("GitHub 地址候选顺序错误：\n got=%v\nwant=%v", got, want)
	}

	firstMirror := GitHubMirrorPrefix + orig
	got := GitHubMirrorCandidates(firstMirror)
	if len(got) != len(want) || got[0] != firstMirror || got[len(got)-1] != orig {
		t.Errorf("镜像地址应保留自身并回落其余候选：%v", got)
	}

	// API 地址把实测可用的 gh-proxy.com 放在最前；原始地址始终最后。
	api := "https://api.github.com/repos/owner/repo/releases/latest"
	apiGot := GitHubMirrorCandidates(api)
	if apiGot[0] != "https://gh-proxy.com/"+api || apiGot[len(apiGot)-1] != api {
		t.Errorf("API 候选顺序错误：%v", apiGot)
	}
	for i := 1; i < len(apiGot)-1; i++ {
		if apiGot[i] == "https://gh-proxy.com/"+api {
			t.Errorf("gh-proxy 不应重复出现：%v", apiGot)
		}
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
