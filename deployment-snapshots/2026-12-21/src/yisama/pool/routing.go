package pool

import (
	"errors"
	"slices"
	"sort"
	"strings"
)

// FreeRoute reports whether the pool owns this group. A disabled pool still
// owns its free groups so a request cannot fall through to paid routing.
func (config Config) FreeRoute(group string) (bool, error) {
	if !config.FreeUsage || !slices.Contains(config.Groups, group) {
		return false, nil
	}
	if !config.Enabled {
		return true, errors.New("daily shared token pool is disabled")
	}
	return true, nil
}

// ModelMatches keeps configured order and duplicates, including for affinity.
type ModelMatches[T any] struct {
	exact      []T
	normalized []T
}

func (m *ModelMatches[T]) Add(channel T, channelModels, requested, normalized string) {
	models := strings.Split(channelModels, ",")
	if slices.Contains(models, requested) {
		m.exact = append(m.exact, channel)
	} else if normalized != "" && slices.Contains(models, normalized) {
		m.normalized = append(m.normalized, channel)
	}
}

func (m ModelMatches[T]) Candidates() []T {
	if len(m.exact) != 0 {
		return m.exact
	}
	return m.normalized
}

type Channel interface {
	GetPriority() int64
	GetWeight() int
}

// Choose scores only the retry's priority tier, after any affinity lookup.
// An empty or unavailable tier returns the zero value without trying another.
func Choose[T Channel](candidates []T, retry int, runtimeScore func(T) float64, draw func(int) int) (T, error) {
	var none T
	if len(candidates) == 0 {
		return none, nil
	}
	priorities := make([]int64, 0, len(candidates))
	for _, channel := range candidates {
		if !slices.Contains(priorities, channel.GetPriority()) {
			priorities = append(priorities, channel.GetPriority())
		}
	}
	sort.Slice(priorities, func(i, j int) bool { return priorities[i] > priorities[j] })
	priority := priorities[min(max(retry, 0), len(priorities)-1)]
	targets := make([]T, 0, len(candidates))
	weights := make([]int, 0, len(candidates))
	totalWeight := 0
	for _, channel := range candidates {
		if channel.GetPriority() != priority {
			continue
		}
		score := runtimeScore(channel)
		if score >= 1e9 {
			continue
		}
		weight := max(int(float64(channel.GetWeight()+10)*(1000/score)), 1)
		targets = append(targets, channel)
		weights = append(weights, weight)
		totalWeight += weight
	}
	if totalWeight == 0 {
		return none, nil
	}
	randomWeight := draw(totalWeight)
	for i, channel := range targets {
		randomWeight -= weights[i]
		if randomWeight < 0 {
			return channel, nil
		}
	}
	return none, errors.New("no available channel in the free shared token pool")
}
