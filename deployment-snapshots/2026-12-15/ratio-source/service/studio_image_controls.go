package service

import (
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/constant"
)

// StudioImageNativeFields describes only the verified OSODM channel/model
// contracts. Callers must independently enforce Studio identity/authorization.
func StudioImageNativeFields(channelType, channelID int, baseURL, modelName string) []string {
	if channelType != constant.ChannelTypeOpenAI {
		return nil
	}
	u, err := url.Parse(baseURL)
	if err != nil || !strings.EqualFold(u.Hostname(), "api.osodm.com") {
		return nil
	}
	switch channelID {
	case 85:
		switch modelName {
		case "grok-imagine-image", "grok-imagine-image-2.0", "grok-imagine-image-2.0-\u6587\u751f":
			return []string{"aspect_ratio", "resolution"}
		}
	case 64:
		if modelName == "seedream-5.0-pro" || modelName == "seedream-5.5" {
			return []string{"resolution"}
		}
	case 65:
		switch modelName {
		case "gemini-3-pro-image-preview", "gemini-3.1-flash-image-preview", "gemini-nano-banana-3", "nano-banana-2.1":
			return []string{"resolution"}
		}
	}
	return nil
}
