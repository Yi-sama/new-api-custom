package relay

import (
	"bytes"
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func resolveStagedVideo(c *gin.Context, req *dto.OpenAIResponsesRequest) (bool, *types.NewAPIError) {
	// Avoid decoding normal inputs (especially large image payloads).
	if !bytes.Contains(req.Tools, []byte("video_read")) && !bytes.Contains(req.Input, []byte("input_video_reference")) &&
		!bytes.Contains(req.Tools, []byte(`\u`)) && !bytes.Contains(req.Input, []byte(`\u`)) {
		return false, nil
	}
	var fileID string
	hasReference := false
	for _, msg := range gjson.ParseBytes(req.Input).Array() {
		if part := msg.Get(`content.#(type=="input_video_reference")`); part.Exists() {
			fileID = part.Get("file_id").String()
			hasReference = true
			break
		}
	}
	if !hasReference && !gjson.GetBytes(req.Tools, `#(type=="video_read")`).Exists() {
		return false, nil
	}
	if common.GetContextKeyInt(c, constant.ContextKeyChannelType) != constant.ChannelTypeSub2API && !strings.HasPrefix(fileID, "file-vr-") {
		return false, nil
	}
	invalid := func() (bool, *types.NewAPIError) {
		return false, types.NewErrorWithStatusCode(errors.New("video_read requires a non-streaming GPT-6.3 Astra request with one server tool and one uploaded MP4 reference"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	if c.Request.Method != http.MethodPost || c.Request.URL.Path != "/v1/responses" || req.Model != service.VideoReadModel ||
		(req.Stream != nil && *req.Stream) || req.PreviousResponseID != "" || len(req.Conversation) > 0 || len(req.ToolChoice) > 0 ||
		len(req.Input)+len(req.Tools) > 4<<20 {
		return invalid()
	}
	if stored, ok := c.Get(common.KeyBodyStorage); ok {
		if b, ok := stored.(common.BodyStorage); ok {
			if b.Size() > 4<<20 {
				return invalid()
			}
			raw, err := b.Bytes()
			if err != nil || gjson.GetBytes(raw, "background").Bool() {
				return invalid()
			}
		}
	}
	var tools []struct {
		Type      string `json:"type"`
		Execution string `json:"execution"`
	}
	var inputs []struct {
		Type    string           `json:"type,omitempty"`
		Role    string           `json:"role"`
		Content []map[string]any `json:"content"`
	}
	if common.Unmarshal(req.Tools, &tools) != nil || len(tools) != 1 || tools[0].Type != "video_read" || tools[0].Execution != "server" ||
		common.Unmarshal(req.Input, &inputs) != nil {
		return invalid()
	}
	var ref map[string]any
	for _, m := range inputs {
		if m.Role != "user" || (m.Type != "" && m.Type != "message") {
			return invalid()
		}
		for _, part := range m.Content {
			switch part["type"] {
			case "input_text":
				if _, ok := part["text"].(string); !ok {
					return invalid()
				}
			case "input_video_reference":
				if ref != nil || part["execution"] != "server" || fileID == "" || part["file_id"] != fileID {
					return invalid()
				}
				ref = part
			default:
				return invalid()
			}
		}
	}
	if ref == nil {
		return invalid()
	}
	upstream, ok := service.ResolveVideoReadFile(c, fileID)
	if !ok {
		return false, types.NewErrorWithStatusCode(errors.New("video file not found or expired"), types.ErrorCodeInvalidRequest, http.StatusNotFound, types.ErrOptionWithSkipRetry())
	}
	ref["file_id"] = upstream
	body, err := common.Marshal(inputs)
	if err != nil {
		return invalid()
	}
	req.Input = body
	return true, nil
}
