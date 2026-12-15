package controller

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func relayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits:
		err = relay.ImageHelper(c, info)
	case relayconstant.RelayModeAudioSpeech:
		fallthrough
	case relayconstant.RelayModeAudioTranslation:
		fallthrough
	case relayconstant.RelayModeAudioTranscription:
		err = relay.AudioHelper(c, info)
	case relayconstant.RelayModeRerank:
		err = relay.RerankHelper(c, info)
	case relayconstant.RelayModeEmbeddings:
		err = relay.EmbeddingHelper(c, info)
	case relayconstant.RelayModeResponses, relayconstant.RelayModeResponsesCompact:
		err = relay.ResponsesHelper(c, info)
	case relayconstant.RelayModeAlphaSearch:
		err = relay.AlphaSearchHelper(c, info)
	default:
		err = relay.TextHelper(c, info)
	}
	return err
}

func geminiRelayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	if strings.Contains(c.Request.URL.Path, "embed") {
		err = relay.GeminiEmbeddingHandler(c, info)
	} else {
		err = relay.GeminiHelper(c, info)
	}
	return err
}

func Relay(c *gin.Context, relayFormat types.RelayFormat) {

	requestId := c.GetString(common.RequestIdKey)
	common.SetContextKey(c, constant.ContextKeyChannelStatusRequestID, common.GetUUID())
	//group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	//originalModel := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)

	var (
		newAPIError *types.NewAPIError
		ws          *websocket.Conn
	)

	if relayFormat == types.RelayFormatOpenAIRealtime {
		var err error
		ws, err = upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			helper.WssError(c, ws, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry()).ToOpenAIError())
			return
		}
		defer ws.Close()
	}

	defer func() {
		if newAPIError != nil {
			logger.LogError(c, fmt.Sprintf("relay error: %s", common.LocalLogPreview(newAPIError.Error())))
			clientError := clientFacingRelayError(newAPIError, common.GetContextKeyBool(c, constant.ContextKeyUpstreamRequestAttempted))
			if clientError == newAPIError {
				clientError.SetMessage(common.MessageWithRequestId(clientError.Error(), requestId))
			}
			switch relayFormat {
			case types.RelayFormatOpenAIRealtime:
				helper.WssError(c, ws, clientError.ToOpenAIError())
			case types.RelayFormatClaude:
				c.JSON(clientError.StatusCode, gin.H{
					"type":  "error",
					"error": clientError.ToClaudeError(),
				})
			default:
				c.JSON(clientError.StatusCode, gin.H{
					"error": clientError.ToOpenAIError(),
				})
			}
		}
	}()

	request, err := helper.GetAndValidateRequest(c, relayFormat)
	if err != nil {
		// Map "request body too large" to 413 so clients can handle it correctly
		if common.IsRequestBodyTooLargeError(err) || errors.Is(err, common.ErrRequestBodyTooLarge) {
			newAPIError = types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
		} else {
			newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest)
		}
		return
	}

	relayInfo, err := relaycommon.GenRelayInfo(c, relayFormat, request, ws)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeGenRelayInfoFailed)
		return
	}
	freeTranslation := common.GetContextKeyBool(c, constant.ContextKeyStudioFreeTranslation)
	if freeTranslation && (relayInfo.TokenGroup != "每日共享" || relayInfo.OriginModelName != "gpt-6-luna") {
		newAPIError = studioFreeTranslationUnavailable()
		return
	}
	defer func() {
		if newAPIError != nil {
			service.RefundDailyTokenPool(c, relayInfo)
		}
	}()
	if newAPIError = service.PrepareDailyTokenPoolBilling(c, relayInfo); newAPIError != nil {
		return
	}
	if freeTranslation && !relayInfo.DailyTokenPoolFree {
		newAPIError = studioFreeTranslationUnavailable()
		return
	}

	needSensitiveCheck := setting.ShouldCheckPromptSensitive()
	needCountToken := constant.CountToken
	// Avoid building huge CombineText (strings.Join) when token counting and sensitive check are both disabled.
	var meta *types.TokenCountMeta
	if needSensitiveCheck || needCountToken {
		meta = request.GetTokenCountMeta()
	} else {
		meta = fastTokenCountMetaForPricing(request)
	}

	if needSensitiveCheck && meta != nil {
		contains, words := service.CheckSensitiveText(meta.CombineText)
		if contains {
			logger.LogWarn(c, fmt.Sprintf("user sensitive words detected: %s", strings.Join(words, ", ")))
			newAPIError = types.NewError(err, types.ErrorCodeSensitiveWordsDetected)
			return
		}
	}

	tokens, err := service.EstimateRequestToken(c, meta, relayInfo)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeCountTokenFailed)
		return
	}

	relayInfo.SetEstimatePromptTokens(tokens)

	priceData, err := helper.ModelPriceHelper(c, relayInfo, tokens, meta)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithStatusCode(http.StatusBadRequest))
		return
	}
	if freeTranslation && priceData.GroupRatioInfo.GroupRatio != 0 {
		newAPIError = studioFreeTranslationUnavailable()
		return
	}

	// common.SetContextKey(c, constant.ContextKeyTokenCountMeta, meta)

	if priceData.FreeModel || freeTranslation {
		logger.LogInfo(c, fmt.Sprintf("模型 %s 免费，跳过预扣费", relayInfo.OriginModelName))
	} else {
		newAPIError = service.PreConsumeBilling(c, priceData.QuotaToPreConsume, relayInfo)
		if newAPIError != nil {
			return
		}
	}

	defer func() {
		// Only return quota if downstream failed and quota was actually pre-consumed
		if newAPIError != nil {
			newAPIError = service.NormalizeViolationFeeError(newAPIError)
			if relayInfo.Billing != nil {
				relayInfo.Billing.Refund(c)
			}
			service.ChargeViolationFeeIfNeeded(c, relayInfo, newAPIError)
		}
	}()

	retryParam := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  getAutoModelRetryGroup(c, relayInfo.TokenGroup),
		ModelName:   relayInfo.OriginModelName,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}
	relayInfo.RetryIndex = 0
	relayInfo.LastError = nil

	maxRetryTimes := common.RetryTimes
	groupCount := 1
	if retryParam.TokenGroup == "auto" {
		groupCount = len(service.GetRequestAutoGroups(c, relayInfo.UserGroup))
	}
	if value, ok := common.GetContextKey(c, constant.ContextKeyAutoModelCandidates); ok {
		if candidates, valid := value.([]string); valid {
			maxRetryTimes = max(maxRetryTimes, groupCount*len(candidates)-1)
		}
	}
	for ; retryParam.GetRetry() <= maxRetryTimes; retryParam.IncreaseRetry() {
		if freeTranslation && c.Request.Context().Err() != nil {
			return
		}
		relayInfo.RetryIndex = retryParam.GetRetry()
		common.SetContextKey(c, constant.ContextKeyUpstreamRequestAttempted, false)
		var channel *model.Channel
		var channelErr *types.NewAPIError
		var keyIndex int
		keyAcquired := false
		for selectionAttempt := 0; selectionAttempt < 3; selectionAttempt++ {
			if selectionAttempt == 0 {
				channel, channelErr = getChannel(c, relayInfo, retryParam)
			} else {
				var selectGroup string
				var selectErr error
				channel, selectGroup, selectErr = service.CacheGetRandomSatisfiedChannel(retryParam)
				if selectErr != nil {
					channelErr = types.NewError(fmt.Errorf("获取分组 %s 下模型 %s 的可用渠道失败（busy retry）: %s", selectGroup, relayInfo.OriginModelName, selectErr.Error()), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
				} else if channel == nil {
					channelErr = types.NewError(fmt.Errorf("分组 %s 下模型 %s 当前没有可用渠道（busy retry）", selectGroup, relayInfo.OriginModelName), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
				} else {
					channelErr = middleware.SetupContextForSelectedChannel(c, channel, relayInfo.OriginModelName)
					if channelErr == nil {
						relayInfo.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, relayInfo)
					}
				}
			}
			if channelErr != nil {
				logger.LogError(c, channelErr.Error())
				newAPIError = channelErr
				break
			}

			preferredKeyIndex := common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
			keyIndex, keyAcquired = model.AcquireBestChannelKey(channel, preferredKeyIndex)
			if keyAcquired {
				break
			}
			if _, specific := c.Get("specific_channel_id"); specific || selectionAttempt == 2 {
				newAPIError = types.NewError(fmt.Errorf("channel %d has no available key", channel.Id), types.ErrorCodeGetChannelFailed)
				break
			}
		}
		if newAPIError != nil {
			break
		}
		addUsedChannel(c, channel.Id)
		attemptStart := time.Now()
		released := false
		releaseAttempt := func() {
			if released {
				return
			}
			released = true
			attemptFirstResponse := time.Duration(0)
			if relayInfo.FirstResponseTime.After(attemptStart) {
				attemptFirstResponse = relayInfo.FirstResponseTime.Sub(attemptStart)
			}
			model.ReleaseChannelKey(channel.Id, keyIndex, newAPIError == nil, attemptFirstResponse, time.Since(attemptStart))
			recordUserChannelStatus(c, relayInfo, channel, newAPIError == nil, time.Since(attemptStart), newAPIError)
		}
		if poolBillingErr := service.PrepareDailyTokenPoolBilling(c, relayInfo); poolBillingErr != nil {
			newAPIError = poolBillingErr
			releaseAttempt()
			break
		}
		if billingErr := prepareSelectedChannelBilling(c, relayInfo, tokens, meta); billingErr != nil {
			newAPIError = billingErr
			releaseAttempt()
			break
		}
		if poolErr := service.ReserveDailyTokenPool(c, relayInfo, channel); poolErr != nil {
			newAPIError = poolErr
			releaseAttempt()
			break
		}
		if channel.ChannelInfo.IsMultiKey {
			keys := channel.GetKeys()
			common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, keyIndex)
			common.SetContextKey(c, constant.ContextKeyChannelKey, keys[keyIndex])
		}
		defer releaseAttempt()

		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			// Ensure consistent 413 for oversized bodies even when error occurs later (e.g., retry path)
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
			} else {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			releaseAttempt()
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)

		switch relayFormat {
		case types.RelayFormatOpenAIRealtime:
			newAPIError = relay.WssHelper(c, relayInfo)
		case types.RelayFormatClaude:
			newAPIError = relay.ClaudeHelper(c, relayInfo)
		case types.RelayFormatGemini:
			newAPIError = geminiRelayHandler(c, relayInfo)
		default:
			newAPIError = relayHandler(c, relayInfo)
		}
		releaseAttempt()

		if newAPIError != nil {
			service.RefundDailyTokenPool(c, relayInfo)
		}
		if freeTranslation && c.Request.Context().Err() != nil {
			newAPIError = nil
			return
		}
		if newAPIError == nil {
			relayInfo.LastError = nil
			return
		}

		newAPIError = service.NormalizeViolationFeeError(newAPIError)
		relayInfo.LastError = newAPIError

		processChannelError(c, *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()), newAPIError)

		if !shouldRetry(c, newAPIError, maxRetryTimes-retryParam.GetRetry()) {
			break
		}
		if retryParam.TokenGroup == "auto" {
			groupIndex := common.GetContextKeyInt(c, constant.ContextKeyAutoGroupIndex)
			groups := service.GetRequestAutoGroups(c, relayInfo.UserGroup)
			if groupIndex+1 < len(groups) {
				common.SetContextKey(c, constant.ContextKeyAutoGroupIndex, groupIndex+1)
				common.SetContextKey(c, constant.ContextKeyAutoGroupRetryIndex, retryParam.GetRetry()+1)
				newAPIError = nil
				continue
			}
		}
		if nextModel, ok := middleware.NextAutoModelCandidate(c); ok {
			if err := applyAutoModelCandidate(c, relayInfo, retryParam, nextModel); err != nil {
				newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
				break
			}
			common.SetContextKey(c, constant.ContextKeyAutoGroupRetryIndex, retryParam.GetRetry()+1)
			newAPIError = nil
			continue
		}
		break
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}
	if newAPIError != nil {
		gopool.Go(func() {
			perfmetrics.RecordRelaySample(relayInfo, false, 0)
		})
	}
}

