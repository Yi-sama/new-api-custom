package helper

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func modelPriceNotConfiguredError(c *gin.Context, modelName string, userId int) error {
	key := i18n.MsgRelayModelPriceNotConfigured
	if model.IsAdmin(userId) {
		key = i18n.MsgRelayModelPriceNotConfiguredAdmin
	}
	return errors.New(i18n.T(c, key, map[string]any{"Model": modelName}))
}

// HandleGroupRatio checks for "auto_group" in the context and updates the group ratio and relayInfo.UsingGroup if present
func HandleGroupRatio(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) hosttypes.GroupRatioInfo {
	groupRatioInfo := hosttypes.GroupRatioInfo{
		GroupRatio:        1.0, // default ratio
		GroupSpecialRatio: -1,
	}
	if ratio, ok := common.GetContextKeyType[*float64](ctx, constant.ContextKeyChannelRatio); ok && ratio != nil {
		value := *ratio
		groupRatioInfo.ChannelRatio = &value
	}

	// check auto group
	autoGroup, exists := ctx.Get("auto_group")
	if exists {
		logger.LogDebug(ctx, "final group: %s", autoGroup)
		relayInfo.UsingGroup = autoGroup.(string)
	}

	// check user group special ratio
	userGroupRatio, ok := ratio_setting.GetGroupGroupRatio(relayInfo.UserGroup, relayInfo.UsingGroup)
	if ok {
		// user group special ratio
		groupRatioInfo.GroupSpecialRatio = userGroupRatio
		groupRatioInfo.GroupRatio = userGroupRatio
		groupRatioInfo.HasSpecialRatio = true
	} else if groupRatioInfo.ChannelRatio != nil {
		groupRatioInfo.GroupRatio = *groupRatioInfo.ChannelRatio
	} else {
		// normal group ratio
		groupRatioInfo.GroupRatio = ratio_setting.GetGroupRatio(relayInfo.UsingGroup)
	}
	groupRatioInfo.GroupRatioAddition = ratio_setting.GetGroupRatioAddition(relayInfo.UsingGroup)
	groupRatioInfo.GroupRatio += groupRatioInfo.GroupRatioAddition

	return groupRatioInfo
}

