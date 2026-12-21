package service

import (
	"regexp"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
)

// sub2api-z: openai_local_time_rewrite 所需极简辅助方法（独立文件，保持原版文件最小侵入）

var gptChatModelID = regexp.MustCompile(`^gpt-[1-9][0-9]*(\.[0-9]+)*o?(-[a-z0-9]+)*$`)

func isCanonicalGPTChatModel(model string) bool {
	if len(model) > 256 || !strings.HasPrefix(model, "gpt-") || !isOfficialOpenAICodexCatalogModel(model) {
		return false
	}
	if gptChatModelID.MatchString(model) {
		return true
	}
	entry, ok := openai.CodexCatalogModelForSlug(model)
	return ok && entry.Slug == model
}

// codexInputCarriesBaseInstructions reports whether input carries Codex >= 0.162
// native base_instructions metadata inside a developer message.
func codexInputCarriesBaseInstructions(body []byte) bool {
	found := false
	gjson.GetBytes(body, "input").ForEach(func(_, item gjson.Result) bool {
		if item.Get("role").String() != "developer" {
			return true
		}
		item.Get("internal_chat_message_metadata_passthrough.content_item_kinds").ForEach(func(_, kind gjson.Result) bool {
			if kind.String() == "model.base_instructions" {
				found = true
				return false
			}
			return true
		})
		return !found
	})
	return found
}
