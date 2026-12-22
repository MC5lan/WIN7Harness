package core

import "strings"

// GitHubMirrorPrefix 是 GitHub 资源的镜像站前缀（前缀代理形式）。
const GitHubMirrorPrefix = "https://gh-proxy.com/"

var githubMirrorHosts = []string{"github.com/", "raw.githubusercontent.com/", "api.github.com/"}

// isGitHubURL 判断是否为可交给镜像站代理的 GitHub https 地址。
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

// GitHubMirrorURL 把 GitHub 原始 https 地址映射为镜像站地址；
// 非 GitHub 地址或已经是镜像地址时返回空，避免把私有地址发送给镜像站。
func GitHubMirrorURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(strings.ToLower(raw), strings.ToLower(GitHubMirrorPrefix)) {
		return ""
	}
	if !isGitHubURL(raw) {
		return ""
	}
	return GitHubMirrorPrefix + raw
}

// GitHubMirrorCandidates 返回按“镜像优先、直连兜底”排好序的候选地址。
// 已带镜像前缀的 GitHub 地址返回 [镜像地址, 原始 GitHub 地址]；其它地址只返回自身。
func GitHubMirrorCandidates(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	lower := strings.ToLower(raw)
	prefix := strings.ToLower(GitHubMirrorPrefix)
	if strings.HasPrefix(lower, prefix) {
		orig := strings.TrimSpace(raw[len(prefix):])
		if isGitHubURL(orig) && !strings.EqualFold(orig, raw) {
			return []string{raw, orig}
		}
		return []string{raw}
	}
	if mirror := GitHubMirrorURL(raw); mirror != "" {
		return []string{mirror, raw}
	}
	return []string{raw}
}
