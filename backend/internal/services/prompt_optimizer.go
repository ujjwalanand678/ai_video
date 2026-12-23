package services

import "strings"

// PromptOptimizer normalizes user prompts before sending them to a provider.
// It deliberately avoids injecting random styles/cameras (e.g. "anime" or
// "cyberpunk") that contradict realistic motion or lip-sync instructions.
type PromptOptimizer struct{}

func NewPromptOptimizer() *PromptOptimizer {
	return &PromptOptimizer{}
}

// Optimize trims whitespace while preserving the user's intent verbatim.
func (o *PromptOptimizer) Optimize(prompt string) string {
	return strings.TrimSpace(prompt)
}
