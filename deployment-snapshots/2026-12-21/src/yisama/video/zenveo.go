package video

import (
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const ZenveoMaxReferenceBytes = 64 << 20

var zenveoUploadFields = []struct{ field, target string }{
	{"input_reference", "images"}, {"images", "images"}, {"images[]", "images"},
	{"reference_video", "videos"}, {"videos", "videos"}, {"videos[]", "videos"},
	{"reference_audio", "audios"}, {"audios", "audios"}, {"audios[]", "audios"},
}

func IsZenveo(baseURL string) bool {
	u, err := url.Parse(baseURL)
	return err == nil && u.Scheme == "https" && u.Host == "zenveo.vip" && u.User == nil
}

func ValidateZenveoPrompt(fields map[string]any, limit int) error {
	prompt, _ := fields["prompt"].(string)
	if limit > 0 && (strings.TrimSpace(prompt) == "" || utf8.RuneCountInString(prompt) > limit) {
		return fmt.Errorf("prompt must contain 1 to %d characters", limit)
	}
	return nil
}

type ZenveoProfile struct {
	Profile
	Limits          map[string]int
	FixedResolution bool
}

// ZenveoReferenceLimits returns a fresh budget for both hosted and uploaded
// references. An explicit zero disables a kind; missing or negative limits use
// the provider defaults.
func ZenveoReferenceLimits(configured map[string]int) map[string]int {
	limits := map[string]int{"images": 50, "videos": 10, "audios": 10}
	for key := range limits {
		if value, ok := configured[key]; ok && value >= 0 {
			limits[key] = value
		}
	}
	return limits
}

type ZenveoSelection struct {
	Selection
	Videos []string
	limits map[string]int
	hosted map[string]int
}

func referenceLimitError(kind string, limit, count int) error {
	label, unit := "参考图", "张"
	switch kind {
	case "videos":
		label, unit = "参考视频", "段"
	case "audios":
		label, unit = "参考音频", "段"
	}
	if limit == 0 {
		return fmt.Errorf("当前模型不支持上传%s", label)
	}
	return fmt.Errorf("当前模型最多支持 %d %s%s，已提交 %d %s", limit, unit, label, count, unit)
}

func NormalizeZenveo(fields map[string]any, p ZenveoProfile, studio bool, decode DecodeString) (ZenveoSelection, error) {
	unspecifiedDuration := p.BillingUnit == "request" && len(p.Durations) == 0 && !p.RequireDuration
	selection, err := normalizeFields(fields, p.Profile, unspecifiedDuration, decode)
	if err != nil {
		return ZenveoSelection{}, err
	}
	if aspect, present := fields["aspect_ratio"]; present {
		value, valid := aspect.(string)
		if !valid || value == "" || (fields["ratio"] != nil && fields["ratio"] != value) {
			return ZenveoSelection{}, fmt.Errorf("invalid or conflicting video aspect ratio")
		}
		fields["ratio"] = value
		delete(fields, "aspect_ratio")
	}
	if p.FixedResolution && fields["ratio"] == "auto" && len(p.AspectRatios) == 0 && studio {
		delete(fields, "ratio")
	}
	if !p.FixedResolution && fields["ratio"] == nil {
		fields["ratio"] = "16:9"
	}
	if mode, exists := fields["mode"]; exists {
		if mode != "text" && mode != "reference" {
			return ZenveoSelection{}, fmt.Errorf("unsupported Zenveo video mode")
		}
		delete(fields, "mode")
	}
	// The allowlist also excludes client-supplied reference durations and tariff overrides.
	for key := range fields {
		switch key {
		case "model", "prompt", "duration", "resolution", "ratio", "images", "videos", "audios", "watermark", "seed", "n":
		default:
			return ZenveoSelection{}, fmt.Errorf("unsupported Zenveo field: %s", key)
		}
	}
	limits := ZenveoReferenceLimits(p.Limits)
	hosted := make(map[string]int)
	var references []string
	for _, key := range []string{"images", "videos", "audios"} {
		value := fields[key]
		if value == nil {
			continue
		}
		var entries []any
		switch v := value.(type) {
		case []any:
			entries = v
		case []string:
			for _, item := range v {
				entries = append(entries, item)
			}
		case string:
			if err := decode(v, &entries); err != nil {
				return ZenveoSelection{}, fmt.Errorf("%s must be an array", key)
			}
		default:
			return ZenveoSelection{}, fmt.Errorf("%s must be an array", key)
		}
		if len(entries) > limits[key] {
			return ZenveoSelection{}, referenceLimitError(key, limits[key], len(entries))
		}
		links := make([]string, 0, len(entries))
		for _, entry := range entries {
			link, ok := entry.(string)
			if !ok || !isReferenceURL(link) {
				return ZenveoSelection{}, fmt.Errorf("%s references must be HTTPS URLs", key)
			}
			links = append(links, link)
		}
		fields[key] = links
		hosted[key] = len(links)
		if key == "videos" {
			references = links
		}
	}
	if selection.Seconds > 0 {
		fields["seconds"] = strconv.Itoa(selection.Seconds)
	}
	delete(fields, "duration")
	if p.FixedResolution {
		delete(fields, "resolution")
	}
	return ZenveoSelection{Selection: selection, Videos: references, limits: limits, hosted: hosted}, nil
}

func (s ZenveoSelection) ValidateUploads(form *multipart.Form, referenceSeconds float64, measure func([]byte) (float64, error)) (float64, error) {
	counts := make(map[string]int)
	for key, files := range form.File {
		kind := ""
		for _, spec := range zenveoUploadFields {
			if spec.field == key {
				kind = spec.target
				break
			}
		}
		if kind == "" {
			return 0, fmt.Errorf("unsupported reference upload field: %s", key)
		}
		counts[kind] += len(files)
		for _, file := range files {
			if file.Size <= 0 || file.Size > ZenveoMaxReferenceBytes {
				return 0, fmt.Errorf("reference uploads must be nonempty and at most 64 MiB")
			}
			if kind != "videos" {
				continue
			}
			stream, err := file.Open()
			if err != nil {
				return 0, err
			}
			data, readErr := io.ReadAll(io.LimitReader(stream, ZenveoMaxReferenceBytes+1))
			stream.Close()
			if readErr != nil || len(data) > ZenveoMaxReferenceBytes {
				return 0, fmt.Errorf("cannot read reference video upload")
			}
			seconds, err := ZenveoReferenceDuration(measure(data))
			if err != nil {
				return 0, err
			}
			referenceSeconds += seconds
		}
	}
	for _, key := range []string{"images", "videos", "audios"} {
		if count := counts[key] + s.hosted[key]; count > s.limits[key] {
			return 0, referenceLimitError(key, s.limits[key], count)
		}
	}
	return referenceSeconds, nil
}

func ZenveoReferenceDuration(seconds float64, err error) (float64, error) {
	if err != nil || !(seconds > 0 && seconds <= 45) {
		return 0, fmt.Errorf("reference videos must be readable MP4 files of at most 45 seconds")
	}
	return seconds, nil
}

func MapZenveoUploads(fields map[string]any, form *multipart.Form, upload func(*multipart.FileHeader) (string, error)) error {
	for _, spec := range zenveoUploadFields {
		for _, file := range form.File[spec.field] {
			link, err := upload(file)
			if err != nil {
				return err
			}
			links, _ := fields[spec.target].([]string)
			fields[spec.target] = append(links, link)
		}
	}
	return nil
}
