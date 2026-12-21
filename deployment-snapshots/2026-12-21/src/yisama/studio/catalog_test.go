package studio

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProviderConstraintsDoNotSpillAcrossRoutes(t *testing.T) {
	access := map[string]Access{"ordinary": {Ratio: 1}, "special": {Ratio: 2}}
	video := &VideoOnly{
		Profile:   ParameterProfile{Durations: []int{5}, Resolutions: []string{"720p"}, Modes: []string{"frames"}},
		Reference: VideoReference{Protocol: "gway", MaxFiles: 2, FrameRatio: "16:9"},
	}
	limited := Route{Group: "ordinary", Model: "same", VideoOnly: video}
	params := &ModelParameters{Video: ParameterProfile{Durations: []int{10}}}
	standard := Route{Group: "ordinary", Model: "same", Parameters: params, Capabilities: Capabilities{Text: true}}
	exclusive := Route{Group: "special", Model: "same", VideoOnly: video}
	for _, input := range [][]Route{
		{limited, standard, exclusive}, {standard, exclusive, limited}, {exclusive, limited, standard, standard},
	} {
		groups := BuildCatalog(access, input)
		require.Len(t, groups, 2)
		require.Len(t, groups[0].Models, 1)
		require.Len(t, groups[1].Models, 1)
		assert.Equal(t, "ordinary", groups[0].ID)
		assert.Equal(t, []string{"video", "text"}, groups[0].Models[0].Capabilities)
		assert.Equal(t, params, groups[0].Models[0].Parameters)
		assert.Nil(t, groups[0].Models[0].VideoReference)
		assert.Equal(t, "special", groups[1].ID)
		assert.Equal(t, &video.Reference, groups[1].Models[0].VideoReference)
		assert.Equal(t, &ModelParameters{Video: video.Profile}, groups[1].Models[0].Parameters)
		assert.True(t, Allows(groups, "special", "same", "video"))
		assert.False(t, Allows(groups, "special", "same", "text"))
	}
}

func TestCatalogReferenceLimitsRequireConsistentRoutes(t *testing.T) {
	access := map[string]Access{"default": {Ratio: 1}}
	ref := &VideoReference{Protocol: "reference_limits", Images: 2, MaxFiles: 2}
	limited := Route{Group: "default", Model: "same", Capabilities: Capabilities{Video: true}, VideoReference: ref}
	ordinary := limited
	ordinary.VideoReference = nil
	other := limited
	other.VideoReference = &VideoReference{Protocol: "reference_limits", Images: 1, MaxFiles: 1}
	gway := Route{Group: "default", Model: "same", VideoOnly: &VideoOnly{
		Profile:   ParameterProfile{Durations: []int{5}, Resolutions: []string{"720p"}, Modes: []string{"frames"}},
		Reference: VideoReference{Protocol: "gway", MaxFiles: 20},
	}}
	for _, tc := range []struct {
		routes []Route
		want   *VideoReference
	}{
		{[]Route{limited, limited}, ref},
		{[]Route{ordinary, limited}, nil},
		{[]Route{limited, ordinary, limited}, nil},
		{[]Route{limited, other}, nil},
		{[]Route{gway, limited}, nil},
		{[]Route{limited, gway}, nil},
	} {
		groups := BuildCatalog(access, tc.routes)
		require.Len(t, groups, 1)
		require.Len(t, groups[0].Models, 1)
		item := groups[0].Models[0]
		assert.Equal(t, []string{"video"}, item.Capabilities)
		assert.Equal(t, tc.want, item.VideoReference)
		assert.Nil(t, item.Parameters)
	}
}

func TestCatalogRequiresAccessAndUsableCapabilities(t *testing.T) {
	access := map[string]Access{"ok": {Description: "Visible", Ratio: 1.5}}
	routes := []Route{
		{Group: "denied", Model: "other", Capabilities: Capabilities{Video: true}},
		{Group: "ok", Model: "  ", Capabilities: Capabilities{Text: true}},
		{Group: "ok", Model: "bad-rates", VideoOnly: &VideoOnly{Profile: ParameterProfile{Durations: []int{5}}}},
		{Group: "ok", Model: "empty"},
	}
	assert.Equal(t, []Group{}, BuildCatalog(access, routes))
	routes = append(routes, Route{Group: "ok", Model: " z ", Capabilities: Capabilities{Audio: true, Image: true}},
		Route{Group: "ok", Model: "happywan", Capabilities: Capabilities{Video: true}},
		Route{Group: "ok", Model: "z", Capabilities: Capabilities{Text: true}})
	groups := BuildCatalog(access, routes)
	assert.Equal(t, []Group{{ID: "ok", Description: "Visible", Ratio: 1.5, Models: []Model{
		{ID: "happywan", Capabilities: []string{"video"}, PromptMaxChars: 5000},
		{ID: "z", Capabilities: []string{"image", "text", "audio"}},
	}}}, groups)
	assert.False(t, Allows(groups, "denied", "other", "video"))
	assert.False(t, Allows(groups, "ok", "z", "video"))
	assert.False(t, Allows(groups, "ok", " z ", "text"))
	assert.False(t, Allows(groups, "ok", "z", ""))
	assert.Equal(t, []Group{}, BuildCatalog(nil, routes))
}

func TestRulePriorityAndDuplicateExactCompatibility(t *testing.T) {
	rules := []Rule{{Contains, "mid"}, {Suffix, "end"}, {Prefix, "pre"}, {Exact, "pre-mid-end"}, {Exact, "pre-mid-end"}, {Prefix, "pre-mid"}, {Exact, "unused"}}
	names := []string{"pre-mid-end", "pre-mid", "mid-end", "mid", "other", "pre-mid"}
	assert.Equal(t, map[string]int{"pre-mid-end": 4, "pre-mid": 2, "mid-end": 1, "mid": 0, "unused": 6}, Index(rules, names))
	assert.Equal(t, 3, Match(rules, "pre-mid-end"))
	assert.Equal(t, -1, Match(rules, "other"))
}

func TestGroupParameterOverrideAndExplicitFalse(t *testing.T) {
	params := ModelParameters{
		Video:  ParameterProfile{Durations: []int{10}, Resolutions: []string{"720p"}, GenerateAudio: []bool{true}},
		Groups: map[string]ParameterOverride{"free": {Video: ParameterProfile{Durations: []int{5}}}},
	}
	require.NoError(t, params.Validate())
	five, ten, off := 5, 10, false
	free := params.Profile("video", "free")
	require.NoError(t, free.ValidateRequest(Values{Duration: &five, Resolution: "720p"}))
	assert.Error(t, free.ValidateRequest(Values{Duration: &ten}))
	assert.Error(t, free.ValidateRequest(Values{GenerateAudio: &off}))
	assert.Error(t, free.ValidateRequest(Values{Resolution: "1080p"}))
	assert.NoError(t, params.Profile("video", "paid").ValidateRequest(Values{Duration: &ten}))
	params.Image.Counts = []int{-1}
	assert.Error(t, params.Validate())
}
