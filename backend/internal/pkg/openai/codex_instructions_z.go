package openai

import (
	_ "embed"
	"strings"
)

// instructionsGPT55_0_163 is the base prompt captured from the official
// codex-cli 0.163.0 golden. Used only by the stable-profile synthesizer.
//
//go:embed instructions_gpt5_5_0_163.txt
var instructionsGPT55_0_163 string

// CodexStableGPT55Instructions returns the 0.163.0 GPT-5.5 base prompt.
func CodexStableGPT55Instructions() string {
	return strings.TrimSpace(instructionsGPT55_0_163)
}