func getAutoModelRetryGroup(c *gin.Context, tokenGroup string) string {
	if common.GetContextKeyString(c, constant.ContextKeyRequestedModel) != service.AutoModelName {
		return tokenGroup
	}
	if group := common.GetContextKeyString(c, constant.ContextKeyAutoRoutingGroup); group != "" {
		return group
	}
	if group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup); group != "" {
		return group
	}
	return tokenGroup
}

func studioFreeTranslationUnavailable() *types.NewAPIError {
	return types.NewErrorWithStatusCode(errors.New("free prompt translation is unavailable"), types.ErrorCodeInvalidRequest, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
}

func prepareSelectedChannelBilling(c *gin.Context, info *relaycommon.RelayInfo, tokens int, meta *types.TokenCountMeta) *types.NewAPIError {
	if common.GetContextKeyBool(c, constant.ContextKeyStudioFreeTranslation) {
		// Reprice the selected channel before use. A channel override must not
		// turn the zero-cost request into a wallet or subscription reservation.
		info.TieredBillingSnapshot = nil
		info.BillingRequestInput = nil
		price, err := helper.ModelPriceHelper(c, info, tokens, meta)
		if err != nil || !info.DailyTokenPoolFree || price.GroupRatioInfo.GroupRatio != 0 {
			return studioFreeTranslationUnavailable()
		}
		return nil
	}
	if info.TokenFastMode {
		// Fast eligibility depends on the channel selected for this attempt. Do
		// not initialize ChannelMeta during initial pricing because nil is the
		// sentinel that preserves the distributor-selected first channel.
		info.InitChannelMeta(c)
		if err := helper.ModelMappedHelper(c, info, nil); err != nil {
			return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
		}
		info.ConfigureFastMode()
	}
	if !info.TokenFastMode && info.TieredBillingSnapshot != nil && info.TieredBillingSnapshot.ModelName == info.OriginModelName {
		return service.PrepareTieredBillingForSelectedGroup(c, info)
	}
	// Initial Fast intent may have normalized the quote before channel selection.
	// Reprice it even when this channel cannot apply Fast, using the original body.
	if info.RetryIndex == 0 && !info.FastMode && !info.TokenFastMode {
		return nil
	}
	// A retry may select a different model. Clear model-specific expression state
	// before repricing so a previous tiered model cannot leak into settlement.
	info.TieredBillingSnapshot = nil
	info.BillingRequestInput = nil
	if _, err := helper.ModelPriceHelper(c, info, tokens, meta); err != nil {
		return types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithSkipRetry())
	}
	if info.PriceData.FreeModel {
		return nil
	}
	if info.Billing == nil {
		return service.PreConsumeBilling(c, info.PriceData.QuotaToPreConsume, info)
	}
	if err := info.Billing.Reserve(info.PriceData.QuotaToPreConsume); err != nil {
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
	info.FinalPreConsumedQuota = info.Billing.GetPreConsumedQuota()
	return nil
}

func clientFacingRelayError(err *types.NewAPIError, upstreamRequestAttempted bool) *types.NewAPIError {
	if err == nil || !upstreamRequestAttempted || err.StatusCode == http.StatusTooManyRequests || err.StatusCode/100 == 5 {
		return err
	}
	if err.StatusCode == http.StatusRequestEntityTooLarge {
		return types.WithOpenAIError(types.OpenAIError{
			Message: "Request body is too large for the upstream service. Reduce image attachments or conversation size before resending.",
			Type:    "invalid_request_error",
			Code:    "request_body_too_large",
		}, http.StatusRequestEntityTooLarge)
	}
	if code := err.ToOpenAIError().Code; err.StatusCode == http.StatusBadRequest &&
		(code == "content_policy_violation" || code == "moderation_blocked") {
		return types.WithOpenAIError(types.OpenAIError{
			Message: "The request was rejected by upstream content policy",
			Type:    "invalid_request_error",
			Code:    "content_policy_violation",
		}, http.StatusBadRequest)
	}
	return types.WithOpenAIError(types.OpenAIError{
		Message: "上游服务暂不可用",
		Type:    "upstream_error",
		Code:    "upstream_service_unavailable",
	}, http.StatusServiceUnavailable)
}

var upgrader = websocket.Upgrader{
	Subprotocols: []string{"realtime"}, // WS 握手支持的协议，如果有使用 Sec-WebSocket-Protocol，则必须在此声明对应的 Protocol TODO add other protocol
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许跨域
	},
}

