package middleware

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type ModelRequest struct {
	Model string `json:"model"`
	Group string `json:"group,omitempty"`
}

func Distribute() func(c *gin.Context) {
	return func(c *gin.Context) {
		var channel *model.Channel
		channelId, ok := common.GetContextKey(c, constant.ContextKeyTokenSpecificChannelId)
		modelRequest, shouldSelectChannel, err := getModelRequest(c)
		if err != nil {
			if common.IsRequestBodyTooLargeError(err) {
				abortWithOpenAiMessage(c, http.StatusRequestEntityTooLarge, err.Error(), types.ErrorCodeReadRequestBodyFailed)
				return
			}
			abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
			return
		}
		requestedModel := modelRequest.Model
		if ok {
			if requestedModel == service.AutoModelName {
				abortWithOpenAiMessage(c, http.StatusBadRequest, "Auto 不支持指定渠道")
				return
			}
			id, err := strconv.Atoi(channelId.(string))
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			channel, err = model.GetChannelById(id, true)
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			if channel.Status != common.ChannelStatusEnabled {
				abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorChannelDisabled))
				return
			}
			if !common.NativeModelSupportsRequestPath(channel.Type, requestedModel, c.Request.URL.Path) {
				abortWithOpenAiMessage(c, http.StatusBadRequest, "This image model requires /v1/images/generations or /v1/images/edits.", types.ErrorCodeInvalidRequest)
				return
			}
		} else {
			// Select a channel for the user
			// check token model mapping
			modelLimitEnable := common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled)
			if modelLimitEnable {
				s, ok := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
				if !ok {
					// token model limit is empty, all models are not allowed
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenNoModelAccess))
					return
				}
				var tokenModelLimit map[string]bool
				tokenModelLimit, ok = s.(map[string]bool)
				if !ok {
					tokenModelLimit = map[string]bool{}
				}
				matchName := ratio_setting.FormatMatchingModelName(requestedModel) // match gpts & thinking-*
				if _, ok := tokenModelLimit[matchName]; !ok {
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenModelForbidden, map[string]any{"Model": requestedModel}))
					return
				}
			}

			if requestedModel == service.AutoModelName {
				channel, err = resolveAutoModelRequest(c, modelRequest, shouldSelectChannel)
				if err != nil {
					abortWithOpenAiMessage(c, http.StatusBadRequest, err.Error(), types.ErrorCodeModelNotFound)
					return
				}
			}

			if shouldSelectChannel && channel == nil {
				if modelRequest.Model == "" {
					abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorModelNameRequired))
					return
				}
				var selectGroup string
				usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
				// Playground routes may select a user-authorized group from the JSON body.
				if strings.HasPrefix(c.Request.URL.Path, "/pg/chat/completions") ||
					strings.HasPrefix(c.Request.URL.Path, "/pg/images/generations") {
					playgroundRequest := &dto.PlayGroundRequest{}
					err = common.UnmarshalBodyReusable(c, playgroundRequest)
					if err != nil {
						abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidPlayground, map[string]any{"Error": err.Error()}))
						return
					}
					if playgroundRequest.Group != "" {
						if !service.GroupInUserUsableGroups(usingGroup, playgroundRequest.Group) && playgroundRequest.Group != usingGroup {
							abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied))
							return
						}
						usingGroup = playgroundRequest.Group
						common.SetContextKey(c, constant.ContextKeyUsingGroup, usingGroup)
					}
				}

				poolChannel, freeGroup, poolErr := service.SelectDailyTokenPoolChannel(&service.RetryParam{
					Ctx:         c,
					ModelName:   modelRequest.Model,
					TokenGroup:  usingGroup,
					RequestPath: c.Request.URL.Path,
				})
				if poolErr != nil {
					abortWithOpenAiMessage(c, http.StatusServiceUnavailable, poolErr.Error(), types.ErrorCodeGetChannelFailed)
					return
				}
				if freeGroup {
					if poolChannel == nil {
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, "No available channel for this model in the free shared token pool; paid fallback is disabled", types.ErrorCodeModelNotFound)
						return
					}
					channel = poolChannel
					selectGroup = usingGroup
				}

				if !freeGroup {
					if preferredChannelID, found := service.GetPreferredChannelByAffinity(c, modelRequest.Model, usingGroup); found && channel == nil {
						affinityUsable := false
						preferred, err := model.CacheGetChannel(preferredChannelID)
						if err == nil && preferred != nil && preferred.Status == common.ChannelStatusEnabled &&
							channelSupportsRequestPath(preferred, c.Request.URL.Path, modelRequest.Model) {
							if usingGroup == "auto" {
								userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
								autoGroups := service.GetRequestAutoGroups(c, userGroup)
								for _, g := range autoGroups {
									if model.IsChannelEnabledForGroupModel(g, modelRequest.Model, preferred.Id) {
										selectGroup = g
										common.SetContextKey(c, constant.ContextKeyAutoGroup, g)
										channel = preferred
										affinityUsable = true
										service.MarkChannelAffinityUsed(c, g, preferred.Id)
										break
									}
								}
							} else if model.IsChannelEnabledForGroupModel(usingGroup, modelRequest.Model, preferred.Id) {
								channel = preferred
								selectGroup = usingGroup
								affinityUsable = true
								service.MarkChannelAffinityUsed(c, usingGroup, preferred.Id)
							}
						}
						if !affinityUsable && !service.ShouldKeepChannelAffinityOnChannelDisabled() {
							service.ClearCurrentChannelAffinityCache(c)
						}
					}
				}

				if channel == nil {
					channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(&service.RetryParam{
						Ctx:         c,
						ModelName:   modelRequest.Model,
						TokenGroup:  usingGroup,
						RequestPath: c.Request.URL.Path,
						Retry:       common.GetPointer(0),
					})
					if err != nil {
						showGroup := usingGroup
						if usingGroup == "auto" {
							showGroup = fmt.Sprintf("auto(%s)", selectGroup)
						}
						message := i18n.T(c, i18n.MsgDistributorGetChannelFailed, map[string]any{"Group": showGroup, "Model": modelRequest.Model, "Error": err.Error()})
						// 如果错误，但是渠道不为空，说明是数据库一致性问题
						//if channel != nil {
						//	common.SysError(fmt.Sprintf("渠道不存在：%d", channel.Id))
						//	message = "数据库一致性已被破坏，请联系管理员"
						//}
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, message, types.ErrorCodeModelNotFound)
						return
					}
					if channel == nil {
						if !common.NativeModelSupportsRequestPath(constant.ChannelTypeOpenAI, modelRequest.Model, c.Request.URL.Path) {
							abortWithOpenAiMessage(c, http.StatusBadRequest, "No channel for this image model supports the requested endpoint. Use /v1/images/generations or /v1/images/edits.", types.ErrorCodeInvalidRequest)
							return
						}
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, i18n.T(c, i18n.MsgDistributorNoAvailableChannel, map[string]any{"Group": usingGroup, "Model": modelRequest.Model}), types.ErrorCodeModelNotFound)
						return
					}
				}
			}
		}
		common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now())
		SetupContextForSelectedChannel(c, channel, modelRequest.Model)
		c.Next()
		if channel != nil && c.Writer != nil && c.Writer.Status() < http.StatusBadRequest {
			service.RecordChannelAffinity(c, channel.Id)
		}
	}
}

