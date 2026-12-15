package service

import (
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
)

type VideoStudioCatalogModel struct {
	PromptMaxChars int                          `json:"prompt_max_chars,omitempty"`
	ID             string                       `json:"id"`
	Capabilities   []string                     `json:"capabilities"`
	Parameters     *model.StudioModelParameters `json:"parameters,omitempty"`
	VideoReference *model.GwayVideoReference    `json:"video_reference,omitempty"`
}

type VideoStudioCatalogGroup struct {
	ID          string                    `json:"id"`
	Description string                    `json:"description"`
	Ratio       float64                   `json:"ratio"`
	Models      []VideoStudioCatalogModel `json:"models"`
}

func GetVideoStudioCatalog(userGroup string) ([]VideoStudioCatalogGroup, error) {
	allowedGroups := GetUserUsableGroups(userGroup)
	modelsByGroup := make(map[string]map[string]map[string]bool)
	for group := range allowedGroups {
		if IsUserSelectableGroup(userGroup, group) {
			modelsByGroup[group] = make(map[string]map[string]bool)
		}
	}
	if len(modelsByGroup) == 0 {
		return make([]VideoStudioCatalogGroup, 0), nil
	}

	abilities, err := model.GetAllEnableAbilityWithChannels()
	if err != nil {
		return nil, err
	}
	metadataEndpoints, metadataAudio, metadataParameters, disabledModels, err := videoStudioMetadataEndpoints(abilities)
	if err != nil {
		return nil, err
	}
	channels := make(map[int]*model.Channel)
	type routeKey struct{ group, model string }
	gwayProfiles := make(map[routeKey]model.GwayVideoProfile)
	otherRoutes := make(map[routeKey]bool)
	for _, ability := range abilities {
		groupModels, ok := modelsByGroup[ability.Group]
		modelName := strings.TrimSpace(ability.Model)
		if !ok || modelName == "" || disabledModels[modelName] {
			continue
		}
		channel, found := channels[ability.ChannelId]
		if !found {
			var channelErr error
			channel, channelErr = model.GetChannelById(ability.ChannelId, true)
			if channelErr != nil {
				continue
			}
			channels[ability.ChannelId] = channel
		}
		if channel.Status != common.ChannelStatusEnabled || !model.HasAvailableChannelKey(channel) {
			continue
		}
		key := routeKey{ability.Group, modelName}
		if model.IsGwayVideoPriceChannel(channel) {
			rates := model.GwayVideoRatesFor(modelName)
			if rates == nil {
				continue
			}
			var parameters model.StudioModelParameters
			if current := metadataParameters[modelName]; current != nil {
				parameters = *current
			}
			video := parameters.Profile("video", ability.Group)
			profile := rates.Profile(model.GwayVideoProfile{
				Durations: video.Durations, Resolutions: video.Resolutions, AspectRatios: video.AspectRatios, Modes: video.Modes,
			})
			if len(profile.Durations) == 0 || len(profile.Resolutions) == 0 || len(profile.Modes) == 0 {
				continue
			}
			gwayProfiles[key] = profile
			if groupModels[modelName] == nil {
				groupModels[modelName] = make(map[string]bool)
			}
			groupModels[modelName]["video"] = true
			continue
		}
		otherRoutes[key] = true
		capabilities := groupModels[modelName]
		if capabilities == nil {
			capabilities = make(map[string]bool)
			groupModels[modelName] = capabilities
		}
		videoStudioAddEndpointCapabilities(capabilities, videoStudioChannelEndpoints(channel, modelName))
		videoStudioAddEndpointCapabilities(capabilities, metadataEndpoints[modelName])
		if channel.Id == 65 && len(StudioImageNativeFields(channel.Type, channel.Id, channel.GetBaseURL(), modelName)) > 0 {
			capabilities["image"] = true
		}
		if metadataAudio[modelName] {
			capabilities["audio"] = true
		}
	}

	groups := make([]VideoStudioCatalogGroup, 0, len(modelsByGroup))
	for group, models := range modelsByGroup {
		catalogModels := make([]VideoStudioCatalogModel, 0, len(models))
		for modelName, capabilities := range models {
			capabilityList := videoStudioCapabilityList(capabilities)
			if len(capabilityList) == 0 {
				continue
			}
			item := VideoStudioCatalogModel{
				ID:             modelName,
				Capabilities:   capabilityList,
				Parameters:     metadataParameters[modelName],
				PromptMaxChars: VideoStudioPromptLimit(modelName, "video"),
			}
			key := routeKey{group, modelName}
			if profile, ok := gwayProfiles[key]; ok && !otherRoutes[key] {
				item.Parameters = &model.StudioModelParameters{Video: model.StudioParameterProfile{
					Durations: profile.Durations, Resolutions: profile.Resolutions, AspectRatios: profile.AspectRatios, Modes: profile.Modes,
				}}
				item.VideoReference = &profile.Reference
			}
			catalogModels = append(catalogModels, item)
		}
		if len(catalogModels) == 0 {
			continue
		}
		sort.Slice(catalogModels, func(i, j int) bool { return catalogModels[i].ID < catalogModels[j].ID })
		groups = append(groups, VideoStudioCatalogGroup{
			ID:          group,
			Description: allowedGroups[group],
			Ratio:       GetUserGroupRatio(userGroup, group),
			Models:      catalogModels,
		})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	return groups, nil
}

func IsVideoStudioGroupVideoModel(userGroup, group, modelName string) (bool, error) {
	if !IsUserSelectableGroup(userGroup, group) || strings.TrimSpace(modelName) == "" {
		return false, nil
	}
	groups, err := GetVideoStudioCatalog(userGroup)
	if err != nil {
		return false, err
	}
	for _, entry := range groups {
		if entry.ID != group {
			continue
		}
		for _, entryModel := range entry.Models {
			if entryModel.ID != modelName {
				continue
			}
			for _, capability := range entryModel.Capabilities {
				if capability == "video" {
					return true, nil
				}
			}
			return false, nil
		}
	}
	return false, nil
}

func videoStudioMetadataEndpoints(abilities []model.AbilityWithChannel) (map[string][]constant.EndpointType, map[string]bool, map[string]*model.StudioModelParameters, map[string]bool, error) {
	var metadata []model.Model
	if err := model.DB.Find(&metadata).Error; err != nil {
		return nil, nil, nil, nil, err
	}
	metadataByModel := make(map[string]*model.Model)
	prefixRules := make([]*model.Model, 0)
	suffixRules := make([]*model.Model, 0)
	containsRules := make([]*model.Model, 0)
	for i := range metadata {
		entry := &metadata[i]
		switch entry.NameRule {
		case model.NameRuleExact:
			metadataByModel[entry.ModelName] = entry
		case model.NameRulePrefix:
			prefixRules = append(prefixRules, entry)
		case model.NameRuleSuffix:
			suffixRules = append(suffixRules, entry)
		case model.NameRuleContains:
			containsRules = append(containsRules, entry)
		}
	}
	for _, entry := range prefixRules {
		for _, ability := range abilities {
			if strings.HasPrefix(ability.Model, entry.ModelName) {
				if _, exists := metadataByModel[ability.Model]; !exists {
					metadataByModel[ability.Model] = entry
				}
			}
		}
	}
	for _, entry := range suffixRules {
		for _, ability := range abilities {
			if strings.HasSuffix(ability.Model, entry.ModelName) {
				if _, exists := metadataByModel[ability.Model]; !exists {
					metadataByModel[ability.Model] = entry
				}
			}
		}
	}
	for _, entry := range containsRules {
		for _, ability := range abilities {
			if strings.Contains(ability.Model, entry.ModelName) {
				if _, exists := metadataByModel[ability.Model]; !exists {
					metadataByModel[ability.Model] = entry
				}
			}
		}
	}

	endpointsByModel := make(map[string][]constant.EndpointType, len(metadataByModel))
	audioByModel := make(map[string]bool)
	parametersByModel := make(map[string]*model.StudioModelParameters)
	disabledModels := make(map[string]bool)
	for modelName, entry := range metadataByModel {
		modelName = strings.TrimSpace(modelName)
		if modelName == "" {
			continue
		}
		if entry.Status != 1 {
			disabledModels[modelName] = true
			continue
		}
		if strings.TrimSpace(entry.Parameters) != "" {
			parameters, err := studioParametersForRoute(entry.Parameters)
			if err != nil {
				return nil, nil, nil, nil, err
			}
			parametersByModel[modelName] = &parameters
		}
		if strings.TrimSpace(entry.Endpoints) == "" {
			continue
		}
		var raw map[string]interface{}
		if err := common.Unmarshal([]byte(entry.Endpoints), &raw); err != nil {
			continue
		}
		for endpoint, value := range raw {
			switch value.(type) {
			case string, map[string]interface{}:
				endpointsByModel[modelName] = append(endpointsByModel[modelName], constant.EndpointType(endpoint))
				if videoStudioMetadataAudioPath(value) {
					audioByModel[modelName] = true
				}
			}
		}
	}
	return endpointsByModel, audioByModel, parametersByModel, disabledModels, nil
}

// Synced Zenveo descriptions often state only a fixed resolution. The video
// endpoint takes a separate ratio. "auto" preserves omission on the wire.
func studioParametersForRoute(raw string) (model.StudioModelParameters, error) {
	parameters, err := model.ParseStudioModelParameters(raw)
	if err != nil || len(parameters.Video.AspectRatios) != 0 ||
		len(parameters.Video.Sizes) != 0 || len(parameters.Video.Resolutions) != 1 {
		return parameters, err
	}
	var route struct {
		Provider string `json:"provider"`
		Fixed    bool   `json:"fixed_resolution"`
	}
	if common.UnmarshalJsonStr(raw, &route) == nil && route.Provider == "zenveo" && route.Fixed {
		parameters.Video.AspectRatios = []string{"auto", "16:9", "9:16", "1:1"}
	}
	return parameters, nil
}

func videoStudioMetadataAudioPath(value interface{}) bool {
	path := ""
	switch typed := value.(type) {
	case string:
		path = typed
	case map[string]interface{}:
		path, _ = typed["path"].(string)
	}
	return strings.TrimSpace(path) == "/v1/audio/speech"
}

func videoStudioChannelEndpoints(channel *model.Channel, modelName string) []constant.EndpointType {
	if channel.Type == constant.ChannelTypeAdvancedCustom {
		return channel.GetOtherSettings().AdvancedCustom.SupportedEndpointTypesForModel(modelName)
	}
	return common.GetEndpointTypesByChannelType(channel.Type, modelName)
}

func videoStudioAddEndpointCapabilities(capabilities map[string]bool, endpoints []constant.EndpointType) {
	for _, endpoint := range endpoints {
		switch endpoint {
		case constant.EndpointTypeOpenAIVideo:
			capabilities["video"] = true
		case constant.EndpointTypeImageGeneration:
			capabilities["image"] = true
		case constant.EndpointTypeOpenAI, constant.EndpointTypeOpenAIResponse, constant.EndpointTypeOpenAIResponseCompact, constant.EndpointTypeAnthropic, constant.EndpointTypeGemini:
			capabilities["text"] = true
		}
	}
}

func videoStudioCapabilityList(capabilities map[string]bool) []string {
	ordered := []string{"video", "image", "text", "audio"}
	result := make([]string, 0, len(ordered))
	for _, capability := range ordered {
		if capabilities[capability] {
			result = append(result, capability)
		}
	}
	return result
}
