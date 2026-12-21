package video

import (
	"errors"
	"fmt"
	"mime/multipart"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const zbcMaxUploadBytes = 200 << 20
const zbcPromptLimit = 15000

var (
	ErrZBCInvalidImageURL = errors.New("参考图必须使用有效的 HTTPS 链接。")
	ErrZBCPromptTooLong   = fmt.Errorf("提示词加上参考素材标记后不能超过 %d 个字符，请缩短提示词。", zbcPromptLimit)
)

type ZBCBody struct {
	Model       string   `json:"model"`
	Prompt      string   `json:"prompt"`
	Seconds     int      `json:"seconds"`
	Resolution  string   `json:"resolution,omitempty"`
	AspectRatio string   `json:"aspect_ratio,omitempty"`
	Images      []string `json:"images,omitempty"`
	Videos      []string `json:"videos,omitempty"`
	Audios      []string `json:"audios,omitempty"`
}

type ZBCReference struct {
	kind string
	file *multipart.FileHeader
}

func ParseZBCForm(form *multipart.Form, maxSeconds int) (ZBCBody, []ZBCReference, error) {
	values := url.Values(form.Value)
	body := ZBCBody{
		Model: values.Get("model"), Prompt: values.Get("prompt"),
		Resolution: values.Get("resolution"), AspectRatio: values.Get("aspect_ratio"),
	}
	groups := []struct {
		kind   string
		links  *[]string
		fields []string
	}{
		{"image", &body.Images, []string{"images", "images[]", "image", "image[]", "input_reference"}},
		{"video", &body.Videos, []string{"videos", "videos[]", "video", "video[]", "reference_video"}},
		{"audio", &body.Audios, []string{"audios", "audios[]", "audio", "audio[]", "reference_audio"}},
	}
	var references []ZBCReference
	for _, group := range groups {
		for _, field := range group.fields {
			*group.links = append(*group.links, form.Value[field]...)
			for _, file := range form.File[field] {
				if file.Size <= 0 || file.Size > zbcMaxUploadBytes {
					return ZBCBody{}, nil, fmt.Errorf("ZBC reference files must be nonempty and at most 200 MiB")
				}
				references = append(references, ZBCReference{group.kind, file})
			}
		}
	}
	total := 0
	for _, files := range form.File {
		total += len(files)
	}
	if total != len(references) {
		return ZBCBody{}, nil, fmt.Errorf("unsupported ZBC video reference file field")
	}
	seconds := values["seconds"]
	// An unfilled seconds control previously fell back to the form's duration.
	if len(seconds) == 1 && seconds[0] == "" {
		seconds = nil
	}
	durations := slices.Concat(seconds, values["duration"])
	if len(durations) == 0 {
		return ZBCBody{}, nil, errors.New("ZBC video requires seconds or duration")
	}
	if err := body.Normalize(durations[0], maxSeconds, durations[1:]...); err != nil {
		return ZBCBody{}, nil, err
	}
	return body, references, nil
}

func (body *ZBCBody) Normalize(seconds string, maxSeconds int, aliases ...string) error {
	if strings.TrimSpace(body.Model) == "" || strings.TrimSpace(body.Prompt) == "" {
		return fmt.Errorf("model and prompt are required for ZBC video")
	}
	n, err := strconv.Atoi(strings.TrimSpace(seconds))
	if err != nil || n < 1 || n > maxSeconds {
		return fmt.Errorf("ZBC video seconds must be a positive whole number within the supported task duration bound")
	}
	for _, alias := range aliases {
		if other, err := strconv.Atoi(strings.TrimSpace(alias)); err != nil || other != n {
			return errors.New("ZBC video seconds and duration must match")
		}
	}
	body.Seconds = n
	for _, links := range [][]string{body.Images, body.Videos, body.Audios} {
		for _, link := range links {
			if !isReferenceURL(link) {
				return fmt.Errorf("ZBC video reference URLs must use HTTPS")
			}
		}
	}
	return nil
}

func isReferenceURL(link string) bool {
	parsed, err := url.Parse(link)
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil
}

func (body ZBCBody) HasReferences(files []ZBCReference) bool {
	return len(body.Images)+len(body.Videos)+len(body.Audios)+len(files) > 0
}

func (body ZBCBody) HasVideoReference(files []ZBCReference) bool {
	return len(body.Videos) > 0 || slices.ContainsFunc(files, func(file ZBCReference) bool {
		return file.kind == "video"
	})
}

// MergeImageAlias accepts a single-image field only if it agrees with any
// images already supplied. It must not create an extra @image mention.
func (body *ZBCBody) MergeImageAlias(link string) error {
	if link == "" {
		return nil
	}
	if !isReferenceURL(link) {
		return ErrZBCInvalidImageURL
	}
	if len(body.Images) == 0 {
		body.Images = []string{link}
	} else if len(body.Images) != 1 || body.Images[0] != link {
		return errors.New("参考图字段冲突，请只使用 images 数组传入多张图片。")
	}
	return nil
}

// Both providers require HTTPS. Only Zenveo requires signed links with a future expiry.
func ValidateMediaUpload(link string, zenveo bool, expiresAt, now int64) (string, error) {
	if !isReferenceURL(link) {
		return "", fmt.Errorf("video reference upload did not return an HTTPS URL")
	}
	if zenveo && expiresAt <= now {
		return "", fmt.Errorf("video reference upload did not return a valid expiry")
	}
	return link, nil
}

// Only mapped models whose catalog explicitly requires @media references.
func ZBCRequiresMentions(name string) bool {
	switch name {
	case "sd2.0-gw-jm-480p-lj", "sd2.0-gw-jm-720p-lj",
		"sd2.0-gw-jm-mini-480p-lj", "sd2.0-gw-jm-mini-720p-lj",
		"sd2.0-gw-jm-fast-480p-lj", "sd2.0-gw-jm-fast-720p-lj",
		"sd2.5-gw-jm-480p-lj", "sd2.5-gw-jm-720p-lj", "sd2.5-gw-jm-1080p-lj", "sd2.5-gw-jm-4k-lj",
		"sd2.5-gw-jm-full-480p-lj", "sd2.5-gw-jm-full-720p-lj",
		"sd2.5-gw-jm-flash-480p-lj", "sd2.5-gw-jm-flash-720p-lj", "sd2.5-gw-jm-flash-720p-call-lj",
		"happywan-480", "happywan-720", "happywan-1080", "happywan-480-nv", "happywan-720-nv", "happywan-1080-nv":
		return true
	}
	return false
}

var zbcMediaToken = regexp.MustCompile(`@(image|video|audio)([0-9]+)\b`)

// StudioPrompt materializes the same @media syntax for Studio and API callers.
func (body ZBCBody) StudioPrompt(files []ZBCReference) (string, error) {
	length := utf8.RuneCountInString(body.Prompt)
	if length > zbcPromptLimit {
		return "", ErrZBCPromptTooLong
	}
	counts := map[string]int{"image": len(body.Images), "video": len(body.Videos), "audio": len(body.Audios)}
	for _, file := range files {
		counts[file.kind]++
	}
	existing := make(map[string]bool)
	for _, match := range zbcMediaToken.FindAllStringSubmatch(body.Prompt, -1) {
		n, err := strconv.Atoi(match[2])
		if err != nil || n < 1 || n > counts[match[1]] || match[2][0] == '0' {
			return "", fmt.Errorf("参考素材标记与已提供的素材不匹配，请检查 @%s 编号。", match[1])
		}
		existing[match[0]] = true
	}
	var missing []string
	for _, kind := range []string{"image", "video", "audio"} {
		for i := 1; i <= counts[kind]; i++ {
			token := "@" + kind + strconv.Itoa(i)
			if !existing[token] {
				length += 1 + len(token)
				if len(missing) == 0 {
					length++ // Two newlines before the first token, a space thereafter.
				}
				if length > zbcPromptLimit {
					return "", ErrZBCPromptTooLong
				}
				missing = append(missing, token)
			}
		}
	}
	prompt := body.Prompt
	if len(missing) > 0 {
		prompt += "\n\n" + strings.Join(missing, " ")
	}
	return prompt, nil
}

func (body *ZBCBody) MapUploads(files []ZBCReference, upload func(*multipart.FileHeader) (string, error)) error {
	for _, reference := range files {
		link, err := upload(reference.file)
		if err != nil {
			return err
		}
		switch reference.kind {
		case "image":
			body.Images = append(body.Images, link)
		case "video":
			body.Videos = append(body.Videos, link)
		case "audio":
			body.Audios = append(body.Audios, link)
		}
	}
	return nil
}