func resolveAutoModelRequest(c *gin.Context, modelRequest *ModelRequest, shouldSelectChannel bool) (*model.Channel, error) {
	if !shouldSelectChannel {
		return nil, errors.New("Auto 当前请求不支持渠道选择")
	}
	if !strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") ||
		(c.Request.URL.Path != "/v1/chat/completions" && c.Request.URL.Path != "/v1/responses") {
		return nil, errors.New("Auto 当前仅支持 /v1/chat/completions 和 /v1/responses 的 JSON 请求")
	}
	userID := c.GetInt("id")
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	common.SetContextKey(c, constant.ContextKeyAutoRoutingGroup, usingGroup)
	requestGroups := []string{usingGroup}
	if usingGroup == "auto" {
		requestGroups = service.GetRequestAutoGroups(c, userGroup)
	}
	var config service.AutoModelConfig
	var err error
	if usingGroup == "auto" {
		config, err = service.GetAutoModelConfigForGroups(userID, userGroup, requestGroups)
	} else {
		config, err = service.GetAutoModelConfigForGroup(userID, usingGroup)
	}
	if err != nil {
		return nil, err
	}
	candidates := append([]string(nil), config.Models...)
	if config.Strategy == service.AutoModelStrategyPrice {
		promptEstimate := 1
		outputEstimate := 8192
		requestInput := billingexpr.RequestInput{Headers: make(map[string]string, len(c.Request.Header))}
		for key := range c.Request.Header {
			requestInput.Headers[key] = c.Request.Header.Get(key)
		}
		if storage, storageErr := common.GetBodyStorage(c); storageErr == nil {
			if body, bodyErr := storage.Bytes(); bodyErr == nil {
				requestInput.Body = append([]byte(nil), body...)
				promptEstimate = max(len(body)/4, 1)
				if requestedMax := gjson.GetBytes(body, "max_completion_tokens").Int(); requestedMax > 0 {
					outputEstimate = int(min(requestedMax, int64(math.MaxInt32/2)))
				} else if requestedMax := gjson.GetBytes(body, "max_output_tokens").Int(); requestedMax > 0 {
					outputEstimate = int(min(requestedMax, int64(math.MaxInt32/2)))
				} else if requestedMax := gjson.GetBytes(body, "max_tokens").Int(); requestedMax > 0 {
					outputEstimate = int(min(requestedMax, int64(math.MaxInt32/2)))
				}
			}
		}
		quotes := make(map[string]float64, len(candidates))
		for _, candidate := range candidates {
			quotes[candidate] = estimateAutoModelCost(c, userGroup, candidate, c.Request.URL.Path, promptEstimate, outputEstimate, requestInput)
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			return quotes[candidates[i]] < quotes[candidates[j]]
		})
	}
	for index, candidate := range candidates {
		common.SetContextKey(c, constant.ContextKeyAutoGroupIndex, 0)
		common.SetContextKey(c, constant.ContextKeyAutoGroupRetryIndex, 0)
		channel, _, selectErr := service.CacheGetRandomSatisfiedChannel(&service.RetryParam{
			Ctx:         c,
			TokenGroup:  usingGroup,
			ModelName:   candidate,
			RequestPath: c.Request.URL.Path,
			Retry:       common.GetPointer(0),
		})
		if selectErr != nil || channel == nil {
			continue
		}
		if err := RewriteJSONRequestModel(c, candidate); err != nil {
			return nil, err
		}
		common.SetContextKey(c, constant.ContextKeyRequestedModel, service.AutoModelName)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, candidate)
		common.SetContextKey(c, constant.ContextKeyAutoModelCandidates, candidates)
		common.SetContextKey(c, constant.ContextKeyAutoModelIndex, index)
		modelRequest.Model = candidate
		return channel, nil
	}
	if usingGroup != "auto" {
		return nil, fmt.Errorf("当前 API Key 分组 %s 中没有可用的 Auto 候选模型", usingGroup)
	}
	return nil, errors.New("全部分组中没有可用的 Auto 候选模型")
}