func ModelPriceHelper(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta) (hosttypes.PriceData, error) {
	if info != nil {
		if matched := resolveBillingModelName(info.GetOriginModelName()); matched != "" && matched != info.OriginModelName {
			info.BillingModelName = matched
		}
	}
	billingModelName := info.GetBillingModelName()
	modelPrice, usePrice := ratio_setting.GetRawModelPrice(billingModelName, false)
	if usePrice {
		var err error
		modelPrice, err = osodmImagePrice(c, info, modelPrice)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
	}

	groupRatioInfo := HandleGroupRatio(c, info)

	// Check if this model uses tiered_expr billing
	if billing_setting.GetBillingMode(billingModelName) == billing_setting.BillingModeTieredExpr {
		return modelPriceHelperTiered(c, info, billingModelName, promptTokens, groupRatioInfo)
	}

	var preConsumedQuota int
	var modelRatio float64
	var completionRatio float64
	var cacheRatio float64
	var imageRatio float64
	var cacheCreationRatio float64
	var cacheCreationRatio5m float64
	var cacheCreationRatio1h float64
	var cacheCreationRatio12h float64
	var audioRatio float64
	var audioCompletionRatio float64
	var freeModel bool
	if !usePrice {
		preConsumeMultiplier, err := operation_setting.InputPreConsumeMultiplier()
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		preConsumedTokens := float64(promptTokens) * preConsumeMultiplier
		var success bool
		var matchName string
		modelRatio, success, matchName = ratio_setting.GetModelRatio(billingModelName)
		if !success {
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !acceptUnsetRatio {
				return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, matchName, info.UserId)
			}
		}
		completionRatio = ratio_setting.GetCompletionRatio(billingModelName)
		cacheRatio, _ = ratio_setting.GetCacheRatio(billingModelName)
		cacheCreationRatio, _ = ratio_setting.GetCreateCacheRatio(billingModelName)
		cacheCreationRatio5m = cacheCreationRatio
		// 固定1h和5min缓存写入价格的比例
		cacheCreationRatio1h = cacheCreationRatio * hosttypes.ClaudeCacheCreation1hMultiplier
		cacheCreationRatio12h = cacheCreationRatio * hosttypes.OpenAICacheCreation12hMultiplier
		imageRatio, _ = ratio_setting.GetImageRatio(billingModelName)
		audioRatio = ratio_setting.GetAudioRatio(billingModelName)
		audioCompletionRatio = ratio_setting.GetAudioCompletionRatio(billingModelName)
		ratio := modelRatio * groupRatioInfo.GroupRatio
		quota, err := common.QuotaFromFloatStrict(preConsumedTokens * ratio)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		preConsumedQuota = quota
		if _, image := info.Request.(*dto.ImageRequest); image {
			info.ImageQuotaBeforeGroup = preConsumedTokens * modelRatio
		}
	} else {
		// Images can use a custom billing name or arrive before the relay
		// format is set. Their validated quantity is not a per-call price.
		_, imageRequest := info.Request.(*dto.ImageRequest)
		imageCount, hasImageCount := meta.BillingRatios["n"]
		if hasImageCount && (!(imageCount >= 1 && imageCount <= dto.MaxImageN) || math.Trunc(imageCount) != imageCount) {
			return hosttypes.PriceData{}, fmt.Errorf("n must be an integer between 1 and %d", dto.MaxImageN)
		}
		imagePrice := imageRequest || hasImageCount || info.RelayFormat == types.RelayFormatOpenAIImage
		if !math.IsNaN(modelPrice) && !math.IsInf(modelPrice, 0) &&
			!math.IsNaN(meta.ImagePriceRatio) && !math.IsInf(meta.ImagePriceRatio, 0) {
			unitPrice := decimal.NewFromFloat(modelPrice)
			if meta.ImagePriceRatio != 0 {
				unitPrice = unitPrice.Mul(decimal.NewFromFloat(meta.ImagePriceRatio))
			}
			if !imagePrice && !common.IsUnroundedPriceModel(info.OriginModelName) && !common.IsUnroundedPriceModel(billingModelName) {
				unitPrice = common.RoundUnitPrice(unitPrice, "request")
			}
			modelPrice = unitPrice.InexactFloat64()
		} else if meta.ImagePriceRatio != 0 {
			modelPrice *= meta.ImagePriceRatio
		}
		if imageRequest {
			info.ImageQuotaBeforeGroup = modelPrice * common.QuotaPerUnit
		}
	}

	// check if free model pre-consume is disabled
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		// if model price or ratio is 0, do not pre-consume quota
		if groupRatioInfo.GroupRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		} else if usePrice {
			if modelPrice == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		} else {
			if modelRatio == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		}
	}

	priceData := hosttypes.PriceData{
		FreeModel:             freeModel,
		ModelPrice:            modelPrice,
		ModelRatio:            modelRatio,
		CompletionRatio:       completionRatio,
		GroupRatioInfo:        groupRatioInfo,
		UsePrice:              usePrice,
		CacheRatio:            cacheRatio,
		ImageRatio:            imageRatio,
		AudioRatio:            audioRatio,
		AudioCompletionRatio:  audioCompletionRatio,
		CacheCreationRatio:    cacheCreationRatio,
		CacheCreation5mRatio:  cacheCreationRatio5m,
		CacheCreation1hRatio:  cacheCreationRatio1h,
		CacheCreation12hRatio: cacheCreationRatio12h,
		QuotaToPreConsume:     preConsumedQuota,
	}
	if usePrice {
		for name, ratio := range meta.BillingRatios {
			priceData.AddOtherRatio(name, ratio)
		}
	}
	if request, image := info.Request.(*dto.ImageRequest); image {
		count, err := request.ImageCount(false)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		if usePrice {
			priceData.AddOtherRatio("n", float64(count))
		}
		if !usePrice {
			quota, err := common.QuotaFromFloatStrict(priceData.ApplyOtherRatiosToFloat(info.ImageQuotaBeforeGroup * groupRatioInfo.GroupRatio))
			if err != nil {
				return hosttypes.PriceData{}, err
			}
			priceData.QuotaToPreConsume = quota
		}
	}
	if usePrice {
		quotaToPreConsume := priceData.ApplyOtherRatiosToFloat(modelPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		quota, err := common.QuotaFromFloatStrict(quotaToPreConsume)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		priceData.QuotaToPreConsume = quota
	}
	if info.FastMode {
		ratio := info.FastModePremiumRatio()
		priceData.AddOtherRatio("fast_mode", ratio)
		quota, err := common.QuotaFromFloatStrict(float64(priceData.QuotaToPreConsume) * ratio)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		priceData.QuotaToPreConsume = quota
	}

	if common.DebugEnabled {
		logger.LogDebug(c, "model_price_helper result: %s", priceData.ToSetting())
	}
	info.PriceData = priceData
	return priceData, nil
}

