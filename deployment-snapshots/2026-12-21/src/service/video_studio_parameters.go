package service

import (
	"fmt"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/yisama/studio"
)

type VideoStudioParameterValues = studio.Values

func ValidateVideoStudioParameters(group, modelName, requestKind string, values VideoStudioParameterValues) error {
	profile, err := videoStudioParameterProfile(modelName, group, requestKind)
	if err != nil {
		return err
	}
	return profile.ValidateRequest(values)
}

func videoStudioParameterProfile(modelName, group, requestKind string) (model.StudioParameterProfile, error) {
	if requestKind != "image" && requestKind != "video" {
		return model.StudioParameterProfile{}, fmt.Errorf("unsupported studio request kind %q", requestKind)
	}
	var metadata []model.Model
	if err := model.DB.Find(&metadata).Error; err != nil {
		return model.StudioParameterProfile{}, err
	}
	i := studio.Match(studioMetadataRules(metadata), modelName)
	if i < 0 {
		return model.StudioParameterProfile{}, nil
	}
	entry := &metadata[i]
	parameters, err := studioParametersForRoute(entry.Parameters)
	if err != nil {
		return model.StudioParameterProfile{}, fmt.Errorf("model %q has invalid parameter metadata: %w", entry.ModelName, err)
	}
	return parameters.Profile(requestKind, group), nil
}

func studioMetadataRules(metadata []model.Model) []studio.Rule {
	rules := make([]studio.Rule, len(metadata))
	for i := range metadata {
		rules[i].Name = metadata[i].ModelName
		switch metadata[i].NameRule {
		case model.NameRuleExact:
			rules[i].Kind = studio.Exact
		case model.NameRulePrefix:
			rules[i].Kind = studio.Prefix
		case model.NameRuleSuffix:
			rules[i].Kind = studio.Suffix
		case model.NameRuleContains:
			rules[i].Kind = studio.Contains
		}
	}
	return rules
}
