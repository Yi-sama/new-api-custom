package pool

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDisabledFreeGroupStillOwnsRouting(t *testing.T) {
	config := DefaultConfig()
	config.Groups = []string{"shared"}
	config.ChannelIDs = []int{7}
	handled, err := config.FreeRoute("shared")
	require.NoError(t, err)
	assert.False(t, handled)

	config.FreeUsage = true
	require.NoError(t, config.Validate())
	handled, err = config.FreeRoute("paid")
	require.NoError(t, err)
	assert.False(t, handled)
	handled, err = config.FreeRoute("shared")
	assert.True(t, handled)
	assert.EqualError(t, err, "daily shared token pool is disabled")

	config.Enabled = true
	handled, err = config.FreeRoute("shared")
	require.NoError(t, err)
	assert.True(t, handled)
}

func TestModelCandidatesPreferExactWithoutReorderingOrDeduplicating(t *testing.T) {
	var matches ModelMatches[int]
	matches.Add(1, "other, example-1", "example-1", "example-*")
	matches.Add(2, "other,", "example-1", "")
	assert.Empty(t, matches.Candidates())
	matches.Add(3, "other,example-*", "example-1", "example-*")
	assert.Equal(t, []int{3}, matches.Candidates())
	matches.Add(7, "example-1,example-*", "example-1", "example-*")
	matches.Add(4, "example-1", "example-1", "example-*")
	matches.Add(7, "example-1,example-*", "example-1", "example-*")
	assert.Equal(t, []int{7, 4, 7}, matches.Candidates())
}

type routeChannel struct {
	priority int64
	weight   int
	score    float64
}

func (c *routeChannel) GetPriority() int64 { return c.priority }
func (c *routeChannel) GetWeight() int     { return c.weight }

func TestChooseUsesDistinctPriorityTiersAndWeightedBoundaries(t *testing.T) {
	low := &routeChannel{priority: -1, score: 1}
	first := &routeChannel{priority: 9, weight: 5, score: 2}
	middle := &routeChannel{priority: 3, score: 1e8}
	second := &routeChannel{priority: 9, weight: 1, score: 3}
	candidates := []*routeChannel{low, first, middle, second}
	for _, test := range []struct {
		name               string
		retry, total, draw int
		want               *routeChannel
	}{
		{"negative retry", -1, 11166, 0, first},
		{"last ticket of first channel", 0, 11166, 7499, first},
		{"first ticket of second channel", 0, 11166, 7500, second},
		{"minimum weight", 1, 1, 0, middle},
		{"retry past lowest tier", 99, 10000, 9999, low},
	} {
		t.Run(test.name, func(t *testing.T) {
			chosen, err := Choose(candidates, test.retry, func(c *routeChannel) float64 {
				assert.Equal(t, test.want.priority, c.priority)
				return c.score
			}, func(total int) int {
				assert.Equal(t, test.total, total)
				return test.draw
			})
			require.NoError(t, err)
			assert.Same(t, test.want, chosen)
		})
	}
}

func TestUnavailableTierDoesNotDrawOrFallThrough(t *testing.T) {
	candidates := []*routeChannel{{priority: 1, score: 1e9}, {priority: 0, score: 1}}
	chosen, err := Choose(candidates, 0, func(c *routeChannel) float64 {
		return c.score
	}, func(int) int {
		assert.Fail(t, "no free channel is available in this tier")
		return 0
	})
	require.NoError(t, err)
	assert.Nil(t, chosen)
}
