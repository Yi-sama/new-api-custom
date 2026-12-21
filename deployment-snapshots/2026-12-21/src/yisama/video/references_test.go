package video

import (
	"bytes"
	"errors"
	"math"
	"mime/multipart"
	"net/textproto"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGwayReferencePricing(t *testing.T) {
	fields := map[string]any{"materials": []any{map[string]any{"type": "image"}, map[string]any{"type": "audio"}}}
	hasVideo, err := GwayHasReferenceVideo(fields, nil)
	require.NoError(t, err)
	assert.False(t, hasVideo)

	fields["materials"] = []any{map[string]any{"type": "video"}}
	hasVideo, err = GwayHasReferenceVideo(fields, nil)
	require.NoError(t, err)
	assert.True(t, hasVideo)

	fields["videos"] = []any{"https://example.org/clip"}
	fields["materials"] = []any{map[string]any{"type": "unknown"}}
	_, err = GwayHasReferenceVideo(fields, nil)
	require.ErrorContains(t, err, "material type")
}

func TestGwayStudioFrameOrderAndMediaChecks(t *testing.T) {
	profile := GwayStudioProfile{
		GwayUploadLimits: GwayUploadLimits{MaxFiles: 2, MaxFileBytes: 32 << 20},
		Modes:            []string{"frames", "reference"}, FrameRatio: "auto", Images: 2, Videos: 1,
	}
	fields := map[string]any{"mode": "frames", "aspect_ratio": "1:1", "size": "720x1280", "studio_video_upload": "gway"}
	mode, err := profile.Normalize(fields)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"ratio": "auto"}, fields)
	header := textproto.MIMEHeader{"Content-Type": {"image/png"}}
	form := &multipart.Form{File: map[string][]*multipart.FileHeader{
		"end_frame": {{Filename: "end.png", Size: 1, Header: header}},
	}}
	_, err = profile.ValidateFiles(mode, form)
	require.ErrorContains(t, err, "both required")
	form.File["first_frame"] = []*multipart.FileHeader{{Filename: "first.png", Size: 1, Header: header}}
	hasVideo, err := profile.ValidateFiles(mode, form)
	require.NoError(t, err)
	assert.False(t, hasVideo)
	err = MapGwayReferences(fields, form, true, profile.GwayUploadLimits, nil, func(file *multipart.FileHeader, kind string) (string, error) {
		assert.Equal(t, "image", kind)
		return "https://example.org/" + file.Filename, nil
	})
	require.NoError(t, err)
	assert.Equal(t, []map[string]string{
		{"type": "first_frame", "url": "https://example.org/first.png"},
		{"type": "end_frame", "url": "https://example.org/end.png"},
	}, fields["images"])

	form.File = map[string][]*multipart.FileHeader{"reference_video": {{Size: 1, Header: header}}}
	_, err = profile.ValidateFiles("reference", form)
	require.ErrorContains(t, err, "matching media type")
	form.File["reference_video"][0].Header.Set("Content-Type", "video/mp4")
	hasVideo, err = profile.ValidateFiles("reference", form)
	require.NoError(t, err)
	assert.True(t, hasVideo)
}

func TestGwayUploadFailureStopsMapping(t *testing.T) {
	form := &multipart.Form{File: map[string][]*multipart.FileHeader{
		"input_reference": {{Size: 1}, {Size: 1}, {Size: 1}},
	}}
	fields := map[string]any{}
	calls := 0
	failure := errors.New("upload failed")
	err := MapGwayReferences(fields, form, false, GwayUploadLimits{MaxFiles: 20, MaxFileBytes: 32 << 20}, nil,
		func(*multipart.FileHeader, string) (string, error) {
			calls++
			if calls == 2 {
				return "", failure
			}
			return "https://example.org/first", nil
		})
	require.ErrorIs(t, err, failure)
	assert.Equal(t, 2, calls)
	assert.NotContains(t, fields, "images")
}

