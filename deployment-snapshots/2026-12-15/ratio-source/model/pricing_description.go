package model

import (
	"fmt"
	"strings"
)

func videoPriceDescription(description string, pricing *VideoPricing) string {
	lines := strings.Split(description, "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "Gway | ") {
			continue
		}
		prices := make([]string, 0, len(pricing.Prices))
		for _, tier := range pricing.Prices {
			price := tier.PricePerSecond + tier.PricePerRequest
			prices = append(prices, fmt.Sprintf("%s: USD %.2f per %s", tier.Resolution, price, pricing.Unit))
		}
		lines[i] = "Gway | " + strings.Join(prices, "; ")
	}
	return strings.Join(lines, "\n")
}