func estimateAutoModelCost(c *gin.Context, userGroup, modelName, requestPath string, promptTokens, outputTokens int, requestInput billingexpr.RequestInput) float64 {
	base, usePrice, exists := ratio_setting.GetModelRatioOrPrice(modelName)
	if !exists && billing_setting.GetBillingMode(modelName) != billing_setting.BillingModeTieredExpr {
		return math.Inf(1)
	}
	bestRatio := math.Inf(1)
	groups := []string{common.GetContextKeyString(c, constant.ContextKeyUsingGroup)}
	if groups[0] == "auto" {
		groups = service.GetRequestAutoGroups(c, userGroup)
	}
	for _, group := range groups {
		channel, _ := model.GetRandomSatisfiedChannel(group, modelName, 0, requestPath)
		if channel == nil {
			continue
		}
		ratio := service.GetUserGroupRatio(userGroup, group)
		if _, special := ratio_setting.GetGroupGroupRatio(userGroup, group); !special && channel.ChannelRatio != nil {
			ratio = *channel.ChannelRatio
		}
		ratio += ratio_setting.GetGroupRatioAddition(group)
		bestRatio = min(bestRatio, ratio)
	}
	if math.IsInf(bestRatio, 1) {
		return math.Inf(1)
	}
	if billing_setting.GetBillingMode(modelName) == billing_setting.BillingModeTieredExpr {
		expr, ok := billing_setting.GetBillingExpr(modelName)
		if !ok || strings.TrimSpace(expr) == "" {
			return math.Inf(1)
		}
		rawCost, _, err := billingexpr.RunExprWithRequest(expr, billingexpr.TokenParams{
			P:   float64(promptTokens),
			C:   float64(outputTokens),
			Len: float64(promptTokens),
		}, requestInput)
		if err != nil {
			return math.Inf(1)
		}
		return rawCost / 1_000_000 * common.QuotaPerUnit * bestRatio
	}
	if usePrice {
		return base * common.QuotaPerUnit * bestRatio
	}
	return base * bestRatio * (float64(promptTokens) + float64(outputTokens)*ratio_setting.GetCompletionRatio(modelName))
}

