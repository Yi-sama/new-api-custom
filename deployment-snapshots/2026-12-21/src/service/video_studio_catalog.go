package service

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/yisama/studio"
	"github.com/QuantumNous/new-api/yisama/video"
)

type VideoStudioCatalogModel = studio.Model
type VideoStudioCatalogGroup = studio.Group

func GetVideoStudioCatalog(userGroup string) ([]VideoStudioCatalogGroup, error) {
	access := make(map[string]studio.Access)
	for group, description := range GetUserUsableGroups(userGroup) {
		if IsUserSelectableGroup(userGroup, group) {
			access[group] = studio.Access{Description: description, Ratio: GetUserGroupRatio(userGroup, group)}
		}
	}
	if len(access) == 0 {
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
	routes := make([]studio.Route, 0, len(abilities))
	for _, ability := range abilities {
		_, ok := access[ability.Group]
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
		route := studio.Route{Group: ability.Group, Model: modelName}
		current := metadataParameters[modelName]
		if current != nil {
			route.Parameters = &current.StudioModelParameters
		}
		if model.IsGwayVideoPriceChannel(channel) {
			rates := model.GwayVideoRatesFor(modelName)
			if rates == nil {
				continue
			}
			var parameters model.StudioModelParameters
			if route.Parameters != nil {
				parameters = *route.Parameters
			}
			video := parameters.Profile("video", ability.Group)
			profile := rates.Profile(model.GwayVideoProfile{
				Durations: video.Durations, Resolutions: video.Resolutions, AspectRatios: video.AspectRatios, Modes: video.Modes,
			})
			route.VideoOnly = &studio.VideoOnly{
				Profile: studio.ParameterProfile{
					Durations: profile.Durations, Resolutions: profile.Resolutions, AspectRatios: profile.AspectRatios, Modes: profile.Modes,
				},
				Reference: profile.Reference,
			}
		} else {
			videoStudioAddEndpointCapabilities(&route.Capabilities, videoStudioChannelEndpoints(channel, modelName))
			videoStudioAddEndpointCapabilities(&route.Capabilities, metadataEndpoints[modelName])
			if channel.Id == 65 && len(StudioImageNativeFields(channel.Type, channel.Id, channel.GetBaseURL(), modelName)) > 0 {
				route.Capabilities.Image = true
			}
			route.Capabilities.Audio = metadataAudio[modelName]
			if route.Capabilities.Video && current != nil && current.exactRaw != "" &&
				model.IsZenveoVideoRoute(channel.Id, channel.GetBaseURL()) {
				route.VideoReference = zenveoStudioReference(current.exactRaw)
			}
		}
		routes = append(routes, route)
	}
	return studio.BuildCatalog(access, routes), nil
}

func IsVideoStudioGroupVideoModel(userGroup, group, modelName string) (bool, error) {
	if !IsUserSelectableGroup(userGroup, group) || strings.TrimSpace(modelName) == "" {
		return false, nil
	}
	groups, err := GetVideoStudioCatalog(userGroup)
	if err != nil {
		return false, err
	}
	return studio.Allows(groups, group, modelName, "video"), nil
}

// Keep the exact row local to the service. Wildcard parameters can supply UI
// choices, but the video validator only accepts enabled, exact model metadata.
type videoStudioRouteParameters struct {
	model.StudioModelParameters
	exactRaw string
}

func zenveoStudioReference(raw string) *studio.VideoReference {
	var profile struct {
		Provider string         `json:"provider"`
		Limits   map[string]int `json:"reference_limits"`
	}
	if common.UnmarshalJsonStr(raw, &profile) != nil || profile.Provider != "zenveo" {
		return nil
	}
	limits := video.ZenveoReferenceLimits(profile.Limits)
	return &studio.VideoReference{
		Protocol:     "reference_limits",
		Images:       limits["images"],
		Videos:       limits["videos"],
		Audios:       limits["audios"],
		MaxFiles:     limits["images"] + limits["videos"] + limits["audios"],
		MaxFileBytes: video.ZenveoMaxReferenceBytes,
	}
}

func videoStudioMetadataEndpoints(abilities []model.AbilityWithChannel) (map[string][]constant.EndpointType, map[string]bool, map[string]*videoStudioRouteParameters, map[string]bool, error) {
	var metadata []model.Model
	if err := model.DB.Find(&metadata).Error; err != nil {
		return nil, nil, nil, nil, err
	}
	names := make([]string, len(abilities))
	for i := range abilities {
		names[i] = abilities[i].Model
	}
	metadataByModel := studio.Index(studioMetadataRules(metadata), names)

	endpointsByModel := make(map[string][]constant.EndpointType, len(metadataByModel))
	audioByModel := make(map[string]bool)
	parametersByModel := make(map[string]*videoStudioRouteParameters)
	disabledModels := make(map[string]bool)
	for modelName, i := range metadataByModel {
		entry := &metadata[i]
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
			current := &videoStudioRouteParameters{StudioModelParameters: parameters}
			if entry.NameRule == model.NameRuleExact && entry.ModelName == modelName {
				current.exactRaw = entry.Parameters
			}
			parametersByModel[modelName] = current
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

func videoStudioAddEndpointCapabilities(capabilities *studio.Capabilities, endpoints []constant.EndpointType) {
	for _, endpoint := range endpoints {
		switch endpoint {
		case constant.EndpointTypeOpenAIVideo:
			capabilities.Video = true
		case constant.EndpointTypeImageGeneration:
			capabilities.Image = true
		case constant.EndpointTypeOpenAI, constant.EndpointTypeOpenAIResponse, constant.EndpointTypeOpenAIResponseCompact, constant.EndpointTypeAnthropic, constant.EndpointTypeGemini:
			capabilities.Text = true
		}
	}
}
