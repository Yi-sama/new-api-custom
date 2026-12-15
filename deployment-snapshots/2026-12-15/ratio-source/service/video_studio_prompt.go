package service

// VideoStudioPromptLimit advertises only limits confirmed for the active route.
func VideoStudioPromptLimit(name, kind string) int {
	if kind == "video" && name == "happywan" {
		return 5000
	}
	return 0
}
