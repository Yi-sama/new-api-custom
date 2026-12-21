package service

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/yisama/pool"
)

// The configured free pool is the routing authority, not the channels' paid groups.
// Read it for every selection so settings changes also apply to retries.
func SelectDailyTokenPoolChannel(param *RetryParam) (*model.Channel, bool, error) {
	if param.TokenGroup == "auto" {
		return nil, false, nil
	}
	config, err := model.GetDailyTokenPoolConfig()
	if err != nil {
		return nil, true, fmt.Errorf("load shared token pool routing: %w", err)
	}
	freeGroup, err := pool.Config(config).FreeRoute(param.TokenGroup)
	if err != nil || !freeGroup {
		return nil, freeGroup, err
	}

	var matches pool.ModelMatches[*model.Channel]
	matchingModel := ratio_setting.FormatMatchingModelName(param.ModelName)
	for _, id := range config.ChannelIDs {
		channel, err := model.CacheGetChannel(id)
		if err != nil {
			return nil, true, fmt.Errorf("load shared token pool channel %d: %w", id, err)
		}
		if channel.Status != common.ChannelStatusEnabled || !model.HasAvailableChannelKey(channel) {
			continue
		}
		if channel.Type == constant.ChannelTypeAdvancedCustom {
			config := channel.GetOtherSettings().AdvancedCustom
			if config == nil || !config.SupportsPathForModel(param.RequestPath, param.ModelName) {
				continue
			}
		}
		matches.Add(channel, channel.Models, param.ModelName, matchingModel)
	}
	candidates := matches.Candidates()
	if len(candidates) == 0 {
		return nil, true, nil
	}

	if param.Ctx != nil {
		if preferred, found := GetPreferredChannelByAffinity(param.Ctx, param.ModelName, param.TokenGroup); found {
			for _, channel := range candidates {
				if channel.Id == preferred {
					MarkChannelAffinityUsed(param.Ctx, param.TokenGroup, preferred)
					return channel, true, nil
				}
			}
			ClearCurrentChannelAffinityCache(param.Ctx)
		}
		param.Ctx.Set(ginKeyChannelAffinitySkipRetry, false)
	}

	channel, err := pool.Choose(candidates, param.GetRetry(), model.ChannelRuntimeScore, common.GetRandomInt)
	return channel, true, err
}
