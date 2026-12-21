package sora

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVideoRouteProbe(t *testing.T) {
	for _, model := range []string{
		"sd2.0-gw-jm-mini-720p-lj",
		"sd2.0-gw-jm-fast-480p-lj",
		"sd2.5-gw-jm-480p-lj",
		"sd2.5-gw-jm-flash-480p-lj",
	} {
		for _, format := range []string{"json", "multipart"} {
			t.Run(model+"/"+format, func(t *testing.T) {
				for _, tc := range []struct {
					studio bool
					input  string
					want   string
				}{
					{false, "pan", "pan\n\n@image1"},
					{true, "pan", "pan\n\n@image1"},
					{false, "@image1 pan", "@image1 pan"},
					{true, "@image1 pan", "@image1 pan"},
				} {
					const ref = "https://example.invalid/a.png"
					var payload bytes.Buffer
					contentType := "application/json"
					if format == "json" {
						body, err := common.Marshal(zbcVideoBody{Prompt: tc.input, Model: "alias", Seconds: 5, Images: []string{ref}})
						require.NoError(t, err)
						payload.Write(body)
					} else {
						w := multipart.NewWriter(&payload)
						require.NoError(t, w.WriteField("model", "alias"))
						require.NoError(t, w.WriteField("seconds", "5"))
						require.NoError(t, w.WriteField("prompt", tc.input))
						require.NoError(t, w.WriteField("input_reference", ref))
						require.NoError(t, w.Close())
						contentType = w.FormDataContentType()
					}
					c, info, a := zenveoTestRequest(t, "alias", &payload, contentType)
					info.ChannelId, info.ChannelBaseUrl = 88, "https://openzbc.top"
					info.UpstreamModelName, info.PublicTaskID = model, "synthetic"
					a.Init(info)
					if tc.studio {
						common.SetContextKey(c, constant.ContextKeyStudioJobID, "synthetic")
					}
					sub, err := parseZBCVideoSubmission(c)
					require.NoError(t, err)
					c.Set(zbcSubmissionKey, sub)
					r, err := a.BuildRequestBody(c, info)
					require.NoError(t, err)
					var sent zbcVideoBody
					require.NoError(t, common.DecodeJson(r, &sent))
					assert.Equal(t, model, sent.Model)
					assert.Equal(t, []string{ref}, sent.Images)
					assert.Equal(t, tc.want, sent.Prompt)
					assert.Equal(t, tc.input, sub.body.Prompt)
				}
			})
		}
	}
}

func TestZBCMixedReferences(t *testing.T) {
	const upstream = "sd2.5-gw-jm-flash-480p-lj"
	const raw = `{"model":"alias","prompt":"@image2 pan @audio1","duration":"5","images":["https://example.invalid/first","https://example.invalid/second"],"videos":["https://example.invalid/v"],"audios":["https://example.invalid/a"],"seed":0,"extra":{"keep":false}}`
	c, info, a := zenveoTestRequest(t, "alias", strings.NewReader(raw), "application/json")
	info.UpstreamModelName, info.PublicTaskID = upstream, "fixture"
	sub, err := parseZBCVideoSubmission(c)
	require.NoError(t, err)
	for range 2 {
		out, err := a.buildZBCVideoBody(c, info, sub)
		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, common.DecodeJson(out, &got))
		assert.Equal(t, "@image2 pan @audio1\n\n@image1 @video1", got["prompt"])
		assert.Equal(t, []any{"https://example.invalid/first", "https://example.invalid/second"}, got["images"])
		assert.Equal(t, float64(0), got["seed"])
		assert.Equal(t, map[string]any{"keep": false}, got["extra"])
		assert.Equal(t, float64(5), got["seconds"])
		assert.NotContains(t, got, "duration")
	}
	assert.Equal(t, `"@image2 pan @audio1"`, string(sub.jsonFields["prompt"]))
	assert.Equal(t, `"5"`, string(sub.jsonFields["duration"]))
	info.UpstreamModelName = "other"
	original, err := a.buildZBCVideoBody(c, info, sub)
	require.NoError(t, err)
	var plain zbcVideoBody
	require.NoError(t, common.DecodeJson(original, &plain))
	assert.Equal(t, "@image2 pan @audio1", plain.Prompt)
	var payload bytes.Buffer
	w := multipart.NewWriter(&payload)
	for _, pair := range [][2]string{
		{"model", "alias"}, {"seconds", "5"}, {"prompt", "@image2 pan @audio1"},
		{"images", "https://example.invalid/first"}, {"reference_audio", "https://example.invalid/a"},
		{"reference_video", "https://example.invalid/v"},
	} {
		require.NoError(t, w.WriteField(pair[0], pair[1]))
	}
	part, err := w.CreateFormFile("input_reference", "second.png")
	require.NoError(t, err)
	_, err = part.Write([]byte("fixture"))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	uploads := 0
	mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "/v1/media", req.URL.Path)
		uploads++
		return gwayMockResponse(200, `{"url":"https://example.invalid/second"}`), nil
	})
	c, info, a = zenveoTestRequest(t, "alias", &payload, w.FormDataContentType())
	info.ChannelId, info.ChannelBaseUrl = 88, "https://openzbc.top"
	info.UpstreamModelName, info.PublicTaskID = upstream, "fixture"
	a.Init(info)
	sub, err = parseZBCVideoSubmission(c)
	require.NoError(t, err)
	out, err := a.buildZBCVideoBody(c, info, sub)
	require.NoError(t, err)
	var got zbcVideoBody
	require.NoError(t, common.DecodeJson(out, &got))
	assert.Equal(t, 1, uploads)
	assert.Equal(t, []string{"https://example.invalid/first", "https://example.invalid/second"}, got.Images)
	assert.Equal(t, "@image2 pan @audio1\n\n@image1 @video1", got.Prompt)
}

func TestZBCReferenceBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prompt string
		images int
		want   string
	}{
		{"ten is not one", "@image10", 10, "@image10\n\n@image1 @image2 @image3 @image4 @image5 @image6 @image7 @image8 @image9"},
		{"plain text", "pan", 0, "pan"},
		{"explicit repeated", "@image1 @image1", 1, "@image1 @image1"},
		{"exact limit", strings.Repeat("\u753b", 14991), 1, strings.Repeat("\u753b", 14991) + "\n\n@image1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := zbcVideoBody{Model: "alias", Prompt: tc.prompt, Seconds: 5}
			for range tc.images {
				body.Images = append(body.Images, "https://example.invalid/a")
			}
			raw, err := common.Marshal(body)
			require.NoError(t, err)
			c, info, a := zenveoTestRequest(t, "alias", bytes.NewReader(raw), "application/json")
			info.UpstreamModelName, info.PublicTaskID = "sd2.5-gw-jm-480p-lj", "fixture"
			sub, err := parseZBCVideoSubmission(c)
			require.NoError(t, err)
			out, err := a.buildZBCVideoBody(c, info, sub)
			require.NoError(t, err)
			var got zbcVideoBody
			require.NoError(t, common.DecodeJson(out, &got))
			require.Equal(t, utf8.RuneCountInString(tc.want), utf8.RuneCountInString(got.Prompt))
			assert.Equal(t, tc.want, got.Prompt)
		})
	}
}

func TestZBCDurationAliases(t *testing.T) {
	for _, tc := range []struct {
		fields string
		valid  bool
	}{
		{`"seconds":5,"duration":" 05 "`, true},
		{`"seconds":"5","duration":6`, false},
		{`"seconds":5,"duration":18446744073709551615`, false},
		{`"seconds":"bad","duration":5`, false},
		{`"seconds":5,"duration":null`, false},
	} {
		raw := `{"model":"alias","prompt":"pan",` + tc.fields + `}`
		c, info, a := zenveoTestRequest(t, "alias", strings.NewReader(raw), "application/json")
		sub, err := parseZBCVideoSubmission(c)
		if !tc.valid {
			require.ErrorContains(t, err, "duration")
			continue
		}
		require.NoError(t, err)
		info.UpstreamModelName, info.PublicTaskID = "happywan-480", "fixture"
		out, err := a.buildZBCVideoBody(c, info, sub)
		require.NoError(t, err)
		var sent map[string]any
		require.NoError(t, common.DecodeJson(out, &sent))
		assert.Equal(t, float64(5), sent["seconds"])
		assert.NotContains(t, sent, "duration")
	}
}

