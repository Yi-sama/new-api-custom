package studio

import (
	"fmt"
	"strings"
)

type ParameterProfile struct {
	Sizes         []string `json:"sizes,omitempty"`
	AspectRatios  []string `json:"aspect_ratios,omitempty"`
	Qualities     []string `json:"qualities,omitempty"`
	Counts        []int    `json:"counts,omitempty"`
	Durations     []int    `json:"durations,omitempty"`
	Resolutions   []string `json:"resolutions,omitempty"`
	Modes         []string `json:"modes,omitempty"`
	GenerateAudio []bool   `json:"generate_audio,omitempty"`
	Watermarks    []bool   `json:"watermarks,omitempty"`
	FPS           []int    `json:"fps,omitempty"`
}

type ModelParameters struct {
	Image  ParameterProfile             `json:"image,omitempty"`
	Video  ParameterProfile             `json:"video,omitempty"`
	Groups map[string]ParameterOverride `json:"groups,omitempty"`
}

type ParameterOverride struct {
	Image ParameterProfile `json:"image,omitempty"`
	Video ParameterProfile `json:"video,omitempty"`
}

func (parameters ModelParameters) Validate() error {
	if err := validateStudioParameterProfile(parameters.Image); err != nil {
		return fmt.Errorf("invalid image parameters: %w", err)
	}
	if err := validateStudioParameterProfile(parameters.Video); err != nil {
		return fmt.Errorf("invalid video parameters: %w", err)
	}
	for group, override := range parameters.Groups {
		if strings.TrimSpace(group) == "" {
			return fmt.Errorf("group override name is required")
		}
		if err := validateStudioParameterProfile(override.Image); err != nil {
			return fmt.Errorf("invalid image parameters for group %q: %w", group, err)
		}
		if err := validateStudioParameterProfile(override.Video); err != nil {
			return fmt.Errorf("invalid video parameters for group %q: %w", group, err)
		}
	}
	return nil
}

func (parameters ModelParameters) Profile(kind, group string) ParameterProfile {
	var profile ParameterProfile
	if kind == "image" {
		profile = parameters.Image
	} else if kind == "video" {
		profile = parameters.Video
	}
	override, ok := parameters.Groups[group]
	if !ok {
		return profile
	}
	if kind == "image" {
		return mergeStudioParameterProfile(profile, override.Image)
	}
	if kind == "video" {
		return mergeStudioParameterProfile(profile, override.Video)
	}
	return ParameterProfile{}
}

func validateStudioParameterProfile(profile ParameterProfile) error {
	for _, values := range [][]string{profile.Sizes, profile.AspectRatios, profile.Qualities, profile.Resolutions, profile.Modes} {
		for _, value := range values {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("string values must not be empty")
			}
		}
	}
	for _, values := range [][]int{profile.Counts, profile.Durations, profile.FPS} {
		for _, value := range values {
			if value <= 0 {
				return fmt.Errorf("numeric values must be positive")
			}
		}
	}
	return nil
}

func mergeStudioParameterProfile(base, override ParameterProfile) ParameterProfile {
	if len(override.Sizes) > 0 {
		base.Sizes = override.Sizes
	}
	if len(override.AspectRatios) > 0 {
		base.AspectRatios = override.AspectRatios
	}
	if len(override.Qualities) > 0 {
		base.Qualities = override.Qualities
	}
	if len(override.Counts) > 0 {
		base.Counts = override.Counts
	}
	if len(override.Durations) > 0 {
		base.Durations = override.Durations
	}
	if len(override.Resolutions) > 0 {
		base.Resolutions = override.Resolutions
	}
	if len(override.Modes) > 0 {
		base.Modes = override.Modes
	}
	if len(override.GenerateAudio) > 0 {
		base.GenerateAudio = override.GenerateAudio
	}
	if len(override.Watermarks) > 0 {
		base.Watermarks = override.Watermarks
	}
	if len(override.FPS) > 0 {
		base.FPS = override.FPS
	}
	return base
}