func addUsedChannel(c *gin.Context, channelId int) {
	useChannel := c.GetStringSlice("use_channel")
	useChannel = append(useChannel, fmt.Sprintf("%d", channelId))
	c.Set("use_channel", useChannel)
}

func fastTokenCountMetaForPricing(request dto.Request) *types.TokenCountMeta {
	if request == nil {
		return &types.TokenCountMeta{}
	}
	meta := &types.TokenCountMeta{
		TokenType: types.TokenTypeTokenizer,
	}
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		maxCompletionTokens := lo.FromPtrOr(r.MaxCompletionTokens, uint(0))
		maxTokens := lo.FromPtrOr(r.MaxTokens, uint(0))
		if maxCompletionTokens > maxTokens {
			meta.MaxTokens = int(maxCompletionTokens)
		} else {
			meta.MaxTokens = int(maxTokens)
		}
	case *dto.OpenAIResponsesRequest:
		meta.MaxTokens = int(lo.FromPtrOr(r.MaxOutputTokens, uint(0)))
	case *dto.ClaudeRequest:
		meta.MaxTokens = int(lo.FromPtr(r.MaxTokens))
	case *dto.ImageRequest:
		// Pricing for image requests depends on ImagePriceRatio; safe to compute even when CountToken is disabled.
		return r.GetTokenCountMeta()
	default:
		// Best-effort: leave CombineText empty to avoid large allocations.
	}
	return meta
}