func RewriteJSONRequestModel(c *gin.Context, modelName string) error {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return err
	}
	body, err := storage.Bytes()
	if err != nil {
		return err
	}
	body, err = sjson.SetBytes(body, "model", modelName)
	if err != nil {
		return err
	}
	return common.ReplaceRequestBody(c, body)
}

func NextAutoModelCandidate(c *gin.Context) (string, bool) {
	value, ok := common.GetContextKey(c, constant.ContextKeyAutoModelCandidates)
	if !ok {
		return "", false
	}
	candidates, ok := value.([]string)
	if !ok {
		return "", false
	}
	group := common.GetContextKeyString(c, constant.ContextKeyAutoRoutingGroup)
	if group == "" {
		group = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
		if group == "" {
			group = "auto"
		}
	}
	for index := common.GetContextKeyInt(c, constant.ContextKeyAutoModelIndex) + 1; index < len(candidates); index++ {
		// Don't rewrite the request or discard an upstream error until the next
		// model has a usable channel for this user's group and incoming endpoint.
		probe := c.Copy()
		common.SetContextKey(probe, constant.ContextKeyAutoGroupIndex, 0)
		common.SetContextKey(probe, constant.ContextKeyAutoGroupRetryIndex, 0)
		ch, _, err := service.CacheGetRandomSatisfiedChannel(&service.RetryParam{Ctx: probe, TokenGroup: group,
			ModelName: candidates[index], RequestPath: c.Request.URL.Path, Retry: common.GetPointer(0)})
		if err != nil || ch == nil {
			continue
		}
		common.SetContextKey(c, constant.ContextKeyAutoModelIndex, index)
		common.SetContextKey(c, constant.ContextKeyAutoGroupIndex, 0)
		common.SetContextKey(c, constant.ContextKeyAutoGroupRetryIndex, 0)
		return candidates[index], true
	}
	return "", false
}

func channelSupportsRequestPath(channel *model.Channel, requestPath string, requestModel string) bool {
	return channel != nil && channel.SupportsRequestPath(requestPath, requestModel)
}

// getModelFromRequest 从请求中读取模型信息
// 根据 Content-Type 自动处理：
// - application/json
// - application/x-www-form-urlencoded
// - multipart/form-data
func getModelFromRequest(c *gin.Context) (*ModelRequest, error) {
	if strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
		modelRequest, err := getModelFromJSONBody(c)
		if err != nil {
			if common.IsRequestBodyTooLargeError(err) {
				return nil, err
			}
			return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
		}
		return modelRequest, nil
	}

	var modelRequest ModelRequest
	err := common.UnmarshalBodyReusable(c, &modelRequest)
	if err != nil {
		if common.IsRequestBodyTooLargeError(err) {
			return nil, err
		}
		return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
	}
	return &modelRequest, nil
}

func getModelFromJSONBody(c *gin.Context) (*ModelRequest, error) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	requestBody, err := storage.Bytes()
	if err != nil {
		return nil, err
	}
	if !gjson.ValidBytes(requestBody) {
		return nil, errors.New("invalid JSON request body")
	}

	values := gjson.GetManyBytes(requestBody, "model", "group")
	model, err := getJSONStringValue(values[0], "model")
	if err != nil {
		return nil, err
	}
	group, err := getJSONStringValue(values[1], "group")
	if err != nil {
		return nil, err
	}

	if _, seekErr := storage.Seek(0, io.SeekStart); seekErr != nil {
		return nil, seekErr
	}
	c.Request.Body = io.NopCloser(storage)

	return &ModelRequest{
		Model: model,
		Group: group,
	}, nil
}

func getJSONStringValue(result gjson.Result, field string) (string, error) {
	if !result.Exists() || result.Type == gjson.Null {
		return "", nil
	}
	if result.Type != gjson.String {
		return "", fmt.Errorf("field %s must be a string", field)
	}
	return result.String(), nil
}