// ModelPriceHelperPerCall 按次/按量计费的 PriceHelper (MJ、Task)
func ModelPriceHelperPerCall(c *gin.Context, info *relaycommon.RelayInfo) (hosttypes.PriceData, error) {
	if value, _ := c.Get(model.ZenveoVideoQuoteContextKey); value != nil {
		quote := value.(model.ZenveoVideoQuote)
		group := HandleGroupRatio(c, info)
		if info.ChannelMeta == nil || !model.IsZenveoVideoRoute(info.ChannelId, info.ChannelBaseUrl) ||
			quote.Model != info.OriginModelName || !quote.Amount.IsPositive() ||
			!(group.GroupRatio >= 0) || math.IsInf(group.GroupRatio, 0) {
			return hosttypes.PriceData{}, fmt.Errorf("invalid Zenveo video quote")
		}
		amount := quote.Amount.Mul(decimal.NewFromFloat(group.GroupRatio)).Round(2)
		quota, err := common.QuotaFromDecimalStrict(amount.Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		return hosttypes.PriceData{UsePrice: true, ModelPrice: quote.Amount.InexactFloat64(), Quota: quota,
			GroupRatioInfo: group, FreeModel: group.GroupRatio == 0 && !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume}, nil
	}
	c.Set(model.ZBCAPIVideoQuoteContextKey, false)
	if value, _ := c.Get(model.GwayVideoQuoteContextKey); value != nil {
		quote := value.(model.GwayVideoQuote)
		if autoGroup := c.GetString("auto_group"); autoGroup != "" {
			info.UsingGroup = autoGroup
		}
		if info.ChannelMeta == nil || !model.IsGwayVideoPriceRoute(info.ChannelId, info.ChannelType, info.ChannelBaseUrl) ||
			quote.Model != info.UpstreamModelName || quote.Quantity < 1 || quote.Quantity > relaycommon.MaxTaskDurationSeconds ||
			!quote.UnitPrice.IsPositive() {
			return hosttypes.PriceData{}, fmt.Errorf("no Gway quote for the selected upstream video request")
		}
		amount := quote.UnitPrice.Mul(decimal.NewFromInt(int64(quote.Quantity))).Round(2).
			Mul(decimal.NewFromFloat(common.QuotaPerUnit))
		quota, err := common.QuotaFromDecimalStrict(amount)
		if err != nil || quota <= 0 {
			return hosttypes.PriceData{}, fmt.Errorf("Gway video quote is outside the supported quota range")
		}
		return hosttypes.PriceData{
			UsePrice: true, ModelPrice: quote.UnitPrice.InexactFloat64(), Quota: quota,
			GroupRatioInfo: hosttypes.GroupRatioInfo{GroupRatio: 1, GroupSpecialRatio: -1},
		}, nil
	}
	groupRatioInfo := HandleGroupRatio(c, info)
	if info.ChannelMeta != nil && model.IsZBCAPIVideoRoute(info.ChannelId, info.ChannelBaseUrl) {
		tariff, synced, err := model.ZBCAPIVideoTaskTariff(info.OriginModelName)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		if synced {
			price, err := priceZBCAPIVideoTask(c, tariff, groupRatioInfo)
			if err == nil {
				c.Set(model.ZBCAPIVideoQuoteContextKey, true)
			}
			return price, err
		}
	}

	unit := "request"
	if common.IsImagePriceModel(info.OriginModelName) || info.RelayFormat == types.RelayFormatMjProxy ||
		info.RelayFormat == types.RelayFormatOpenAIImage {
		unit = "image"
	}
	if model.DB != nil {
		for _, pricing := range model.GetPricing() {
			if pricing.ModelName == info.OriginModelName {
				if pricing.VideoPricing != nil {
					unit = pricing.VideoPricing.Unit
				}
				break
			}
		}
	}
	modelPrice, success := ratio_setting.GetModelPriceForUnit(info.OriginModelName, true, unit)
	usePrice := success
	var modelRatio float64

	if !success {
		defaultPrice, ok := ratio_setting.GetRawDefaultModelPriceMap()[info.OriginModelName]
		if ok {
			modelPrice = common.RoundUnitPriceFloat(defaultPrice, unit)
			usePrice = true
		} else {
			var ratioSuccess bool
			var matchName string
			modelRatio, ratioSuccess, matchName = ratio_setting.GetModelRatio(info.OriginModelName)
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !ratioSuccess && !acceptUnsetRatio {
				return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, matchName, info.UserId)
			}
		}
	}

	var quota int
	freeModel := false

	if usePrice {
		var err error
		groupRatio := groupRatioInfo.GroupRatio
		if info.ChannelMeta != nil && info.ChannelId == model.ZBCAPIVideoChannelID &&
			modelPrice >= 0 && !math.IsInf(modelPrice, 0) &&
			groupRatio >= 0 && !math.IsInf(groupRatio, 0) &&
			common.QuotaPerUnit > 0 && !math.IsInf(common.QuotaPerUnit, 0) {
			rate := decimal.NewFromFloat(modelPrice)
			modelPrice = rate.InexactFloat64()
			quota, err = common.QuotaFromDecimalStrict(rate.Mul(decimal.NewFromFloat(common.QuotaPerUnit)).
				Mul(decimal.NewFromFloat(groupRatio)))
		} else {
			quota, err = common.QuotaFromFloatStrict(modelPrice * common.QuotaPerUnit * groupRatio)
		}
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if groupRatioInfo.GroupRatio == 0 || modelPrice == 0 {
				quota = 0
				freeModel = true
			}
		}
	} else {
		// 按量计费：以模型倍率的一半作为预扣额度
		var err error
		quota, err = common.QuotaFromFloatStrict(modelRatio / 2 * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		modelPrice = -1
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if groupRatioInfo.GroupRatio == 0 || modelRatio == 0 {
				quota = 0
				freeModel = true
			}
		}
	}

	priceData := hosttypes.PriceData{
		FreeModel:      freeModel,
		ModelPrice:     modelPrice,
		ModelRatio:     modelRatio,
		UsePrice:       usePrice,
		Quota:          quota,
		GroupRatioInfo: groupRatioInfo,
	}
	return priceData, nil
}

