package model

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/yisama/studio"
)

type StudioParameterProfile = studio.ParameterProfile
type StudioModelParameters = studio.ModelParameters
type StudioParameterOverride = studio.ParameterOverride

func ParseStudioModelParameters(raw string) (StudioModelParameters, error) {
	var params StudioModelParameters
	if strings.TrimSpace(raw) == "" {
		return params, nil
	}
	if err := common.Unmarshal([]byte(raw), &params); err != nil {
		return StudioModelParameters{}, fmt.Errorf("invalid model parameters: %w", err)
	}
	if err := params.Validate(); err != nil {
		return StudioModelParameters{}, err
	}
	return params, nil
}