func getModelRequest(c *gin.Context) (*ModelRequest, bool, error) {
	var modelRequest ModelRequest
	shouldSelectChannel := true
	var err error
	if strings.Contains(c.Request.URL.Path, "/mj/") {
		relayMode := relayconstant.Path2RelayModeMidjourney(c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeMidjourneyTaskFetch ||
			relayMode == relayconstant.RelayModeMidjourneyTaskFetchByCondition ||
			relayMode == relayconstant.RelayModeMidjourneyNotify ||
			relayMode == relayconstant.RelayModeMidjourneyTaskImageSeed {
			shouldSelectChannel = false
		} else {
			midjourneyRequest := taskdto.MidjourneyRequest{}
			err = common.UnmarshalBodyReusable(c, &midjourneyRequest)
			if err != nil {
				if common.IsRequestBodyTooLargeError(err) {
					return nil, false, err
				}
				return nil, false, errors.New(i18n.T(c, i18n.MsgDistributorInvalidMidjourney, map[string]any{"Error": err.Error()}))
			}
			midjourneyModel, mjErr, success := service.GetMjRequestModel(relayMode, &midjourneyRequest)
			if mjErr != nil {
				return nil, false, fmt.Errorf("%s", mjErr.Description)
			}
			if midjourneyModel == "" {
				if !success {
					return nil, false, fmt.Errorf("%s", i18n.T(c, i18n.MsgDistributorInvalidParseModel))
				} else {
					// task fetch, task fetch by condition, notify
					shouldSelectChannel = false
				}
			}
			modelRequest.Model = midjourneyModel
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/suno/") {
		relayMode := relayconstant.Path2RelaySuno(c.Request.Method, c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeSunoFetch ||
			relayMode == relayconstant.RelayModeSunoFetchByID {
			shouldSelectChannel = false
		} else {
			modelName := service.CoverTaskActionToModelName(constant.TaskPlatformSuno, c.Param("action"))
			modelRequest.Model = modelName
		}
		c.Set("platform", string(constant.TaskPlatformSuno))
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos/") && strings.HasSuffix(c.Request.URL.Path, "/remix") {
		relayMode := relayconstant.RelayModeVideoSubmit
		c.Set("relay_mode", relayMode)
		shouldSelectChannel = false
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos") {
		//curl https://api.openai.com/v1/videos \
		//  -H "Authorization: Bearer $OPENAI_API_KEY" \
		//  -F "model=sora-2" \
		//  -F "prompt=A calico cat playing a piano on stage"
		//	-F input_reference="@image.jpg"
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			relayMode = relayconstant.RelayModeVideoSubmit
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			if req != nil {
				modelRequest.Model = req.Model
			}
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/video/generations") {
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest.Model = req.Model
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		if _, ok := c.Get("relay_mode"); !ok {
			c.Set("relay_mode", relayMode)
		}
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1beta/models/") || strings.HasPrefix(c.Request.URL.Path, "/v1/models/") {
		// Gemini API 路径处理: /v1beta/models/gemini-2.0-flash:generateContent
		relayMode := relayconstant.RelayModeGemini
		modelName := extractModelNameFromGeminiPath(c.Request.URL.Path)
		if modelName != "" {
			modelRequest.Model = modelName
		}
		c.Set("relay_mode", relayMode)
	} else if !strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") && !strings.Contains(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest.Model = req.Model
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/realtime") {
		//wss://api.openai.com/v1/realtime?model=gpt-4o-realtime-preview-2024-10-01
		modelRequest.Model = c.Query("model")
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/moderations") {
		if modelRequest.Model == "" {
			modelRequest.Model = "text-moderation-stable"
		}
	}
	if strings.HasSuffix(c.Request.URL.Path, "embeddings") {
		if modelRequest.Model == "" {
			modelRequest.Model = c.Param("model")
		}
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/images/generations") {
		modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "dall-e")
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1/images/edits") {
		//modelRequest.Model = common.GetStringIfEmpty(c.PostForm("model"), "gpt-image-1")
		contentType := c.ContentType()
		if slices.Contains([]string{gin.MIMEPOSTForm, gin.MIMEMultipartPOSTForm}, contentType) {
			req, err := getModelFromRequest(c)
			if common.IsRequestBodyTooLargeError(err) {
				return nil, false, err
			}
			if err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
		}
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/audio") {
		relayMode := relayconstant.RelayModeAudioSpeech
		if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/speech") {

			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "tts-1")
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/translations") {
			// 先尝试从请求读取
			req, err := getModelFromRequest(c)
			if common.IsRequestBodyTooLargeError(err) {
				return nil, false, err
			}
			if err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranslation
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") {
			// 先尝试从请求读取
			req, err := getModelFromRequest(c)
			if common.IsRequestBodyTooLargeError(err) {
				return nil, false, err
			}
			if err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranscription
		}
		c.Set("relay_mode", relayMode)
	}
	if strings.HasPrefix(c.Request.URL.Path, "/pg/chat/completions") {
		// playground chat completions
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest.Model = req.Model
		modelRequest.Group = req.Group
		common.SetContextKey(c, constant.ContextKeyTokenGroup, modelRequest.Group)
	}

	return &modelRequest, shouldSelectChannel, nil
}

