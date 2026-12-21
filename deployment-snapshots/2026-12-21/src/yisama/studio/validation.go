package studio

import (
	"fmt"
	"strings"
)

type Values struct {
	Size          string
	AspectRatio   string
	Quality       string
	Count         *int
	Duration      *int
	Resolution    string
	Mode          string
	GenerateAudio *bool
	Watermark     *bool
	FPS           *int
}

func (profile ParameterProfile) ValidateRequest(values Values) error {
	if err := validateVideoStudioStringParameter("size", values.Size, profile.Sizes); err != nil {
		return err
	}
	if err := validateVideoStudioStringParameter("aspect ratio", values.AspectRatio, profile.AspectRatios); err != nil {
		return err
	}
	if err := validateVideoStudioStringParameter("quality", values.Quality, profile.Qualities); err != nil {
		return err
	}
	if err := validateVideoStudioIntParameter("count", values.Count, profile.Counts); err != nil {
		return err
	}
	if err := validateVideoStudioIntParameter("duration", values.Duration, profile.Durations); err != nil {
		return err
	}
	if err := validateVideoStudioStringParameter("resolution", values.Resolution, profile.Resolutions); err != nil {
		return err
	}
	if err := validateVideoStudioStringParameter("mode", values.Mode, profile.Modes); err != nil {
		return err
	}
	if err := validateVideoStudioBoolParameter("generate_audio", values.GenerateAudio, profile.GenerateAudio); err != nil {
		return err
	}
	if err := validateVideoStudioBoolParameter("watermark", values.Watermark, profile.Watermarks); err != nil {
		return err
	}
	return validateVideoStudioIntParameter("fps", values.FPS, profile.FPS)
}

func validateVideoStudioStringParameter(name, value string, allowed []string) error {
	if len(allowed) == 0 || strings.TrimSpace(value) == "" {
		return nil
	}
	for _, option := range allowed {
		if value == option {
			return nil
		}
	}
	return fmt.Errorf("%s is not available for this model", name)
}

func validateVideoStudioIntParameter(name string, value *int, allowed []int) error {
	if len(allowed) == 0 || value == nil {
		return nil
	}
	for _, option := range allowed {
		if *value == option {
			return nil
		}
	}
	return fmt.Errorf("%s is not available for this model", name)
}

func validateVideoStudioBoolParameter(name string, value *bool, allowed []bool) error {
	if len(allowed) == 0 || value == nil {
		return nil
	}
	for _, option := range allowed {
		if *value == option {
			return nil
		}
	}
	return fmt.Errorf("%s is not available for this model", name)
}
