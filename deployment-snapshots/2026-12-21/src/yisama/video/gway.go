package video

import (
	"fmt"
	"mime/multipart"
	"net/url"
	"slices"
	"strings"
)

const GwayStudioUploadKey = "studio_video_upload"

func IsGway(baseURL string) bool {
	u, err := url.Parse(baseURL)
	return err == nil && (u.Hostname() == "gway.dev" || u.Hostname() == "www.gway.dev" ||
		u.Hostname() == "6606.ai" || u.Hostname() == "www.6606.ai" ||
		u.Hostname() == "api.6606.ai" || u.Hostname() == "cf.6606.ai" ||
		u.Hostname() == "chuangwujie.com" || u.Hostname() == "www.chuangwujie.com")
}

func NormalizeGway(fields map[string]any, profile Profile, decode DecodeString) (Selection, error) {
	return normalizeFields(fields, profile, false, decode)
}

// Only synchronized rates distinguish a video reference from other media.
func GwayHasReferenceVideo(fields map[string]any, decode DecodeString) (bool, error) {
	hasVideo := false
	for _, key := range []string{"videos", "materials"} {
		value := fields[key]
		if value == nil {
			continue
		}
		var entries []any
		switch v := value.(type) {
		case []any:
			entries = v
		case string:
			if err := decode(v, &entries); err != nil {
				return false, fmt.Errorf("Gway %s must be a JSON array", key)
			}
			fields[key] = entries
		default:
			return false, fmt.Errorf("Gway %s must be an array", key)
		}
		if key == "videos" {
			hasVideo = hasVideo || len(entries) > 0
			continue
		}
		for _, entry := range entries {
			material, _ := entry.(map[string]any)
			kind, _ := material["type"].(string)
			switch kind {
			case "video":
				hasVideo = true
			case "image", "audio":
			default:
				return false, fmt.Errorf("Gway material type must be image, video or audio")
			}
		}
	}
	return hasVideo, nil
}

type gwayUploadField struct{ form, output, kind, role string }

var gwayStudioUploadFields = []gwayUploadField{
	{"input_reference", "images", "image", ""},
	{"first_frame", "images", "image", "first_frame"},
	{"end_frame", "images", "image", "end_frame"},
	{"reference_video", "videos", "video", ""},
	{"reference_audio", "audios", "audio", ""},
}

type GwayUploadLimits struct {
	MaxFiles     int
	MaxFileBytes int64
}

type GwayStudioProfile struct {
	GwayUploadLimits
	Modes        []string
	AspectRatios []string
	FrameRatio   string
	Images       int
	Videos       int
	Audios       int
}

func (p GwayStudioProfile) Normalize(fields map[string]any) (string, error) {
	for _, key := range []string{"metadata", "parameters", "images", "videos", "audios", "materials", "input_reference", "ratio"} {
		if _, exists := fields[key]; exists {
			return "", fmt.Errorf("Studio video upload cannot be combined with %s", key)
		}
	}
	mode, _ := fields["mode"].(string)
	if !slices.Contains(p.Modes, mode) {
		return "", fmt.Errorf("video mode is not available for this model")
	}
	ratio, _ := fields["aspect_ratio"].(string)
	if mode == "frames" && p.FrameRatio != "" {
		ratio = p.FrameRatio
		delete(fields, "size")
	} else if ratio != "" && !slices.Contains(p.AspectRatios, ratio) {
		return "", fmt.Errorf("video aspect ratio is not available for this model")
	}
	delete(fields, "aspect_ratio")
	if ratio != "" {
		fields["ratio"] = ratio
	}
	delete(fields, GwayStudioUploadKey)
	delete(fields, "mode")
	return mode, nil
}

func (p GwayStudioProfile) ValidateFiles(mode string, form *multipart.Form) (bool, error) {
	images, videos, audios, total := 0, 0, 0, 0
	for key, files := range form.File {
		idx := slices.IndexFunc(gwayStudioUploadFields, func(spec gwayUploadField) bool { return spec.form == key })
		if idx < 0 {
			return false, fmt.Errorf("unsupported Studio video reference field")
		}
		spec := gwayStudioUploadFields[idx]
		if (mode == "frames") != (spec.role != "") {
			return false, fmt.Errorf("reference files do not match the selected video mode")
		}
		for _, file := range files {
			if file.Size <= 0 || file.Size > p.MaxFileBytes ||
				!strings.HasPrefix(file.Header.Get("Content-Type"), spec.kind+"/") {
				return false, fmt.Errorf("each %s reference must have the matching media type and be at most 32 MiB", spec.kind)
			}
			total++
			switch spec.kind {
			case "image":
				images++
			case "video":
				videos++
			case "audio":
				audios++
			}
		}
	}
	if mode == "text" && total != 0 {
		return false, fmt.Errorf("text video cannot contain reference files")
	}
	if mode == "frames" && (len(form.File["first_frame"]) != 1 || len(form.File["end_frame"]) != 1) {
		return false, fmt.Errorf("first and end frame are both required")
	}
	if images > p.Images || videos > p.Videos || audios > p.Audios || total > p.MaxFiles {
		return false, fmt.Errorf("reference count exceeds this model's supported media limits")
	}
	return videos > 0, nil
}

func MapGwayReferences(fields map[string]any, form *multipart.Form, studio bool, limits GwayUploadLimits, decode DecodeString, upload func(*multipart.FileHeader, string) (string, error)) error {
	if studio {
		for _, spec := range gwayStudioUploadFields {
			for _, file := range form.File[spec.form] {
				ref, err := upload(file, spec.kind)
				if err != nil {
					return err
				}
				item := map[string]string{"url": ref}
				if spec.role != "" {
					item["type"] = spec.role
				}
				items, _ := fields[spec.output].([]map[string]string)
				fields[spec.output] = append(items, item)
			}
		}
		return nil
	}
	for _, key := range []string{"images", "videos", "audios", "materials"} {
		if text, ok := fields[key].(string); ok {
			var references []any
			if err := decode(text, &references); err != nil {
				return fmt.Errorf("Gway %s must be a JSON array", key)
			}
			fields[key] = references
		}
	}
	for field, files := range form.File {
		if field != "input_reference" && len(files) > 0 {
			return fmt.Errorf("unsupported Gway reference file field: %s", field)
		}
	}
	files := form.File["input_reference"]
	if len(files) > limits.MaxFiles {
		return fmt.Errorf("Gway supports at most 20 uploaded references")
	}
	if len(files) == 0 {
		return nil
	}
	if _, exists := fields["images"]; exists {
		return fmt.Errorf("use either uploaded input_reference files or images")
	}
	for _, file := range files {
		if file.Size <= 0 || file.Size > limits.MaxFileBytes {
			return fmt.Errorf("Gway reference files must be nonempty and at most 32 MiB")
		}
	}
	references := make([]string, 0, len(files))
	for _, file := range files {
		reference, err := upload(file, "image")
		if err != nil {
			return err
		}
		references = append(references, reference)
	}
	fields["images"] = references
	return nil
}

type GwayUploadResult struct {
	Success bool `json:"success"`
	Data    struct {
		Items []struct {
			URL string `json:"url"`
		} `json:"items"`
	} `json:"data"`
}

func (result GwayUploadResult) ReferenceURL() (string, error) {
	if !result.Success || len(result.Data.Items) != 1 {
		return "", fmt.Errorf("Gway reference upload did not return one successful item")
	}
	reference := result.Data.Items[0].URL
	parsed, err := url.Parse(reference)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("Gway reference upload returned an invalid URL")
	}
	return reference, nil
}
