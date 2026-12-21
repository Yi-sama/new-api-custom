// Package video maps provider requests independently of the relay and price catalog.
package video

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// DecodeString lets the host use the same JSON decoder for form and JSON inputs.
type DecodeString func(string, any) error

type Profile struct {
	Currency        string
	BillingUnit     string
	Durations       []int
	Resolutions     []string
	AspectRatios    []string
	RequireDuration bool
	MaxSeconds      int
}

type Selection struct {
	Name       string
	Seconds    int
	Resolution string
}

// Gway and Zenveo share input fields, but only some per-request Zenveo models
// have no duration list. In that case an omitted duration stays unspecified.
func normalizeFields(fields map[string]any, profile Profile, unspecifiedDuration bool, decode DecodeString) (Selection, error) {
	if (profile.Currency != "CNY" && profile.Currency != "USD") || (profile.BillingUnit != "second" && profile.BillingUnit != "request") ||
		(!unspecifiedDuration && len(profile.Durations) == 0) || len(profile.Resolutions) == 0 {
		return Selection{}, errors.New("video billing profile is not configured")
	}
	if metadata, exists := fields["metadata"]; exists {
		if text, ok := metadata.(string); ok {
			var decoded map[string]any
			if err := decode(text, &decoded); err != nil {
				if unspecifiedDuration {
					return Selection{}, err
				}
				return Selection{}, errors.New("metadata must be a JSON object")
			}
			metadata = decoded
		}
		values, ok := metadata.(map[string]any)
		if !ok {
			return Selection{}, errors.New("metadata must be an object")
		}
		for key, value := range values {
			if current, exists := fields[key]; exists && fmt.Sprint(current) != fmt.Sprint(value) {
				return Selection{}, errors.New("conflicting top-level and metadata video fields")
			}
			fields[key] = value
		}
		delete(fields, "metadata")
	}
	name, _ := fields["model"].(string)
	prompt, _ := fields["prompt"].(string)
	if name == "" || strings.TrimSpace(prompt) == "" {
		return Selection{}, errors.New("model and prompt are required")
	}
	if n, exists := fields["n"]; exists && fmt.Sprint(n) != "1" {
		return Selection{}, errors.New("video requests support exactly one output")
	}
	seconds, explicit := 0, false
	if !unspecifiedDuration {
		seconds = profile.Durations[0]
	}
	for _, key := range []string{"seconds", "duration"} {
		if value, exists := fields[key]; exists {
			n, err := strconv.Atoi(fmt.Sprint(value))
			if err != nil || n < 1 || n > profile.MaxSeconds || (!unspecifiedDuration && !slices.Contains(profile.Durations, n)) {
				return Selection{}, errors.New("unsupported video duration")
			}
			if explicit && seconds != n {
				return Selection{}, errors.New("seconds and duration must match")
			}
			seconds, explicit = n, true
		}
	}
	if profile.RequireDuration && !explicit {
		return Selection{}, errors.New("this video model requires an explicit duration")
	}
	resolution := profile.Resolutions[0]
	if value, exists := fields["resolution"]; exists {
		text, ok := value.(string)
		if !ok {
			return Selection{}, errors.New("resolution must be a string")
		}
		if text != "" {
			resolution = strings.ToLower(strings.TrimSpace(text))
		}
	}
	if !slices.Contains(profile.Resolutions, resolution) {
		return Selection{}, errors.New("unsupported video resolution")
	}
	fields["duration"], fields["resolution"] = seconds, resolution
	delete(fields, "seconds")
	if reference, exists := fields["input_reference"]; exists {
		if _, hasImages := fields["images"]; hasImages {
			return Selection{}, errors.New("use either input_reference or images")
		}
		if text, ok := reference.(string); ok {
			fields["images"] = []string{text}
		} else {
			fields["images"] = reference
		}
		delete(fields, "input_reference")
	}
	return Selection{Name: name, Seconds: seconds, Resolution: resolution}, nil
}