func TestZBCMixedReferencesAndMentionLimit(t *testing.T) {
	form := &multipart.Form{
		Value: map[string][]string{
			"model": {"alias"}, "prompt": {"@image2 move"}, "duration": {" 15 "}, "aspect_ratio": {"9:16"},
			"image[]": {"https://example.org/image"}, "audio": {"https://example.org/audio"},
		},
		File: map[string][]*multipart.FileHeader{
			"input_reference": {{Filename: "frame", Size: 1}}, "reference_video": {{Filename: "clip", Size: 1}},
		},
	}
	body, files, err := ParseZBCForm(form, 15)
	require.NoError(t, err)
	assert.Equal(t, 15, body.Seconds)
	assert.Equal(t, "9:16", body.AspectRatio)
	prompt, err := body.StudioPrompt(files)
	require.NoError(t, err)
	assert.Equal(t, "@image2 move\n\n@image1 @video1 @audio1", prompt)
	assert.Equal(t, "@image2 move", body.Prompt)
	body.Prompt = strings.Repeat("x", 15000)
	_, err = body.StudioPrompt(files)
	require.ErrorContains(t, err, "15000")
	err = body.MapUploads(files, func(file *multipart.FileHeader) (string, error) {
		return "https://example.org/" + file.Filename, nil
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"https://example.org/image", "https://example.org/frame"}, body.Images)
	assert.Equal(t, []string{"https://example.org/clip"}, body.Videos)
	assert.Equal(t, []string{"https://example.org/audio"}, body.Audios)
}

func TestZBCSingleImageAliases(t *testing.T) {
	const first, second = "https://example.org/first", "https://example.org/second"
	body := ZBCBody{Prompt: "pan"}
	require.NoError(t, body.MergeImageAlias(""))
	assert.False(t, body.HasReferences(nil))
	require.NoError(t, body.MergeImageAlias(first))
	require.NoError(t, body.MergeImageAlias(first))
	assert.True(t, body.HasReferences(nil))
	assert.Equal(t, []string{first}, body.Images)
	prompt, err := body.StudioPrompt(nil)
	require.NoError(t, err)
	assert.Equal(t, "pan\n\n@image1", prompt)

	for _, invalid := range []string{"http://example.org/image", "https://user@example.org/image", "https:///image"} {
		require.ErrorIs(t, body.MergeImageAlias(invalid), ErrZBCInvalidImageURL)
	}
	require.ErrorContains(t, body.MergeImageAlias(second), "images")
	assert.Equal(t, []string{first}, body.Images)
	body.Images = []string{first, second}
	require.ErrorContains(t, body.MergeImageAlias(first), "images")
	assert.Equal(t, []string{first, second}, body.Images)
}

func TestZBCRejectsMismatchedMentions(t *testing.T) {
	body := ZBCBody{Images: []string{"https://example.org/a"}}
	for _, tc := range []struct{ prompt, kind string }{
		{"@image0", "image"},
		{"@image01", "image"},
		{"@image2", "image"},
		{"@image99999999999999999999", "image"},
		{"@image1 pan @video1", "video"},
		{"@audio1", "audio"},
	} {
		t.Run(tc.prompt, func(t *testing.T) {
			body.Prompt = tc.prompt
			prompt, err := body.StudioPrompt(nil)
			require.ErrorContains(t, err, "@"+tc.kind)
			assert.Empty(t, prompt)
		})
	}
}

func TestZBCMentionBudgetCountsRunesAndSeparators(t *testing.T) {
	body := ZBCBody{
		Prompt: strings.Repeat("\u753b", 14983),
		Images: []string{"https://example.org/a"}, Videos: []string{"https://example.org/v"},
	}
	prompt, err := body.StudioPrompt(nil)
	require.NoError(t, err)
	assert.Equal(t, body.Prompt+"\n\n@image1 @video1", prompt)
	body.Prompt += "x"
	_, err = body.StudioPrompt(nil)
	require.ErrorIs(t, err, ErrZBCPromptTooLong)
	body.Prompt = prompt + "!"
	_, err = body.StudioPrompt(nil)
	require.ErrorIs(t, err, ErrZBCPromptTooLong)
}

func TestZBCRejectsInvalidFormData(t *testing.T) {
	form := &multipart.Form{
		Value: map[string][]string{"model": {"demo"}, "prompt": {"scene"}, "seconds": {"16"}},
		File:  map[string][]*multipart.FileHeader{"reference_video": {{Size: 200<<20 + 1}}},
	}
	_, _, err := ParseZBCForm(form, 15)
	require.ErrorContains(t, err, "200 MiB")
	form.File = nil
	_, _, err = ParseZBCForm(form, 15)
	require.ErrorContains(t, err, "positive whole number")
	form.Value["seconds"] = []string{"15"}
	form.Value["videos[]"] = []string{"http://example.org/video"}
	_, _, err = ParseZBCForm(form, 15)
	require.ErrorContains(t, err, "HTTPS")
}

