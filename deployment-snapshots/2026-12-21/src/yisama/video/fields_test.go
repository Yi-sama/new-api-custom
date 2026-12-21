package video

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHeyRoutePriceSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		fields     map[string]any
		seconds    int
		resolution string
		priceKey   string
	}{
		{"base price", map[string]any{"model": "minimax-h3-original-768p"}, 4, "", "minimax-h3-original-768p"},
		{"grok explicit", map[string]any{"model": "grok-video", "duration": "10"}, 10, "", "grok-video"},
		{"grok cap", map[string]any{"model": "grok-imagine-video", "resolution": " 1080P "}, 8, "720p", "grok-imagine-video-720p"},
		{"grok 1.5", map[string]any{"model": "grok-imagine-video-1.5", "resolution": "1080p"}, 8, "1080p", "grok-imagine-video-1.5-1080p"},
		{"extend", map[string]any{"model": "seedance-2.5", "resolution": "480p", "seconds": 30, "omni_reference_task_type": "extend"}, 30, "720p", "seedance-2.5-720p"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.fields["prompt"] = "scene"
			got, err := NormalizeHeyRoute(tc.fields, 30)
			require.NoError(t, err)
			assert.Equal(t, tc.seconds, got.Seconds)
			assert.Equal(t, tc.resolution, got.Resolution)
			assert.Equal(t, tc.priceKey, got.PriceKey)
			assert.Equal(t, "scene", got.Prompt)
		})
	}
}

func TestHeyRouteRejectsUnpriceableRequests(t *testing.T) {
	for _, fields := range []map[string]any{
		{"model": "grok-video"},
		{"model": "grok-video", "seconds": 8},
		{"model": "grok-imagine-video", "seconds": 8, "duration": "9"},
		{"model": "grok-imagine-video", "seconds": 1.5},
		{"model": "seedance-2.5", "seconds": 21},
		{"model": "seedance-2.5", "omni_reference_task_type": "extend"},
		{"model": "seedance-2.5", "omni_reference_task_type": "edit", "seconds": 6},
	} {
		fields["prompt"] = "scene"
		_, err := NormalizeHeyRoute(fields, 20)
		assert.Error(t, err, "%v", fields)
	}
}

func TestGwayNormalizesBillingAndPreservesProviderFields(t *testing.T) {
	profile := Profile{Currency: "CNY", BillingUnit: "second", Durations: []int{5, 15}, Resolutions: []string{"480p", "720p"}, MaxSeconds: 15}
	fields := map[string]any{
		"model": "demo", "prompt": "scene", "seconds": "15", "input_reference": "https://example.org/image",
		"metadata": map[string]any{"seconds": 15, "resolution": " 720P ", "watermark": false, "seed": 0},
	}
	got, err := NormalizeGway(fields, profile, nil)
	require.NoError(t, err)
	assert.Equal(t, Selection{Name: "demo", Seconds: 15, Resolution: "720p"}, got)
	assert.Equal(t, map[string]any{
		"model": "demo", "prompt": "scene", "duration": 15, "resolution": "720p",
		"images": []string{"https://example.org/image"}, "watermark": false, "seed": 0,
	}, fields)
}

func TestGwayRejectsConflictingOrUnboundedFields(t *testing.T) {
	profile := Profile{Currency: "USD", BillingUnit: "second", Durations: []int{5, 10, 25}, RequireDuration: true, Resolutions: []string{"720p"}, MaxSeconds: 20}
	for _, tc := range []struct {
		fields map[string]any
		want   string
	}{
		{map[string]any{}, "requires an explicit duration"},
		{map[string]any{"seconds": 5, "duration": 10}, "must match"},
		{map[string]any{"seconds": 5, "metadata": map[string]any{"seconds": 10}}, "conflicting"},
		{map[string]any{"metadata": map[string]any{"duration": 25}}, "unsupported video duration"},
		{map[string]any{"metadata": map[string]any{"n": 2}}, "exactly one output"},
		{map[string]any{"seconds": 5, "images": []any{}, "input_reference": "link"}, "either input_reference or images"},
	} {
		tc.fields["model"], tc.fields["prompt"] = "demo", "scene"
		_, err := NormalizeGway(tc.fields, profile, nil)
		assert.ErrorContains(t, err, tc.want)
	}
}

func TestZenveoPerRequestDurationAndStudioFields(t *testing.T) {
	p := ZenveoProfile{Profile: Profile{Currency: "USD", BillingUnit: "request", Resolutions: []string{"720p"}, MaxSeconds: 30}, FixedResolution: true}
	fields := map[string]any{"model": "demo", "prompt": "scene", "aspect_ratio": "auto", "mode": "text", "seed": 0, "watermark": false}
	got, err := NormalizeZenveo(fields, p, true, nil)
	require.NoError(t, err)
	assert.Equal(t, 0, got.Seconds)
	assert.Equal(t, "720p", got.Resolution)
	assert.Equal(t, map[string]any{"model": "demo", "prompt": "scene", "seed": 0, "watermark": false}, fields)

	p.FixedResolution = false
	fields["metadata"] = `{"duration":30}`
	got, err = NormalizeZenveo(fields, p, false, func(text string, target any) error {
		require.Equal(t, `{"duration":30}`, text)
		*target.(*map[string]any) = map[string]any{"duration": 30}
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 30, got.Seconds)
	assert.Equal(t, "30", fields["seconds"])
	assert.Equal(t, "720p", fields["resolution"])
	assert.Equal(t, "16:9", fields["ratio"])
	assert.NotContains(t, fields, "duration")
}

func TestZenveoRejectsOverridesAndBadReferences(t *testing.T) {
	p := ZenveoProfile{Profile: Profile{Currency: "USD", BillingUnit: "request", Resolutions: []string{"720p"}, MaxSeconds: 30}, Limits: map[string]int{"videos": 0}}
	for _, tc := range []struct {
		fields map[string]any
		want   string
	}{
		{map[string]any{"metadata": map[string]any{"seconds": 31}}, "unsupported video duration"},
		{map[string]any{"metadata": map[string]any{"reference_video_seconds": 2}}, "unsupported Zenveo field"},
		{map[string]any{"parameters": map[string]any{"duration": 5}}, "unsupported Zenveo field"},
		{map[string]any{"aspect_ratio": "9:16", "ratio": "16:9"}, "conflicting video aspect ratio"},
		{map[string]any{"images": []any{"https://user@example.org/img"}}, "must be HTTPS URLs"},
		{map[string]any{"videos": []any{"https://example.org/clip"}}, "当前模型不支持上传参考视频"},
	} {
		tc.fields["model"], tc.fields["prompt"] = "demo", "scene"
		_, err := NormalizeZenveo(tc.fields, p, false, nil)
		assert.ErrorContains(t, err, tc.want)
	}
}
