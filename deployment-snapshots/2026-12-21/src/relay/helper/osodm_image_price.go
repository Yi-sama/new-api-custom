package helper

import (
	"fmt"
	"strings"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func osodmImagePrice(c *gin.Context, info *relaycommon.RelayInfo, base float64) (float64, error) {
	if info.ChannelMeta == nil || info.ChannelBaseUrl != "https://api.osodm.com" ||
		(info.ChannelId != 64 && info.ChannelId != 65 && info.ChannelId != 66 && info.ChannelId != 85) {
		return base, nil
	}
	price4K, configured := ratio_setting.GetRawModelPrice(info.OriginModelName+"-4K", false)
	if !configured {
		return base, nil
	}
	input, err := ResolveIncomingBillingExprRequestInput(c, info, true)
	if err != nil {
		return 0, fmt.Errorf("read OSODM image billing request: %w", err)
	}
	if osodmImageIs4K(input.Body) {
		return price4K, nil
	}
	if request, ok := info.Request.(*dto.ImageRequest); ok {
		if strings.EqualFold(request.Size, "4k") {
			return price4K, nil
		}
		if value := request.Extra["resolution"]; strings.EqualFold(strings.Trim(string(value), `"`), "4k") {
			return price4K, nil
		}
	}
	return base, nil
}

func osodmImageIs4K(body []byte) bool {
	// These are request fields, not the upstream's internal banana_image_resolution fact.
	for _, path := range []string{
		"resolution", "image_size", "imageSize", "size",
		"generationConfig.imageConfig.imageSize",
		"generation_config.image_config.image_size",
		"imageConfig.imageSize",
	} {
		value := gjson.GetBytes(body, path).String()
		if value == "" || strings.EqualFold(value, "auto") {
			continue
		}
		// Explicit resolution wins over a conflicting size field.
		return strings.EqualFold(value, "4k")
	}
	return false
}