func priceZBCAPIVideoTask(c *gin.Context, tariff model.ZBCAPIVideoTariff, group hosttypes.GroupRatioInfo) (hosttypes.PriceData, error) {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return hosttypes.PriceData{}, err
	}
	seconds := req.Duration
	if req.Seconds != "" {
		n, err := strconv.Atoi(req.Seconds)
		if err != nil || (seconds != 0 && seconds != n) {
			return hosttypes.PriceData{}, fmt.Errorf("invalid ZBCAPI video duration")
		}
		seconds = n
	}
	if seconds < 1 || seconds > relaycommon.MaxTaskDurationSeconds || !slices.Contains(tariff.Durations, seconds) {
		return hosttypes.PriceData{}, fmt.Errorf("ZBCAPI video requires a supported duration in seconds")
	}
	quantity := 1
	if tariff.Unit == "second" {
		quantity = seconds
	}
	ratio, scale := group.GroupRatio, common.QuotaPerUnit
	if !(ratio >= 0) || math.IsInf(ratio, 0) || !(scale > 0) || math.IsInf(scale, 0) {
		return hosttypes.PriceData{}, fmt.Errorf("invalid ZBCAPI video billing ratio")
	}
	value := tariff.UnitPrice.Mul(decimal.NewFromInt(int64(quantity))).
		Mul(decimal.NewFromFloat(ratio)).Round(2).Mul(decimal.NewFromFloat(scale))
	quota, err := common.QuotaFromDecimalStrict(value)
	if err != nil {
		return hosttypes.PriceData{}, err
	}
	return hosttypes.PriceData{
		UsePrice: true, ModelPrice: tariff.UnitPrice.InexactFloat64(), Quota: quota,
		GroupRatioInfo: group,
		FreeModel:      ratio == 0 && !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume,
	}, nil
}

