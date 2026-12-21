package controller

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const (
	videoReadRequestLimit  = 32<<20 + 64<<10
	videoReadResponseLimit = 64 << 10
)

var videoReadUpstreamID = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,255}$`)

func videoReadFileError(c *gin.Context, status int, code string) {
	kind := "invalid_request_error"
	if status >= 500 {
		kind = "server_error"
	}
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{
		"type": kind, "code": code, "message": http.StatusText(status),
	}})
}

// RelayVideoReadFile uses only the channel already selected by Distribute.
func RelayVideoReadFile(c *gin.Context) {
	if common.GetContextKeyInt(c, constant.ContextKeyChannelType) != constant.ChannelTypeSub2API ||
		common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey) ||
		common.GetContextKeyInt(c, constant.ContextKeyChannelId) <= 0 {
		videoReadFileError(c, http.StatusBadRequest, "unsupported_file_channel")
		return
	}
	if common.GetContextKeyInt(c, constant.ContextKeyUserId) <= 0 || common.GetContextKeyInt(c, constant.ContextKeyTokenId) <= 0 {
		videoReadFileError(c, http.StatusUnauthorized, "invalid_token")
		return
	}
	key := common.GetContextKeyString(c, constant.ContextKeyChannelKey)
	base, err := url.Parse(common.GetContextKeyString(c, constant.ContextKeyChannelBaseUrl))
	if err != nil || base.Hostname() == "" || (base.Scheme != "https" && base.Scheme != "http") ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || strings.TrimSpace(key) == "" {
		videoReadFileError(c, http.StatusBadGateway, "file_channel_unavailable")
		return
	}
	filesURL := strings.TrimSuffix(strings.TrimRight(base.String(), "/"), "/v1") + "/v1/files"
	target := filesURL
	var publicID, upstreamID string
	switch c.Request.Method {
	case http.MethodDelete:
		publicID = c.Param("id")
		var ok bool
		upstreamID, ok = service.ResolveVideoReadFile(c, publicID)
		if !ok || !videoReadUpstreamID.MatchString(upstreamID) {
			videoReadFileError(c, http.StatusNotFound, "file_not_found")
			return
		}
		target += "/" + upstreamID
	case http.MethodPost:
		if c.Request.ContentLength > videoReadRequestLimit {
			videoReadFileError(c, http.StatusRequestEntityTooLarge, "file_request_too_large")
			return
		}
	default:
		videoReadFileError(c, http.StatusMethodNotAllowed, "unsupported_file_operation")
		return
	}

	req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, target, nil)
	if err != nil {
		videoReadFileError(c, http.StatusBadGateway, "file_channel_unavailable")
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
	client := &http.Client{
		Timeout:       2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	settings, _ := common.GetContextKeyType[dto.ChannelSettings](c, constant.ContextKeyChannelSetting)
	shared, err := service.GetHttpClientWithProxySettings(settings.Proxy, settings)
	if err != nil || shared == nil {
		videoReadFileError(c, http.StatusBadGateway, "file_channel_unavailable")
		return
	}
	client.Transport = shared.Transport
	var resp *http.Response
	var upload videoReadUpload
	if req.Method == http.MethodPost {
		resp, err = upload.send(client, req, c.Request)
	} else {
		resp, err = client.Do(req)
	}
	if resp != nil {
		defer resp.Body.Close()
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		videoReadFileError(c, http.StatusRequestEntityTooLarge, "file_request_too_large")
		return
	}
	if errors.Is(err, errVideoReadForm) {
		videoReadFileError(c, http.StatusBadRequest, "expected_file_and_purpose_user_data")
		return
	}
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		status := http.StatusBadGateway
		if resp != nil && resp.StatusCode >= 400 && resp.StatusCode < 500 {
			status = resp.StatusCode
		}
		videoReadFileError(c, status, "file_request_failed")
		return
	}

	// Never forward arbitrary fields, including provider diagnostics in a 2xx body.
	var result struct {
		ID        string             `json:"id"`
		CreatedAt int64              `json:"created_at"`
		Deleted   bool               `json:"deleted"`
		Error     *common.RawMessage `json:"error"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, videoReadResponseLimit+1))
	noContent := req.Method == http.MethodDelete && resp.StatusCode == http.StatusNoContent
	if err != nil || len(body) > videoReadResponseLimit || (!noContent && common.Unmarshal(body, &result) != nil) || result.Error != nil {
		videoReadFileError(c, http.StatusBadGateway, "invalid_file_response")
		return
	}
	if req.Method == http.MethodDelete {
		if !noContent && (!result.Deleted || (result.ID != "" && result.ID != upstreamID)) {
			videoReadFileError(c, http.StatusBadGateway, "invalid_file_response")
			return
		}
		service.ForgetVideoReadFile(c, publicID)
		c.JSON(http.StatusOK, gin.H{"object": "file", "id": publicID, "deleted": true})
		return
	}
	if !videoReadUpstreamID.MatchString(result.ID) {
		videoReadFileError(c, http.StatusBadGateway, "invalid_file_response")
		return
	}
	publicID, err = service.BindVideoReadFile(c, result.ID)
	if err != nil || publicID == "" {
		// A disconnected caller should not prevent this bounded, best-effort cleanup.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(req.Context()), 5*time.Second)
		defer cancel()
		if cleanup, err := http.NewRequestWithContext(ctx, http.MethodDelete, filesURL+"/"+result.ID, nil); err == nil {
			cleanup.Header.Set("Authorization", "Bearer "+key)
			if r, err := client.Do(cleanup); err == nil {
				r.Body.Close()
			}
		}
		videoReadFileError(c, http.StatusBadGateway, "file_binding_failed")
		return
	}
	c.JSON(resp.StatusCode, gin.H{"object": "file", "id": publicID, "purpose": "user_data",
		"filename": upload.filename, "bytes": upload.size, "created_at": result.CreatedAt})
}

