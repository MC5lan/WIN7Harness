package core

import "strings"

// GitHubMirrorPrefix 是首选的 GitHub 镜像站前缀（前缀代理形式）。
// 候选域名来自 github.akams.cn 的可用代理列表；大文件实测明显快于 gh-proxy.com。
const GitHubMirrorPrefix = "https://github.tbap.top/"

// GitHubMirrorPrefixes 是镜像站前缀优先级列表；客户端按顺序尝试，最后回退原始 GitHub 地址。
var GitHubMirrorPrefixes = []string{
	GitHubMirrorPrefix,
	"https://gh.dpik.top/",
	"https://github-proxy.memory-echoes.cn/",
	"https://gh-proxy.com/",
}

var githubMirrorHosts = []string{"github.com/", "raw.githubusercontent.com/", "api.github.com/"}

func isGitHubURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if !strings.HasPrefix(lower, "https://") {
		return false
	}
	rest := lower[len("https://"):]
	for _, host := range githubMirrorHosts {
		if strings.HasPrefix(rest, host) {
			return true
		}
	}
	return false
}

// mirrorOrderFor 返回某个 GitHub 地址的镜像前缀尝试顺序。
// api.github.com 经部分共享出口前缀代理会触发匿名 API 限流，先走实测可用的 gh-proxy.com。
func mirrorOrderFor(raw string) []string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "https://api.github.com/") {
		ordered := make([]string, 0, len(GitHubMirrorPrefixes))
		ordered = append(ordered, "https://gh-proxy.com/")
		for _, p := range GitHubMirrorPrefixes {
			if !strings.EqualFold(p, ordered[0]) {
				ordered = append(ordered, p)
			}
		}
		return ordered
	}
	return GitHubMirrorPrefixes
}

// GitHubMirrorURL 把 GitHub 原始 https 地址映射为首选镜像站地址；
// 非 GitHub 地址或已经是镜像地址时返回空，避免把私有地址发送给镜像站。
func GitHubMirrorURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || mirrorPrefixOf(raw) != "" {
		return ""
	}
	if !isGitHubURL(raw) {
		return ""
	}
	return GitHubMirrorPrefix + raw
}

func mirrorPrefixOf(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	for _, p := range GitHubMirrorPrefixes {
		if strings.HasPrefix(lower, strings.ToLower(p)) {
			return p
		}
	}
	return ""
}

// GitHubMirrorCandidates 返回按“多镜像优先、GitHub 直连兜底”排好序的候选地址。
// 已带镜像前缀的 GitHub 地址返回 [该镜像, 其余镜像..., 原始 GitHub 地址]；
// 其它地址（含私有源）只返回自身。
func GitHubMirrorCandidates(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if pref := mirrorPrefixOf(raw); pref != "" {
		orig := strings.TrimSpace(raw[len(pref):])
		if isGitHubURL(orig) {
			out := []string{raw}
			for _, p := range mirrorOrderFor(orig) {
				if strings.EqualFold(p, pref) {
					continue
				}
				out = append(out, p+orig)
			}
			out = append(out, orig)
			return out
		}
		return []string{raw}
	}
	if isGitHubURL(raw) {
		out := make([]string, 0, len(GitHubMirrorPrefixes)+1)
		for _, p := range mirrorOrderFor(raw) {
			out = append(out, p+raw)
		}
		return append(out, raw)
	}
	return []string{raw}
}