func HasModelBillingConfig(modelName string) bool {
	if _, ok := ratio_setting.GetModelPrice(modelName, false); ok {
		return true
	}
	if _, ok, _ := ratio_setting.GetModelRatio(modelName); ok {
		return true
	}
	if billing_setting.GetBillingMode(modelName) != billing_setting.BillingModeTieredExpr {
		return false
	}
	expr, ok := billing_setting.GetBillingExpr(modelName)
	return ok && strings.TrimSpace(expr) != ""
}

// HasPriceOrRatioEntry reports whether name has a configured price, ratio, or
// tiered billing-mode entry after a single wildcard normalization. Self-use
// fallback does not count as a configured ratio.
func HasPriceOrRatioEntry(name string) bool {
	formatted := ratio_setting.FormatMatchingModelName(name)
	if _, ok := ratio_setting.GetModelPrice(formatted, false); ok {
		return true
	}
	if ratio_setting.HasConfiguredModelRatio(formatted) {
		return true
	}
	return billing_setting.GetBillingMode(formatted) == billing_setting.BillingModeTieredExpr
}

func resolveBillingModelName(origin string) string {
	var candidates []string
	if !reasoning.ParseModelModifiers(origin).HasModifiers() {
		candidates = append(candidates, origin)
	}
	candidates = append(candidates, hostreasoning.CanonicalBillingModelNames(origin)...)
	base := hostreasoning.BaseModelName(origin)
	// DeepSeek thinking tails (-none/-low/-max) bill at the base model's price,
	// with or without @ modifiers after them.
	if deepSeekBase, _, _, ok := reasoning.ParseDeepSeekV4ThinkingSuffix(base); ok && !model_setting.ShouldPreserveThinkingSuffix(base) {
		candidates = append(candidates, deepSeekBase)
	}
	candidates = append(candidates, base)

	seen := make(map[string]struct{}, len(candidates))
	matched := ""
	for _, name := range candidates {
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		if HasPriceOrRatioEntry(name) {
			matched = name
			break
		}
	}
	if matched == "" {
		matched = base
	}
	return matched
}