func TestHappyWanMappedReferences(t *testing.T) {
	for _, input := range []string{"videos", "reference_video", "upload", "image and audio"} {
		t.Run(input, func(t *testing.T) {
			var payload bytes.Buffer
			contentType := "application/json"
			if input == "upload" {
				w := multipart.NewWriter(&payload)
				require.NoError(t, w.WriteField("model", "alias"))
				require.NoError(t, w.WriteField("prompt", "pan"))
				require.NoError(t, w.WriteField("seconds", "5"))
				file, err := w.CreateFormFile("video[]", "clip.mp4")
				require.NoError(t, err)
				_, err = file.Write([]byte("fixture"))
				require.NoError(t, err)
				require.NoError(t, w.Close())
				contentType = w.FormDataContentType()
			} else {
				fields := map[string]any{"model": "alias", "prompt": "pan", "seconds": 5}
				switch input {
				case "videos":
					fields[input] = []string{"https://example.invalid/clip"}
				case "reference_video":
					fields[input] = "https://example.invalid/clip"
				default:
					fields["prompt"] = "@audio1 pan"
					fields["image"] = "https://example.invalid/frame"
					fields["audios"] = []string{"https://example.invalid/audio"}
				}
				raw, err := common.Marshal(fields)
				require.NoError(t, err)
				payload.Write(raw)
			}
			c, info, a := zenveoTestRequest(t, "alias", &payload, contentType)
			sub, err := parseZBCVideoSubmission(c)
			require.NoError(t, err)
			c.Set(zbcSubmissionKey, sub)
			info.PublicTaskID = "fixture"
			for _, name := range []string{"happywan-480", "happywan-720", "happywan-1080"} {
				info.UpstreamModelName = name + "-nv"
				taskErr := a.ValidateMappedTask(c, info)
				if input == "image and audio" {
					require.Nil(t, taskErr)
					out, err := a.BuildRequestBody(c, info)
					require.NoError(t, err)
					var sent zbcVideoBody
					require.NoError(t, common.DecodeJson(out, &sent))
					assert.Equal(t, "@audio1 pan\n\n@image1", sent.Prompt)
					assert.Equal(t, []string{"https://example.invalid/frame"}, sent.Images)
					assert.Equal(t, []string{"https://example.invalid/audio"}, sent.Audios)
					continue
				}
				require.NotNil(t, taskErr)
				assert.True(t, taskErr.LocalError)
				assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
				assert.Equal(t, "video_invalid_reference", taskErr.Code)
				info.UpstreamModelName = name
				require.Nil(t, a.ValidateMappedTask(c, info))
			}
		})
	}
}

func TestZBCMiniMappedFields(t *testing.T) {
	const mini480, mini720 = "sd2.0-gw-jm-mini-480p-lj", "sd2.0-gw-jm-mini-720p-lj"
	for _, tc := range []struct {
		model, extra, code string
	}{
		{mini480, `"size":"480p"`, ""},
		{mini720, `"size":"720P","generate_audio":false`, ""},
		{mini480, `"size":"720p"`, "invalid_size"},
		{mini720, `"size":"720x1280"`, "invalid_size"},
		{mini480, `"generate_audio":true`, "invalid_zbc_video_request"},
		{mini480, `"generate_audio":false`, "invalid_zbc_video_request"},
	} {
		raw := `{"model":"alias","prompt":"pan","seconds":5,"aspect_ratio":"16:9","seed":0,` + tc.extra + `}`
		c, info, a := zenveoTestRequest(t, "alias", strings.NewReader(raw), "application/json")
		info.UpstreamModelName, info.PublicTaskID = tc.model, "fixture"
		sub, err := parseZBCVideoSubmission(c)
		require.NoError(t, err)
		c.Set(zbcSubmissionKey, sub)
		taskErr := a.ValidateMappedTask(c, info)
		if tc.code != "" {
			require.NotNil(t, taskErr)
			assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
			assert.Equal(t, tc.code, taskErr.Code)
			continue
		}
		require.Nil(t, taskErr)
		out, err := a.BuildRequestBody(c, info)
		require.NoError(t, err)
		var sent map[string]any
		require.NoError(t, common.DecodeJson(out, &sent))
		assert.NotContains(t, sent, "size")
		assert.Equal(t, "16:9", sent["aspect_ratio"])
		assert.Equal(t, float64(0), sent["seed"])
		if tc.model == mini720 {
			assert.Equal(t, false, sent["generate_audio"])
		}
		info.UpstreamModelName = "sd2.0-gw-jm-fast-480p-lj"
		out, err = a.BuildRequestBody(c, info)
		require.NoError(t, err)
		sent = nil
		require.NoError(t, common.DecodeJson(out, &sent))
		assert.Contains(t, sent, "size")
	}
	for key, value := range map[string]string{"size": "1080p", "generate_audio": "false"} {
		var payload bytes.Buffer
		w := multipart.NewWriter(&payload)
		for k, v := range map[string]string{"model": "alias", "prompt": "pan", "duration": "5", key: value} {
			require.NoError(t, w.WriteField(k, v))
		}
		require.NoError(t, w.Close())
		c, info, a := zenveoTestRequest(t, "alias", &payload, w.FormDataContentType())
		info.UpstreamModelName = mini480
		sub, err := parseZBCVideoSubmission(c)
		require.NoError(t, err)
		c.Set(zbcSubmissionKey, sub)
		taskErr := a.ValidateMappedTask(c, info)
		require.NotNil(t, taskErr)
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
		assert.Contains(t, taskErr.Message, key)
	}
}
