package service

import (
	"mime/multipart"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/yisama/studio"
	"github.com/QuantumNous/new-api/yisama/video"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestVideoStudioCatalogReferenceLimits(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	require.NoError(t, db.AutoMigrate(&model.Model{}))
	const name = "alias-video"
	const endpoints = `{"openai-video":"/v1/videos"}`
	const raw = `{"provider":"zenveo","fixed_resolution":true,"video":{"resolutions":["720p"]},
		"reference_limits":{"images":2,"videos":0,"audios":1,"internal":99},
		"zenveo_tariff":{"private":"hidden"}}`
	require.NoError(t, db.Create(&model.Channel{
		Id: 90, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled,
		BaseURL: common.GetPointer("https://zenveo.vip"), Name: "private-channel", Key: "test-only",
	}).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "default", Model: name, ChannelId: 90, Enabled: true}).Error)
	meta := &model.Model{ModelName: name, Status: 1, Endpoints: endpoints, Parameters: raw}
	require.NoError(t, db.Create(meta).Error)
	metadataReads := 0
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("catalog:count_metadata", func(tx *gorm.DB) {
		if tx.Statement.Table == "models" {
			metadataReads++
		}
	}))
	readModel := func() VideoStudioCatalogModel {
		t.Helper()
		metadataReads = 0
		groups, err := GetVideoStudioCatalog("default")
		require.NoError(t, err)
		assert.Equal(t, 1, metadataReads)
		require.Len(t, groups, 1)
		require.Len(t, groups[0].Models, 1)
		item := groups[0].Models[0]
		require.Equal(t, name, item.ID)
		return item
	}

	item := readModel()
	data, err := common.Marshal(item)
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"alias-video","capabilities":["video","text"],
		"parameters":{"image":{},"video":{"resolutions":["720p"],"aspect_ratios":["auto","16:9","9:16","1:1"]}},
		"video_reference":{"protocol":"reference_limits","images":2,"videos":0,"audios":1,"max_files":3,"max_file_bytes":67108864}}`, string(data))

	// The catalog must track changes without a restart. Defaults apply to
	// missing and negative limits, but zero must disable uploads.
	for _, tc := range []struct {
		parameters string
		want       *studio.VideoReference
	}{
		{`{"provider":"zenveo","reference_limits":{"images":0,"videos":0,"audios":0}}`,
			&studio.VideoReference{Protocol: "reference_limits", MaxFileBytes: 64 << 20}},
		{`{"provider":"zenveo","reference_limits":{"images":-1,"videos":3}}`,
			&studio.VideoReference{Protocol: "reference_limits", Images: 50, Videos: 3, Audios: 10, MaxFiles: 63, MaxFileBytes: 64 << 20}},
		{`{"provider":"zenveo"}`,
			&studio.VideoReference{Protocol: "reference_limits", Images: 50, Videos: 10, Audios: 10, MaxFiles: 70, MaxFileBytes: 64 << 20}},
		{`{"provider":"other","reference_limits":{"images":1}}`, nil},
		{`{"provider":"zenveo","reference_limits":{"images":"bad"}}`, nil},
	} {
		require.NoError(t, db.Model(meta).Update("parameters", tc.parameters).Error)
		assert.Equal(t, tc.want, readModel().VideoReference, tc.parameters)
	}

	require.NoError(t, db.Model(meta).Updates(map[string]any{"parameters": raw, "name_rule": model.NameRulePrefix}).Error)
	assert.Nil(t, readModel().VideoReference)
	require.NoError(t, db.Model(meta).Updates(map[string]any{"name_rule": model.NameRuleExact, "endpoints": ""}).Error)
	assert.Nil(t, readModel().VideoReference)
	require.NoError(t, db.Model(meta).Update("endpoints", endpoints).Error)
	require.NoError(t, db.Create(&model.Channel{
		Id: 94, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled,
		BaseURL: common.GetPointer("https://zenveo.vip"), Key: "test-only",
	}).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "default", Model: name, ChannelId: 94, Enabled: true}).Error)
	assert.Nil(t, readModel().VideoReference)
	require.NoError(t, db.Model(meta).Update("status", 0).Error)
	groups, err := GetVideoStudioCatalog("default")
	require.NoError(t, err)
	assert.Empty(t, groups)
}

func TestVideoStudioReferenceLimitsMatchUploads(t *testing.T) {
	profile := video.ZenveoProfile{
		Profile: video.Profile{Currency: "USD", BillingUnit: "second", Durations: []int{5}, MaxSeconds: 45, Resolutions: []string{"720p"}},
		Limits:  map[string]int{"images": 1, "audios": 0},
	}
	ref := zenveoStudioReference(`{"provider":"zenveo","reference_limits":{"images":1,"audios":0}}`)
	require.NotNil(t, ref)
	selection, err := video.NormalizeZenveo(map[string]any{"model": "alias-video", "prompt": "scene", "seconds": "5"}, profile, true, nil)
	require.NoError(t, err)
	file := &multipart.FileHeader{Size: int64(ref.MaxFileBytes)}
	form := &multipart.Form{File: map[string][]*multipart.FileHeader{"images": {file}}}
	_, err = selection.ValidateUploads(form, 0, nil)
	require.NoError(t, err)
	file.Size++
	_, err = selection.ValidateUploads(form, 0, nil)
	require.ErrorContains(t, err, "64 MiB")
	file.Size = 1
	form.File["input_reference"] = []*multipart.FileHeader{file}
	_, err = selection.ValidateUploads(form, 0, nil)
	require.ErrorContains(t, err, "当前模型最多支持 1 张参考图，已提交 2 张")
	require.NotContains(t, err.Error(), "Zenveo")
	form.File = map[string][]*multipart.FileHeader{"audios": {file}}
	_, err = selection.ValidateUploads(form, 0, nil)
	require.ErrorContains(t, err, "当前模型不支持上传参考音频")
}

func TestStudioImageReferenceBudget(t *testing.T) {
	p := video.ZenveoProfile{
		Profile: video.Profile{Currency: "USD", BillingUnit: "second", Durations: []int{5}, MaxSeconds: 45, Resolutions: []string{"1080p"}},
		Limits:  map[string]int{"images": 2, "videos": 0, "audios": 0},
	}
	fields := map[string]any{"model": "test", "prompt": "scene", "mode": "reference", "seconds": "5", "resolution": "1080p"}
	selection, err := video.NormalizeZenveo(fields, p, true, nil)
	require.NoError(t, err)
	file := &multipart.FileHeader{Size: 1}
	form := &multipart.Form{File: map[string][]*multipart.FileHeader{"input_reference": {file, file, file, file}}}
	_, err = selection.ValidateUploads(form, 0, nil)
	require.ErrorContains(t, err, "最多支持 2 张参考图，已提交 4 张")
	form.File["input_reference"] = form.File["input_reference"][:2]
	_, err = selection.ValidateUploads(form, 0, nil)
	require.NoError(t, err)
}
