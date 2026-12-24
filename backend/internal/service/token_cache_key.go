package service

import "strconv"

// OpenAITokenCacheKey 生成 OpenAI OAuth 账号的缓存键
// 格式: "openai:account:{account_id}"（SIWC 模式隔离为 ":siwc" 避免切换通道串票）
func OpenAITokenCacheKey(account *Account) string {
	if account != nil && account.IsOpenAISIWC() {
		return "openai:account:" + strconv.FormatInt(account.ID, 10) + ":siwc"
	}
	return "openai:account:" + strconv.FormatInt(account.ID, 10)
}

// ClaudeTokenCacheKey 生成 Claude (Anthropic) OAuth 账号的缓存键
// 格式: "claude:account:{account_id}"
func ClaudeTokenCacheKey(account *Account) string {
	return "claude:account:" + strconv.FormatInt(account.ID, 10)
}