// 修复 #4834: GET /v1/video/generations/:task_id && /v1/video/:task_id 此前不解析 model，
// 当 token 启用「可用模型限制」时，下游 modelLimitEnable 校验会因
// modelRequest.Model 为空而误报 "This token has no access to model"。
// 从已存储的任务记录中回填 OriginModelName 即可让校验走在正确的模型上。
func getTaskOriginModelName(c *gin.Context) string {
	if !common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled) {
		return ""
	}

	taskId := c.Param("task_id")
	if taskId == "" {
		// jimeng adapter
		taskId = c.GetString("task_id")
	}
	if taskId == "" {
		return ""
	}

	userId := c.GetInt("id")
	if task, exist, err := model.GetByTaskId(userId, taskId); err == nil && exist && task != nil {
		return task.Properties.OriginModelName
	}
	return ""
}

func SetupContextForSelectedChannel(c *gin.Context, channel *model.Channel, modelName string) *types.NewAPIError {
	c.Set("original_model", modelName) // for retry
	if channel == nil {
		return types.NewError(errors.New("channel is nil"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
	common.SetContextKey(c, constant.ContextKeyChannelRatio, channel.ChannelRatio)
	common.SetContextKey(c, constant.ContextKeyChannelName, channel.Name)
	common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
	common.SetContextKey(c, constant.ContextKeyChannelCreateTime, channel.CreatedTime)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, channel.GetSetting())
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, channel.GetOtherSettings())
	paramOverride := channel.GetParamOverride()
	headerOverride := channel.GetHeaderOverride()
	if mergedParam, applied := service.ApplyChannelAffinityOverrideTemplate(c, paramOverride); applied {
		paramOverride = mergedParam
	}
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, paramOverride)
	common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, headerOverride)
	if nil != channel.OpenAIOrganization && *channel.OpenAIOrganization != "" {
		common.SetContextKey(c, constant.ContextKeyChannelOrganization, *channel.OpenAIOrganization)
	}
	common.SetContextKey(c, constant.ContextKeyChannelAutoBan, channel.GetAutoBan())
	common.SetContextKey(c, constant.ContextKeyChannelModelMapping, channel.GetModelMapping())
	common.SetContextKey(c, constant.ContextKeyChannelStatusCodeMapping, channel.GetStatusCodeMapping())

	key, index, newAPIError := channel.GetNextEnabledKey()
	if newAPIError != nil {
		return newAPIError
	}
	if channel.ChannelInfo.IsMultiKey {
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
		common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, index)
	} else {
		// 必须设置为 false，否则在重试到单个 key 的时候会导致日志显示错误
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, false)
	}
	// c.Request.Header.Set("Authorization", fmt.Sprintf("Bearer %s", key))
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, channel.GetBaseURL())

	common.SetContextKey(c, constant.ContextKeySystemPromptOverride, false)

	// TODO: api_version统一
	switch channel.Type {
	case constant.ChannelTypeAzure:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeVertexAi:
		c.Set("region", channel.Other)
	case constant.ChannelTypeXunfei:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeGemini:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeAli:
		c.Set("plugin", channel.Other)
	case constant.ChannelCloudflare:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeMokaAI:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeCoze:
		c.Set("bot_id", channel.Other)
	}
	return nil
}

// extractModelNameFromGeminiPath 从 Gemini API URL 路径中提取模型名
// 输入格式: /v1beta/models/gemini-2.0-flash:generateContent
// 输出: gemini-2.0-flash
func extractModelNameFromGeminiPath(path string) string {
	// 查找 "/models/" 的位置
	modelsPrefix := "/models/"
	modelsIndex := strings.Index(path, modelsPrefix)
	if modelsIndex == -1 {
		return ""
	}

	// 从 "/models/" 之后开始提取
	startIndex := modelsIndex + len(modelsPrefix)
	if startIndex >= len(path) {
		return ""
	}

	// 查找 ":" 的位置，模型名在 ":" 之前
	colonIndex := strings.Index(path[startIndex:], ":")
	if colonIndex == -1 {
		// 如果没有找到 ":"，返回从 "/models/" 到路径结尾的部分
		return path[startIndex:]
	}

	// 返回模型名部分
	return path[startIndex : startIndex+colonIndex]
}