func TestZBCFormDurationAliases(t *testing.T) {
	for _, tc := range []struct {
		seconds, duration []string
		valid             bool
	}{
		{[]string{" 05 "}, []string{"5"}, true},
		{[]string{""}, []string{"5"}, true},
		{[]string{"5"}, []string{"6"}, false},
		{[]string{"5"}, []string{"18446744073709551615"}, false},
		{[]string{"5", "6"}, nil, false},
		{nil, []string{"5", "0"}, false},
	} {
		form := &multipart.Form{Value: map[string][]string{
			"model": {"alias"}, "prompt": {"pan"}, "seconds": tc.seconds, "duration": tc.duration,
		}}
		body, _, err := ParseZBCForm(form, 15)
		if tc.valid {
			require.NoError(t, err)
			assert.Equal(t, 5, body.Seconds)
		} else {
			require.ErrorContains(t, err, "duration")
		}
	}
}

func TestZenveoCombinesHostedAndUploadedReferences(t *testing.T) {
	p := ZenveoProfile{
		Profile: Profile{Currency: "USD", BillingUnit: "second", Resolutions: []string{"720p"}, Durations: []int{5}, MaxSeconds: 30},
		Limits:  map[string]int{"images": 2, "videos": 2},
	}
	fields := map[string]any{
		"model": "demo", "prompt": "scene", "input_reference": "https://example.org/hosted",
		"videos": []any{"https://example.org/hosted-clip"},
	}
	selection, err := NormalizeZenveo(fields, p, false, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"https://example.org/hosted-clip"}, selection.Videos)

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("reference_video", "clip")
	require.NoError(t, err)
	_, err = part.Write([]byte("video"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	form, err := multipart.NewReader(&buf, writer.Boundary()).ReadForm(1024)
	require.NoError(t, err)
	defer form.RemoveAll()
	form.File["images[]"] = []*multipart.FileHeader{{Filename: "uploaded", Size: 1}}
	measure := func(data []byte) (float64, error) {
		assert.Equal(t, "video", string(data))
		return 2.5, nil
	}
	seconds, err := selection.ValidateUploads(form, 1.25, measure)
	require.NoError(t, err)
	assert.Equal(t, 3.75, seconds)
	err = MapZenveoUploads(fields, form, func(file *multipart.FileHeader) (string, error) {
		return "https://example.org/" + file.Filename, nil
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"https://example.org/hosted", "https://example.org/uploaded"}, fields["images"])
	assert.Equal(t, []string{"https://example.org/hosted-clip", "https://example.org/clip"}, fields["videos"])
	form.File["input_reference"] = []*multipart.FileHeader{{Size: 1}}
	_, err = selection.ValidateUploads(form, 1.25, measure)
	require.ErrorContains(t, err, "最多支持 2 张参考图，已提交 3 张")
	require.NotContains(t, err.Error(), "Zenveo")
}

func TestZenveoRejectsBadReferenceDurations(t *testing.T) {
	for _, seconds := range []float64{0, -1, 45.01, math.NaN(), math.Inf(1)} {
		_, err := ZenveoReferenceDuration(seconds, nil)
		assert.Error(t, err)
	}
	seconds, err := ZenveoReferenceDuration(45, nil)
	require.NoError(t, err)
	assert.Equal(t, 45.0, seconds)
}

func TestMediaUploadURLAndExpiry(t *testing.T) {
	const link = "https://example.org/clip?sig=abc"
	for _, zenveo := range []bool{true, false} {
		_, err := ValidateMediaUpload("http://example.org/clip", zenveo, 101, 100)
		require.ErrorContains(t, err, "HTTPS")
	}
	_, err := ValidateMediaUpload(link, true, 100, 100)
	require.ErrorContains(t, err, "expiry")
	got, err := ValidateMediaUpload(link, true, 101, 100)
	require.NoError(t, err)
	assert.Equal(t, link, got)
	got, err = ValidateMediaUpload(link, false, 0, 100)
	require.NoError(t, err)
	assert.Equal(t, link, got)
}