var errVideoReadForm = errors.New("invalid video read multipart form")

type videoReadUpload struct {
	filename string
	size     int64
}

func readVideoFilePurpose(part *multipart.Part) error {
	if part.FormName() != "purpose" || part.FileName() != "" {
		return errVideoReadForm
	}
	value, err := io.ReadAll(io.LimitReader(part, int64(len("user_data")+1)))
	if err != nil {
		return err
	}
	if string(value) != "user_data" {
		return errVideoReadForm
	}
	return nil
}

func (u *videoReadUpload) send(client *http.Client, req, source *http.Request) (*http.Response, error) {
	mediaType, params, err := mime.ParseMediaType(source.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" || len(params["boundary"]) > 70 {
		return nil, errVideoReadForm
	}
	input := http.MaxBytesReader(nil, source.Body, videoReadRequestLimit)
	form := multipart.NewReader(input, params["boundary"])
	file, err := form.NextRawPart()
	if err != nil {
		return nil, errors.Join(errVideoReadForm, err)
	}
	purposeFirst := file.FormName() == "purpose"
	if purposeFirst {
		if err := readVideoFilePurpose(file); err != nil {
			return nil, errors.Join(errVideoReadForm, err)
		}
		file, err = form.NextRawPart()
		if err != nil {
			return nil, errors.Join(errVideoReadForm, err)
		}
	}
	u.filename = file.FileName()
	if file.FormName() != "file" || u.filename == "" || len(u.filename) > 255 || strings.ContainsAny(u.filename, "\r\n\x00") {
		return nil, errVideoReadForm
	}
	contentType, _, err := mime.ParseMediaType(file.Header.Get("Content-Type"))
	if err != nil {
		contentType = "application/octet-stream"
	}
	reader, writer := io.Pipe()
	out := multipart.NewWriter(writer)
	req.Header.Set("Content-Type", out.FormDataContentType())
	req.Body, req.ContentLength = reader, -1
	// Keep request reads on the handler goroutine. An early upstream reply
	// closes the pipe so the writer cannot hang waiting for another read.
	done := make(chan struct{})
	var resp *http.Response
	var requestErr error
	go func() {
		defer close(done)
		defer reader.Close()
		resp, requestErr = client.Do(req)
	}()
	part, err := out.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": u.filename})},
		"Content-Type":        {contentType},
	})
	if err == nil {
		u.size, err = io.Copy(part, file)
	}
	// Only complete the upstream form after validating both fields, the
	// final boundary and any epilogue, even for chunked file-first uploads.
	if err == nil && !purposeFirst {
		var purpose *multipart.Part
		purpose, err = form.NextRawPart()
		if err == nil {
			err = readVideoFilePurpose(purpose)
		}
	}
	if err == nil {
		if _, nextErr := form.NextRawPart(); nextErr != io.EOF {
			err = errors.Join(errVideoReadForm, nextErr)
		}
	}
	if err == nil {
		_, err = io.Copy(io.Discard, input)
	}
	if err == nil {
		err = out.WriteField("purpose", "user_data")
	}
	if err == nil {
		err = out.Close()
	}
	writer.CloseWithError(err)
	<-done
	if err != nil && !errors.Is(err, io.ErrClosedPipe) {
		return resp, errors.Join(errVideoReadForm, err)
	}
	return resp, errors.Join(requestErr, err)
}