func modelPriceHelperTiered(c *gin.Context, info *relaycommon.RelayInfo, billingModelName string, promptTokens int, groupRatioInfo hosttypes.GroupRatioInfo) (hosttypes.PriceData, error) {
	exprStr, ok := billing_setting.GetBillingExpr(billingModelName)
	if !ok {
		return hosttypes.PriceData{}, fmt.Errorf("model %s is configured as tiered_expr but has no billing expression", billingModelName)
	}
	exprHash := billingexpr.ExprHashString(exprStr)
	usedVars := billingexpr.UsedVarsByHash(exprStr, exprHash)
	if usedVars["u"] {
		return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelayTaskUsagePriceUnsupported, map[string]any{"Model": billingModelName}))
	}
	fixedPricing := billingexpr.UsesFixedPricingByHash(exprStr, exprHash)
	value, _ := c.Get(jsplugin.ContextKeyRelayEndpoint)
	if endpoint, ok := value.(jsplugin.PinnedEndpoint); ok && !fixedPricing {
		for _, candidate := range endpoint.Candidates {
			pluginKey := candidate.Plugin.Meta.Key
			if _, overridden := billing_setting.GetPluginBillingExpr(pluginKey, endpoint.Model); overridden {
				continue
			}
			if _, overridden := billing_setting.GetPluginBillingExpr(pluginKey, endpoint.MappedModel); endpoint.MappedModel != "" && overridden {
				continue
			}
			taskBillingModel := endpoint.Model
			if billing_setting.GetBillingMode(taskBillingModel) != billing_setting.BillingModeTieredExpr {
				taskBillingModel = endpoint.MappedModel
			}
			// Task expressions return USD; ordinary expressions return USD *
			// 1M. Even a constant without u() cannot safely serve both contracts.
			if taskBillingModel == billingModelName {
				return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelaySharedTaskPriceNeedsOverride, map[string]any{"Model": billingModelName, "Plugin": pluginKey}))
			}
		}
	}
	if info.RelayFormat == types.RelayFormatOpenAIRealtime && fixedPricing {
		return hosttypes.PriceData{}, fmt.Errorf("fixed pricing is not supported for Realtime requests")
	}

	preConsumeMultiplier, err := operation_setting.InputPreConsumeMultiplier()
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	requestInput, err := ResolveIncomingBillingExprRequestInput(c, info, usedVars["param"])
	if err != nil {
		return hosttypes.PriceData{}, err
	}
	if usedVars["image_count"] {
		requestInput, err = ResolveImageBillingRequestInput(c, info, requestInput)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
	}

	rawCost, trace, err := billingexpr.RunExprByHashWithRequest(exprStr, exprHash, billingexpr.TokenParams{
		P:   float64(promptTokens),
		C:   0,
		Len: float64(promptTokens),
	}, requestInput)
	if err != nil {
		return hosttypes.PriceData{}, fmt.Errorf("model %s tiered expr run failed: %w", billingModelName, err)
	}

	// Expression coefficients are $/1M tokens prices; convert to quota the same way per-call billing does.
	quotaBeforeGroup := rawCost / 1_000_000 * common.QuotaPerUnit
	// Scale the reservation, preserving the expression's context-length tier
	// and leaving actual settlement and fixed request prices unchanged.
	if trace.BillingUnit != billingexpr.BillingUnitRequest {
		quotaBeforeGroup *= preConsumeMultiplier
	}
	preConsumeRatio := 1.0
	if info.FastMode {
		preConsumeRatio = info.FastModePremiumRatio()
	}
	preConsumedQuota, err := billingexpr.QuotaRoundStrict(quotaBeforeGroup * groupRatioInfo.GroupRatio * preConsumeRatio)
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	freeModel := false
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		if groupRatioInfo.GroupRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		}
	}

	snapshot := &billingexpr.BillingSnapshot{
		EstimatedImageCount:       trace.ImageCount,
		BillingMode:               billing_setting.BillingModeTieredExpr,
		ModelName:                 billingModelName,
		ExprString:                exprStr,
		ExprHash:                  exprHash,
		GroupRatio:                groupRatioInfo.GroupRatio,
		EstimatedPromptTokens:     promptTokens,
		EstimatedCompletionTokens: 0,
		PreConsumeMultiplier:      preConsumeMultiplier,
		EstimatedQuotaBeforeGroup: quotaBeforeGroup,
		EstimatedQuotaAfterGroup:  preConsumedQuota,
		EstimatedTier:             trace.MatchedTier,
		EstimatedBillingUnit:      trace.BillingUnit,
		EstimatedFixedPrice:       trace.FixedPrice,
		QuotaPerUnit:              common.QuotaPerUnit,
		ExprVersion:               billingexpr.ExprVersion(exprStr),
	}
	info.TieredBillingSnapshot = snapshot
	info.BillingRequestInput = &requestInput

	priceData := hosttypes.PriceData{
		FreeModel:         freeModel,
		GroupRatioInfo:    groupRatioInfo,
		QuotaToPreConsume: preConsumedQuota,
	}
	if info.FastMode {
		priceData.AddOtherRatio("fast_mode", preConsumeRatio)
	}

	logger.LogDebug(c, "model_price_helper_tiered result: model=%s preConsume=%d quotaBeforeGroup=%.2f groupRatio=%.2f tier=%s", billingModelName, preConsumedQuota, quotaBeforeGroup, groupRatioInfo.GroupRatio, trace.MatchedTier)

	info.PriceData = priceData
	return priceData, nil
}
