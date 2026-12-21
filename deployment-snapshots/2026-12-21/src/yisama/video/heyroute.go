package video

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func IsHeyRoute(baseURL string) bool {
	u, err := url.Parse(baseURL)
	return err == nil && (u.Hostname() == "heyroute.ai" || u.Hostname() == "cn.heyroute.ai")
}

type HeyRouteSelection struct {
	Selection
	Prompt   string
	PriceKey string
}

func NormalizeHeyRoute(fields map[string]any, maxTaskSeconds int) (HeyRouteSelection, error) {
	modelName, _ := fields["model"].(string)
	prompt, _ := fields["prompt"].(string)
	if strings.TrimSpace(prompt) == "" {
		return HeyRouteSelection{}, fmt.Errorf("prompt is required")
	}

	minSeconds, maxSeconds, defaultSeconds := 4, 15, 4
	defaultResolution := ""
	switch modelName {
	case "grok-video":
		minSeconds, defaultSeconds = 6, 0
	case "grok-imagine-video", "grok-imagine-video-1.5":
		minSeconds, defaultSeconds, defaultResolution = 1, 8, "480p"
	case "minimax-h3-original-768p", "minimax-h3-original-1080p", "minimax-h3-original-cf-2k":
	case "seedance-2.5":
		maxSeconds, defaultResolution = 30, "720p"
	default:
		return HeyRouteSelection{}, fmt.Errorf("HeyRoute video price is not configured for model %s", modelName)
	}
	seconds := defaultSeconds
	explicitSeconds := false
	for _, field := range []string{"seconds", "duration"} {
		value, exists := fields[field]
		if !exists {
			continue
		}
		n, err := strconv.Atoi(fmt.Sprint(value))
		if err != nil || n < minSeconds || n > maxSeconds || n > maxTaskSeconds {
			return HeyRouteSelection{}, fmt.Errorf("%s must be an integer between %d and %d", field, minSeconds, maxSeconds)
		}
		if explicitSeconds && n != seconds {
			return HeyRouteSelection{}, fmt.Errorf("seconds and duration must match")
		}
		seconds, explicitSeconds = n, true
	}
	if modelName == "grok-video" && seconds != 6 && seconds != 10 && seconds != 15 {
		return HeyRouteSelection{}, fmt.Errorf("grok-video requires explicit seconds of 6, 10 or 15")
	}

	resolution := defaultResolution
	if value, exists := fields["resolution"]; exists {
		text, ok := value.(string)
		if !ok {
			return HeyRouteSelection{}, fmt.Errorf("resolution must be a string")
		}
		if text != "" {
			resolution = strings.ToLower(strings.TrimSpace(text))
		}
	}
	if defaultResolution != "" {
		if resolution != "480p" && resolution != "720p" && resolution != "1080p" {
			return HeyRouteSelection{}, fmt.Errorf("unsupported video resolution")
		}
		if modelName == "grok-imagine-video" && resolution == "1080p" {
			resolution = "720p"
		}
	}
	if operation, _ := fields["omni_reference_task_type"].(string); operation != "" {
		if modelName != "seedance-2.5" || operation != "extend" {
			// Editing uses the source clip duration, which cannot be reserved from this request.
			return HeyRouteSelection{}, fmt.Errorf("only explicit-duration Seedance extend is supported; source-duration edits cannot be priced")
		}
		if !explicitSeconds {
			return HeyRouteSelection{}, fmt.Errorf("extend requires explicit seconds")
		}
		resolution = "720p"
	}

	priceKey := modelName
	if defaultResolution != "" {
		priceKey += "-" + resolution
	}
	return HeyRouteSelection{
		Selection: Selection{Name: modelName, Seconds: seconds, Resolution: resolution},
		Prompt:    prompt, PriceKey: priceKey,
	}, nil
}