func getChannel(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam) (*model.Channel, *types.NewAPIError) {
	if info.ChannelMeta == nil {
		autoBan := c.GetBool("auto_ban")
		autoBanInt := 1
		if !autoBan {
			autoBanInt = 0
		}
		return &model.Channel{
			Id:      c.GetInt("channel_id"),
			Type:    c.GetInt("channel_type"),
			Name:    c.GetString("channel_name"),
			AutoBan: &autoBanInt,
		}, nil
	}
	channel, selectGroup, err := service.CacheGetRandomSatisfiedChannel(retryParam)
	for err == nil && channel == nil {
		nextModel, ok := middleware.NextAutoModelCandidate(c)
		if !ok {
			break
		}
		if err := applyAutoModelCandidate(c, info, retryParam, nextModel); err != nil {
			return nil, types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
		}
		channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(retryParam)
	}
	if err != nil {
		return nil, types.NewError(fmt.Errorf("获取分组 %s 下模型 %s 的可用渠道失败（retry）: %s", selectGroup, info.OriginModelName, err.Error()), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if channel == nil {
		return nil, types.NewError(fmt.Errorf("分组 %s 下模型 %s 的可用渠道不存在（retry）", selectGroup, info.OriginModelName), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}

	newAPIError := middleware.SetupContextForSelectedChannel(c, channel, info.OriginModelName)
	if newAPIError != nil {
		return nil, newAPIError
	}
	info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)
	return channel, nil
}

func applyAutoModelCandidate(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam, modelName string) error {
	if err := middleware.RewriteJSONRequestModel(c, modelName); err != nil {
		return err
	}
	info.Request.SetModelName(modelName)
	info.OriginModelName = modelName
	retryParam.ModelName = modelName
	common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
	common.SetContextKey(c, constant.ContextKeyAutoGroupRetryIndex, retryParam.GetRetry())
	return nil
}

func shouldRetry(c *gin.Context, openaiErr *types.NewAPIError, retryTimes int) bool {
	if common.GetContextKeyString(c, constant.ContextKeyStudioJobID) != "" {
		return false
	}
	if openaiErr == nil {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if types.IsChannelError(openaiErr) {
		return true
	}
	if types.IsSkipRetryError(openaiErr) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	code := openaiErr.StatusCode
	if code >= 200 && code < 300 {
		return false
	}
	if code < 100 || code > 599 {
		return true
	}
	if operation_setting.IsAlwaysSkipRetryCode(openaiErr.GetErrorCode()) {
		return false
	}
	return operation_setting.ShouldRetryByStatusCode(code)
}

func processChannelError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError) {
	logger.LogError(c, fmt.Sprintf("channel error (channel #%d, status code: %d): %s", channelError.ChannelId, err.StatusCode, common.LocalLogPreview(err.Error())))
	// 不要使用context获取渠道信息，异步处理时可能会出现渠道信息不一致的情况
	// do not use context to get channel info, there may be inconsistent channel info when processing asynchronously
	if service.ShouldDisableChannel(err) && channelError.AutoBan {
		gopool.Go(func() {
			service.DisableChannel(channelError, err.ErrorWithStatusCode())
		})
	}

	if constant.ErrorLogEnabled && types.IsRecordErrorLog(err) {
		// 保存错误日志到mysql中
		userId := c.GetInt("id")
		tokenName := c.GetString("token_name")
		modelName := c.GetString("original_model")
		tokenId := c.GetInt("token_id")
		userGroup := c.GetString("group")
		channelId := c.GetInt("channel_id")
		other := make(map[string]interface{})
		if c.Request != nil && c.Request.URL != nil {
			other["request_path"] = c.Request.URL.Path
		}
		other["error_type"] = err.GetErrorType()
		other["error_code"] = err.GetErrorCode()
		other["status_code"] = err.StatusCode
		other["channel_id"] = channelId
		other["channel_name"] = c.GetString("channel_name")
		other["channel_type"] = c.GetInt("channel_type")
		adminInfo := make(map[string]interface{})
		adminInfo["use_channel"] = c.GetStringSlice("use_channel")
		isMultiKey := common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey)
		if isMultiKey {
			adminInfo["is_multi_key"] = true
			adminInfo["multi_key_index"] = common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
		}
		service.AppendChannelAffinityAdminInfo(c, adminInfo)
		other["admin_info"] = adminInfo
		startTime := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime)
		if startTime.IsZero() {
			startTime = time.Now()
		}
		useTimeSeconds := int(time.Since(startTime).Seconds())
		model.RecordErrorLog(c, userId, channelId, modelName, tokenName, err.MaskSensitiveErrorWithStatusCode(), tokenId, useTimeSeconds, common.GetContextKeyBool(c, constant.ContextKeyIsStream), userGroup, other)
	}

}

