package service

import "github.com/QuantumNous/new-api/yisama/studio"

// VideoStudioPromptLimit advertises only limits confirmed for the active route.
func VideoStudioPromptLimit(name, kind string) int {
	return studio.PromptLimit(name, kind)
}
