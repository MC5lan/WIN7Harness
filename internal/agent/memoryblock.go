package agent

import (
	"strings"

	"win7harness/internal/core"
)

// memoryBlock 把用户级与项目级长期记忆注入系统提示。
// 只取最近若干条并限制总长度：记忆会一直长，全量注入早晚把上下文吃光。
// 即使暂时没有条目也给出简短用法，让模型知道可以用 memory_save 持久化偏好/事实。
func memoryBlock(workDir string) string {
	userLimit, userChars := 6, 1000
	projLimit, projChars := 8, 1200
	if core.LowMemory() {
		userLimit, userChars = 4, 500
		projLimit, projChars = 4, 500
	}
	userDigest := core.UserMemoryDigest(userLimit, userChars)
	projDigest := core.MemoryDigest(workDir, projLimit, projChars)

	var b strings.Builder
	b.WriteString("\n\n## 长期记忆（模型在过去任务中写下的笔记：可能过时或与现状不符，先验证再采信）\n")
	if userDigest != "" {
		b.WriteString("### 用户级记忆（跨会话/跨工作区共享）\n")
		b.WriteString(userDigest)
		b.WriteString("\n")
	}
	if projDigest != "" {
		b.WriteString("### 项目记忆（当前工作区）\n")
		b.WriteString(projDigest)
		b.WriteString("\n")
	}
	if userDigest == "" && projDigest == "" {
		b.WriteString("目前还没有保存任何长期记忆。用户明确要求记住偏好、约定或跨项目事实时，可用 memory_save 并设 scope=user；本项目内反复用到的事实用 scope=project（默认）。不要保存一次性临时信息或密钥/密码/令牌。\n")
		return b.String()
	}
	b.WriteString("\n记忆规则：用户偏好/跨项目事实用 memory_save(scope=user)；本项目事实用 memory_save(scope=project，默认)；检索用 memory_search（默认查全部，也可指定 scope）。与代码、命令结果冲突时以现状为准，不要在回答里重复罗列全部记忆；不要保存密钥、口令等敏感信息。")
	return b.String()
}