func RelayMidjourney(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatMjProxy, nil, nil)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"description": fmt.Sprintf("failed to generate relay info: %s", err.Error()),
			"type":        "upstream_error",
			"code":        4,
		})
		return
	}

	var mjErr *taskdto.MidjourneyResponse
	switch relayInfo.RelayMode {
	case relayconstant.RelayModeMidjourneyNotify:
		mjErr = relay.RelayMidjourneyNotify(c)
	case relayconstant.RelayModeMidjourneyTaskFetch, relayconstant.RelayModeMidjourneyTaskFetchByCondition:
		mjErr = relay.RelayMidjourneyTask(c, relayInfo.RelayMode)
	case relayconstant.RelayModeMidjourneyTaskImageSeed:
		mjErr = relay.RelayMidjourneyTaskImageSeed(c)
	case relayconstant.RelayModeSwapFace:
		mjErr = relay.RelaySwapFace(c, relayInfo)
	default:
		mjErr = relay.RelayMidjourneySubmit(c, relayInfo)
	}
	//err = relayMidjourneySubmit(c, relayMode)
	log.Println(mjErr)
	if mjErr != nil {
		statusCode := http.StatusBadRequest
		if mjErr.Code == 30 {
			mjErr.Result = "当前分组负载已饱和，请稍后再试，或升级账户以提升服务质量。"
			statusCode = http.StatusTooManyRequests
		}
		c.JSON(statusCode, gin.H{
			"description": fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result),
			"type":        "upstream_error",
			"code":        mjErr.Code,
		})
		channelId := c.GetInt("channel_id")
		logger.LogError(c, fmt.Sprintf("relay error (channel #%d, status code %d): %s", channelId, statusCode, fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result)))
	}
}

