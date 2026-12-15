package service

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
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
	if !config.FreeUsage || !slices.Contains(config.Groups, param.TokenGroup) {
		return nil, false, nil
	}
	if !config.Enabled {
		return nil, true, errors.New("daily shared token pool is disabled")
	}

	exact := make([]*model.Channel, 0, len(config.ChannelIDs))
	normalized := make([]*model.Channel, 0, len(config.ChannelIDs))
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
		models := strings.Split(channel.Models, ",")
		if slices.Contains(models, param.ModelName) {
			exact = append(exact, channel)
		} else if matchingModel != "" && slices.Contains(models, matchingModel) {
			normalized = append(normalized, channel)
		}
	}
	candidates := exact
	if len(candidates) == 0 {
		candidates = normalized
	}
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

	priorities := make([]int64, 0, len(candidates))
	for _, channel := range candidates {
		if !slices.Contains(priorities, channel.GetPriority()) {
			priorities = append(priorities, channel.GetPriority())
		}
	}
	sort.Slice(priorities, func(i, j int) bool { return priorities[i] > priorities[j] })
	priority := priorities[min(max(param.GetRetry(), 0), len(priorities)-1)]
	targets := make([]*model.Channel, 0, len(candidates))
	weights := make([]int, 0, len(candidates))
	totalWeight := 0
	for _, channel := range candidates {
		if channel.GetPriority() != priority {
			continue
		}
		score := model.ChannelRuntimeScore(channel)
		if score >= 1e9 {
			continue
		}
		weight := max(int(float64(channel.GetWeight()+10)*(1000/score)), 1)
		targets = append(targets, channel)
		weights = append(weights, weight)
		totalWeight += weight
	}
	if totalWeight == 0 {
		return nil, true, nil
	}
	randomWeight := common.GetRandomInt(totalWeight)
	for i, channel := range targets {
		randomWeight -= weights[i]
		if randomWeight < 0 {
			return channel, true, nil
		}
	}
	return nil, true, errors.New("no available channel in the free shared token pool")
}
