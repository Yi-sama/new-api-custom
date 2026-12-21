package setting

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const (
	FastModeAllowedGroupsOptionKey = "FastModeAllowedGroups"
	DefaultFastModeRatio           = 1.0
)

var (
	fastModeGroupsMu sync.RWMutex
	fastModeGroups   = []string{}

	// Priority / Standard multipliers from https://developers.openai.com/api/docs/pricing.md.
	// Only listed models and their dated snapshots are eligible for Fast.
	fastModeRates = map[string]float64{
		"gpt-6.3-astra": 2,
		"gpt-6.2-astra": 2,
		"gpt-6.2-sol":   2,
		"gpt-6.1-sol":   2,
		"gpt-6.1-terra": 2,
		"gpt-6-astra":   2,
		"gpt-6-sol":     2,
		"gpt-6-luna":    2,
		"gpt-6":         2, // Public alias for gpt-6-astra.
		"gpt-5.6-sol":   2,
		"gpt-5.6-terra": 2,
		"gpt-5.6-luna":  2,
		"gpt-5.5":       2.5,
		"gpt-5.4":       2,
		"gpt-5.4-mini":  2,
		"gpt-5.2":       2,
		"gpt-5.1":       2,
		"gpt-4.1":       1.75,
		"gpt-4.1-mini":  1.75,
		"gpt-4o":        1.7,
		"gpt-4o-mini":   5.0 / 3,
	}
)

func fastModeBaseModel(model string) string {
	if i := len(model) - len("-2006-01-02"); i > 0 && model[i] == '-' {
		if _, err := time.Parse(time.DateOnly, model[i+1:]); err == nil {
			return model[:i]
		}
	}
	return model
}

func IsFastModeModel(model string) bool {
	_, ok := fastModeRates[fastModeBaseModel(model)]
	return ok
}

func FastModeModelRates() map[string]float64 {
	return maps.Clone(fastModeRates)
}

func FastModeModelRatio(model string) float64 {
	if ratio, ok := fastModeRates[fastModeBaseModel(model)]; ok {
		return ratio
	}
	return DefaultFastModeRatio
}

func parseFastModeAllowedGroups(value string) ([]string, error) {
	var groups []string
	if err := common.UnmarshalJsonStr(value, &groups); err != nil {
		return nil, fmt.Errorf("Fast groups must be a JSON string array: %w", err)
	}
	if groups == nil {
		return nil, fmt.Errorf("Fast groups must be a JSON string array")
	}
	for _, group := range groups {
		if strings.TrimSpace(group) == "" || group == "auto" {
			return nil, fmt.Errorf("Fast groups must name concrete, non-empty groups")
		}
	}
	return groups, nil
}

func ValidateFastModeAllowedGroups(value string) error {
	_, err := parseFastModeAllowedGroups(value)
	return err
}

func UpdateFastModeAllowedGroupsByJSONString(value string) error {
	groups, err := parseFastModeAllowedGroups(value)
	if err != nil {
		return err
	}
	fastModeGroupsMu.Lock()
	fastModeGroups = groups
	fastModeGroupsMu.Unlock()
	return nil
}

func FastModeAllowedGroups2JSONString() string {
	fastModeGroupsMu.RLock()
	defer fastModeGroupsMu.RUnlock()
	data, err := common.Marshal(fastModeGroups)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func IsFastModeAllowedForGroup(group string) bool {
	fastModeGroupsMu.RLock()
	defer fastModeGroupsMu.RUnlock()
	return group != "" && group != "auto" && slices.Contains(fastModeGroups, group)
}