func RelayNotImplemented(c *gin.Context) {
	err := types.OpenAIError{
		Message: "API not implemented",
		Type:    "new_api_error",
		Param:   "",
		Code:    "api_not_implemented",
	}
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": err,
	})
}

func RelayNotFound(c *gin.Context) {
	err := types.OpenAIError{
		Message: fmt.Sprintf("Invalid URL (%s %s)", c.Request.Method, c.Request.URL.Path),
		Type:    "invalid_request_error",
		Param:   "",
		Code:    "",
	}
	c.JSON(http.StatusNotFound, gin.H{
		"error": err,
	})
}

func RelayTaskFetch(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if taskErr := relay.RelayTaskFetch(c, relayInfo.RelayMode); taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

func RelayTask(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}

	if taskErr := relay.ResolveOriginTask(c, relayInfo); taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}
	if taskID := common.GetContextKeyString(c, constant.ContextKeyStudioNativeTaskID); taskID != "" {
		relayInfo.PublicTaskID = taskID
	}

	var result *relay.TaskSubmitResult
	var taskErr *taskdto.TaskError
	defer func() {
		if taskErr != nil && relayInfo.Billing != nil {
			relayInfo.Billing.Refund(c)
		}
	}()

	retryParam := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  relayInfo.TokenGroup,
		ModelName:   relayInfo.OriginModelName,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}

	for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
		var channel *model.Channel

		if lockedCh, ok := relayInfo.LockedChannel.(*model.Channel); ok && lockedCh != nil {
			channel = lockedCh
			if retryParam.GetRetry() > 0 {
				if setupErr := middleware.SetupContextForSelectedChannel(c, channel, relayInfo.OriginModelName); setupErr != nil {
					taskErr = service.TaskErrorWrapperLocal(setupErr.Err, "setup_locked_channel_failed", http.StatusInternalServerError)
					break
				}
			}
		} else {
			var channelErr *types.NewAPIError
			channel, channelErr = getChannel(c, relayInfo, retryParam)
			if channelErr != nil {
				logger.LogError(c, channelErr.Error())
				taskErr = service.TaskErrorWrapperLocal(channelErr.Err, "get_channel_failed", http.StatusInternalServerError)
				break
			}
		}

		addUsedChannel(c, channel.Id)
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusRequestEntityTooLarge)
			} else {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusBadRequest)
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)

		result, taskErr = relay.RelayTaskSubmit(c, relayInfo)
		if taskErr == nil {
			break
		}

		if !taskErr.LocalError {
			processChannelError(c,
				*types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey,
					common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()),
				types.NewOpenAIError(taskErr.Error, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode))
		}

		// An ambiguous ZBC submission must be reconciled with the original token and operation ID.
		if model.IsZBCAPIVideoRoute(channel.Id, channel.GetBaseURL()) ||
			!shouldRetryTaskRelay(c, channel.Id, taskErr, common.RetryTimes-retryParam.GetRetry()) {
			break
		}
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}

	// ── 成功：结算 + 日志 + 插入任务 ──
	if taskErr == nil {
		if settleErr := service.SettleBilling(c, relayInfo, result.Quota); settleErr != nil {
			common.SysError("settle task billing error: " + settleErr.Error())
		}
		service.LogTaskConsumption(c, relayInfo)

		task := model.InitTask(result.Platform, relayInfo)
		task.PrivateData.UpstreamTaskID = result.UpstreamTaskID
		task.PrivateData.BillingSource = relayInfo.BillingSource
		task.PrivateData.SubscriptionId = relayInfo.SubscriptionId
		task.PrivateData.TokenId = relayInfo.TokenId
		task.PrivateData.NodeName = common.NodeName
		task.PrivateData.BillingContext = &model.TaskBillingContext{
			RatioInfo:       &relayInfo.PriceData.GroupRatioInfo,
			ModelPrice:      relayInfo.PriceData.ModelPrice,
			GroupRatio:      relayInfo.PriceData.GroupRatioInfo.GroupRatio,
			ModelRatio:      relayInfo.PriceData.ModelRatio,
			OtherRatios:     relayInfo.PriceData.OtherRatios(),
			OriginModelName: relayInfo.OriginModelName,
			PerCallBilling:  common.StringsContains(constant.TaskPricePatches, relayInfo.OriginModelName) || relayInfo.PriceData.UsePrice,
		}
		task.Quota = result.Quota
		task.Data = result.TaskData
		task.Action = relayInfo.Action
		if insertErr := task.Insert(); insertErr != nil {
			common.SysError("insert task error: " + insertErr.Error())
		}
	}

	if taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

// respondTaskError 统一输出 Task 错误响应（含 429 限流提示改写）
func respondTaskError(c *gin.Context, taskErr *taskdto.TaskError) {
	if taskErr.StatusCode == http.StatusTooManyRequests {
		taskErr.Message = "当前分组上游负载已饱和，请稍后再试"
	}
	c.JSON(taskErr.StatusCode, taskErr)
}

func shouldRetryTaskRelay(c *gin.Context, channelId int, taskErr *taskdto.TaskError, retryTimes int) bool {
	if common.GetContextKeyString(c, constant.ContextKeyStudioJobID) != "" {
		return false
	}
	if taskErr == nil {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	if taskErr.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if taskErr.StatusCode == 307 {
		return true
	}
	if taskErr.StatusCode/100 == 5 {
		// 超时不重试
		if operation_setting.IsAlwaysSkipRetryStatusCode(taskErr.StatusCode) {
			return false
		}
		return true
	}
	if taskErr.StatusCode == http.StatusBadRequest {
		return false
	}
	if taskErr.StatusCode == 408 {
		// azure处理超时不重试
		return false
	}
	if taskErr.LocalError {
		return false
	}
	if taskErr.StatusCode/100 == 2 {
		return false
	}
	return true
}
