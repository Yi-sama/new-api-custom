package sora

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const zbcSubmissionKey = "zbc_video_submission"
const zbcMaxUploadBytes = 200 << 20
const zbcMultipartMemory = 8 << 20

type zbcVideoBody struct {
	Model       string   `json:"model"`
	Prompt      string   `json:"prompt"`
	Seconds     int      `json:"seconds"`
	Resolution  string   `json:"resolution,omitempty"`
	AspectRatio string   `json:"aspect_ratio,omitempty"`
	Images      []string `json:"images,omitempty"`
	Videos      []string `json:"videos,omitempty"`
	Audios      []string `json:"audios,omitempty"`
}

type zbcVideoSubmission struct {
	body       zbcVideoBody
	jsonFields map[string]json.RawMessage
	references []zbcReferenceFile
}

type zbcReferenceFile struct {
	kind string
	file *multipart.FileHeader
}

func isZBCVideoRoute(info *relaycommon.RelayInfo) bool {
	return info.ChannelMeta != nil && model.IsZBCAPIVideoRoute(info.ChannelId, info.ChannelBaseUrl)
}

func validateZBCVideoSubmission(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	submission, err := parseZBCVideoSubmission(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_zbc_video_request", http.StatusBadRequest)
	}
	body := &submission.body
	durations, err := model.ZBCAPIVideoTaskDurations(body.Model)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_zbc_video_request", http.StatusBadRequest)
	}
	if !slices.Contains(durations, body.Seconds) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("ZBC video seconds must match this model's supported durations"), "invalid_zbc_video_request", http.StatusBadRequest)
	}
	info.Action = constant.TaskActionTextGenerate
	if len(body.Images)+len(body.Videos)+len(body.Audios)+len(submission.references) > 0 {
		info.Action = constant.TaskActionGenerate
	}
	c.Set("task_request", relaycommon.TaskSubmitReq{
		Model: body.Model, Prompt: body.Prompt, Duration: body.Seconds, Images: body.Images,
	})
	c.Set(zbcSubmissionKey, submission)
	return nil
}

func parseZBCVideoSubmission(c *gin.Context) (*zbcVideoSubmission, error) {
	submission := &zbcVideoSubmission{}
	body := &submission.body
	var seconds string
	mediaType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	switch mediaType {
	case "application/json":
		if err := common.UnmarshalBodyReusable(c, &submission.jsonFields); err != nil {
			return nil, fmt.Errorf("invalid ZBC video JSON: %w", err)
		}
		for key, target := range map[string]any{
			"model": &body.Model, "prompt": &body.Prompt,
			"images": &body.Images, "videos": &body.Videos, "audios": &body.Audios,
		} {
			if raw := submission.jsonFields[key]; len(raw) != 0 {
				if err := common.Unmarshal(raw, target); err != nil {
					return nil, fmt.Errorf("invalid %s field for ZBC video", key)
				}
			}
		}
		rawSeconds := submission.jsonFields["seconds"]
		if len(rawSeconds) == 0 {
			rawSeconds = submission.jsonFields["duration"]
		}
		if err := common.Unmarshal(rawSeconds, &seconds); err != nil {
			seconds = string(rawSeconds)
		}
	case "multipart/form-data":
		if err := c.Request.ParseMultipartForm(zbcMultipartMemory); err != nil {
			return nil, fmt.Errorf("invalid ZBC video form: %w", err)
		}
		form := c.Request.MultipartForm
		values := url.Values(form.Value)
		body.Model, body.Prompt = values.Get("model"), values.Get("prompt")
		seconds = values.Get("seconds")
		if seconds == "" {
			seconds = values.Get("duration")
		}
		body.Resolution, body.AspectRatio = values.Get("resolution"), values.Get("aspect_ratio")
		groups := []struct {
			kind   string
			links  *[]string
			fields []string
		}{
			{"image", &body.Images, []string{"images", "images[]", "image", "image[]", "input_reference"}},
			{"video", &body.Videos, []string{"videos", "videos[]", "video", "video[]", "reference_video"}},
			{"audio", &body.Audios, []string{"audios", "audios[]", "audio", "audio[]", "reference_audio"}},
		}
		for _, group := range groups {
			for _, field := range group.fields {
				*group.links = append(*group.links, form.Value[field]...)
				for _, file := range form.File[field] {
					if file.Size <= 0 || file.Size > zbcMaxUploadBytes {
						return nil, fmt.Errorf("ZBC reference files must be nonempty and at most 200 MiB")
					}
					submission.references = append(submission.references, zbcReferenceFile{group.kind, file})
				}
			}
		}
		total := 0
		for _, files := range form.File {
			total += len(files)
		}
		if total != len(submission.references) {
			return nil, fmt.Errorf("unsupported ZBC video reference file field")
		}
	default:
		return nil, fmt.Errorf("ZBC video requires JSON or a video form")
	}
	if strings.TrimSpace(body.Model) == "" || strings.TrimSpace(body.Prompt) == "" {
		return nil, fmt.Errorf("model and prompt are required for ZBC video")
	}
	n, err := strconv.Atoi(strings.TrimSpace(seconds))
	if err != nil || n < 1 || n > relaycommon.MaxTaskDurationSeconds {
		return nil, fmt.Errorf("ZBC video seconds must be a positive whole number within the supported task duration bound")
	}
	body.Seconds = n
	for _, links := range [][]string{body.Images, body.Videos, body.Audios} {
		for _, link := range links {
			if !isZBCReferenceURL(link) {
				return nil, fmt.Errorf("ZBC video reference URLs must use HTTPS")
			}
		}
	}
	return submission, nil
}

