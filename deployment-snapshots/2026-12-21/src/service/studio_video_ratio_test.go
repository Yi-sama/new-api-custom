package service

import (
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"testing"
)

func TestStudioVideoFixedResolutionFraming(t *testing.T) {
	previous := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { model.DB = previous; require.NoError(t, conn.Close()) })
	model.DB = db
	require.NoError(t, db.AutoMigrate(&model.Model{}))
	for _, tt := range []struct {
		name, raw string
		want      []string
	}{
		{"Y2-dola2.5-720-69d17e23-v1", `{"provider":"zenveo","fixed_resolution":true,"video":{"resolutions":["720p"],"durations":[5,15],"modes":["text","reference"]}}`, []string{"auto", "16:9", "9:16", "1:1"}},
		{"fixed-other", `{"provider":"other","fixed_resolution":true,"video":{"resolutions":["720p"]}}`, nil},
		{"declared", `{"provider":"zenveo","fixed_resolution":true,"video":{"aspect_ratios":["4:3"]}}`, []string{"4:3"}},
	} {
		require.NoError(t, db.Create(&model.Model{ModelName: tt.name, Status: 1, Parameters: tt.raw}).Error)
		_, _, params, _, err := videoStudioMetadataEndpoints(nil)
		require.NoError(t, err)
		require.NotNil(t, params[tt.name])
		assert.Equal(t, tt.want, params[tt.name].Video.AspectRatios)
		if tt.name == "Y2-dola2.5-720-69d17e23-v1" {
			require.NoError(t, ValidateVideoStudioParameters("default", tt.name, "video", VideoStudioParameterValues{AspectRatio: "9:16"}))
			assert.Error(t, ValidateVideoStudioParameters("default", tt.name, "video", VideoStudioParameterValues{AspectRatio: "720p"}))
		}
	}
}
