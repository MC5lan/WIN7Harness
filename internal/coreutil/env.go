package coreutil

import (
	"os"
	"strings"
)

// secretEnvNames 是即使名字里没有通用关键词、也必须从子进程环境里移除的变量。
var secretEnvNames = map[string]bool{
	"DOCKER_AUTH_CONFIG": true,
	"NPM_CONFIG__AUTH":   true,
	"YARN_NPM_AUTH":      true,
}

// secretEnvParts 用名字片段识别凭据变量（大小写不敏感）。
// 刻意不匹配单独的 "AUTH"，否则会误伤 GIT_AUTHOR_NAME / SSH_AUTH_SOCK。
var secretEnvParts = []string{
	"TOKEN",
	"SECRET",
	"PASSWORD",
	"PASSWD",
	"API_KEY",
	"APIKEY",
	"ACCESS_KEY",
	"PRIVATE_KEY",
	"_KEY",
	"_PAT",
	"CREDENTIAL",
	"COOKIE",
	"AUTHORIZATION",
	"SESSION_KEY",
}

// ChildEnv 返回给项目子进程的环境变量：保留 PATH/临时目录/代理/工具链等
// 正常运行所需变量，移除模型 Key、GitHub Token、云凭据等敏感变量。
//
// 这不是完整沙箱，但能阻止“项目里的 npm test / go generate / LSP server
// 顺手把 Harness 自己的 API Key 打出来”这一类最常见的凭据外泄。
func ChildEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env))
	for _, kv := range env {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		upper := strings.ToUpper(key)
		if secretEnvNames[upper] || looksSecretEnvName(upper) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func looksSecretEnvName(upper string) bool {
	for _, part := range secretEnvParts {
		if strings.Contains(upper, part) {
			return true
		}
	}
	return false
}