func isZBCReferenceURL(link string) bool {
	parsed, err := url.Parse(link)
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil
}

// Only mapped models whose catalog explicitly requires @media references.
func zbcRequiresMentions(name string) bool {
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

var zbcMediaToken = regexp.MustCompile(`@(image|video|audio)[0-9]+\b`)

func zbcStudioPrompt(body zbcVideoBody, files []zbcReferenceFile) (string, error) {
	counts := map[string]int{"image": len(body.Images), "video": len(body.Videos), "audio": len(body.Audios)}
	for _, file := range files {
		counts[file.kind]++
	}
	existing := make(map[string]bool)
	for _, token := range zbcMediaToken.FindAllString(body.Prompt, -1) {
		existing[token] = true
	}
	var missing []string
	for _, kind := range []string{"image", "video", "audio"} {
		for i := 1; i <= counts[kind]; i++ {
			token := "@" + kind + strconv.Itoa(i)
			if !existing[token] {
				missing = append(missing, token)
			}
		}
	}
	prompt := body.Prompt
	if len(missing) > 0 {
		prompt += "\n\n" + strings.Join(missing, " ")
	}
	if utf8.RuneCountInString(prompt) > 15000 {
		return "", fmt.Errorf("提示词加上参考素材标记后不能超过 15000 个字符，请缩短提示词。")
	}
	return prompt, nil
}

func (a *TaskAdaptor) buildZBCVideoBody(c *gin.Context, info *relaycommon.RelayInfo, submission *zbcVideoSubmission) (io.Reader, error) {
	if info.PublicTaskID == "" {
		return nil, fmt.Errorf("ZBC video submission is missing its operation ID")
	}
	body := submission.body
	body.Model = info.UpstreamModelName
	if common.GetContextKeyString(c, constant.ContextKeyStudioJobID) != "" && zbcRequiresMentions(body.Model) {
		prompt, err := zbcStudioPrompt(body, submission.references)
		if err != nil {
			return nil, err
		}
		body.Prompt = prompt
		if submission.jsonFields != nil {
			encoded, err := common.Marshal(prompt)
			if err != nil {
				return nil, err
			}
			submission.jsonFields["prompt"] = encoded
		}
	}
	if submission.jsonFields != nil {
		// Native JSON callers may send provider fields that the Studio form does not expose.
		delete(submission.jsonFields, "duration")
		mappedModel, err := common.Marshal(body.Model)
		if err != nil {
			return nil, err
		}
		submission.jsonFields["model"] = mappedModel
		submission.jsonFields["seconds"] = json.RawMessage(strconv.Itoa(body.Seconds))
		raw, err := common.Marshal(submission.jsonFields)
		return bytes.NewReader(raw), err
	}
	for _, reference := range submission.references {
		link, err := a.uploadVideoReference(c, info, reference.file)
		if err != nil {
			return nil, err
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
	raw, err := common.Marshal(body)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(raw), nil
}

func (a *TaskAdaptor) uploadVideoReference(c *gin.Context, info *relaycommon.RelayInfo, header *multipart.FileHeader) (string, error) {
	file, err := header.Open()
	if err != nil {
		return "", fmt.Errorf("open video reference: %w", err)
	}
	defer file.Close()

	contentType, _, _ := mime.ParseMediaType(header.Header.Get("Content-Type"))
	if contentType == "" || contentType == "application/octet-stream" {
		var probe [512]byte
		n, err := io.ReadFull(file, probe[:])
		if err != nil && err != io.ErrUnexpectedEOF {
			return "", fmt.Errorf("read video reference: %w", err)
		}
		contentType = http.DetectContentType(probe[:n])
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return "", fmt.Errorf("rewind video reference: %w", err)
		}
	}

	// Stream the file between the multipart headers and trailer instead of buffering the full upload.
	var edge bytes.Buffer
	form := multipart.NewWriter(&edge)
	part := make(textproto.MIMEHeader)
	part.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": header.Filename}))
	part.Set("Content-Type", contentType)
	if _, err := form.CreatePart(part); err != nil {
		return "", err
	}
	prefix := bytes.Clone(edge.Bytes())
	edge.Reset()
	if err := form.Close(); err != nil {
		return "", err
	}
	payload := io.MultiReader(bytes.NewReader(prefix), file, bytes.NewReader(edge.Bytes()))
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, strings.TrimRight(a.baseURL, "/")+"/v1/media", payload)
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(len(prefix)+edge.Len()) + header.Size
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	if isZBCVideoRoute(info) {
		req.Header.Set("Idempotency-Key", info.PublicTaskID)
	}
	client, err := service.GetHttpClientWithProxySettings(info.ChannelSetting.Proxy, info.ChannelSetting)
	if err != nil {
		return "", err
	}
	uploadClient := *client
	uploadClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := uploadClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("upload video reference: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("video reference upload returned HTTP %d", resp.StatusCode)
	}
	var result struct {
		URL       string          `json:"url"`
		ExpiresAt json.RawMessage `json:"expires_at"`
	}
	if err := common.DecodeJson(io.LimitReader(resp.Body, 1<<20), &result); err != nil || !isZBCReferenceURL(result.URL) {
		return "", fmt.Errorf("video reference upload did not return an HTTPS URL")
	}
	if a.isZenveo() {
		var expiry int64
		if common.Unmarshal(result.ExpiresAt, &expiry) != nil || expiry <= time.Now().Unix() {
			return "", fmt.Errorf("video reference upload did not return a valid expiry")
		}
	}
	return result.URL, nil
}
