package sora

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestHappywanMultipartReferenceForwarding(t *testing.T) {
	oldDB := model.DB
	beforePrices := ratio_setting.ModelPrice2JSONString()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	conn, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		model.DB = oldDB
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(beforePrices))
		require.NoError(t, conn.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.Model{}))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"happywan":7,"happywan-720p":7}`))
	require.NoError(t, db.Create(&model.Model{
		ModelName: "happywan", Status: 1, Tags: "video,zenveo",
		Parameters: `{"provider":"zenveo","video":{"currency":"USD","billing_unit":"request","durations":[45],"resolutions":["720p"],"require_duration":true},"zenveo_tariff":{"unit":"request","generation":{"720p":"5.2"},"reference":{"720p":"0.2"}}}`,
	}).Error)
	for _, tc := range []struct {
		name, field, want string
		count             int
		zenveo            bool
	}{
		{"four studio images", "input_reference", "images", 4, true},
		{"single image", "input_reference", "images", 1, true},
		{"array alias", "images[]", "images", 2, true},
		{"native images", "images", "images", 2, true},
		{"other provider unchanged", "input_reference", "input_reference", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var input bytes.Buffer
			writer := multipart.NewWriter(&input)
			require.NoError(t, writer.WriteField("model", "happywan"))
			require.NoError(t, writer.WriteField("prompt", "fixture prompt"))
			require.NoError(t, writer.WriteField("seconds", "45"))
			require.NoError(t, writer.WriteField("resolution", "720p"))
			require.NoError(t, writer.WriteField("mode", "reference"))
			for i := 0; i < tc.count; i++ {
				part, err := writer.CreateFormFile(tc.field, fmt.Sprintf("ref-%d.png", i))
				require.NoError(t, err)
				_, err = fmt.Fprintf(part, "fixture-image-%d", i)
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", &input)
			ctx.Request.Header.Set("Content-Type", writer.FormDataContentType())
			t.Cleanup(func() { common.CleanupBodyStorage(ctx) })
			info := &relaycommon.RelayInfo{
				ChannelMeta:     &relaycommon.ChannelMeta{ChannelId: 90, ChannelBaseUrl: "https://zenveo.vip", UpstreamModelName: "happywan"},
				OriginModelName: "happywan", TaskRelayInfo: &relaycommon.TaskRelayInfo{},
			}
			adaptor := &TaskAdaptor{baseURL: "https://zenveo.vip"}
			if tc.zenveo {
				require.Nil(t, adaptor.ValidateRequestAndSetAction(ctx, info))
			}
			body, err := adaptor.BuildRequestBody(ctx, info)
			require.NoError(t, err)
			_, params, err := mime.ParseMediaType(ctx.Request.Header.Get("Content-Type"))
			require.NoError(t, err)
			form, err := multipart.NewReader(body, params["boundary"]).ReadForm(1 << 20)
			require.NoError(t, err)
			defer form.RemoveAll()
			require.Len(t, form.File[tc.want], tc.count)
			assert.Len(t, form.File, 1)
			for i, header := range form.File[tc.want] {
				assert.Equal(t, fmt.Sprintf("ref-%d.png", i), header.Filename)
				file, err := header.Open()
				require.NoError(t, err)
				data, err := io.ReadAll(file)
				require.NoError(t, err)
				require.NoError(t, file.Close())
				assert.Equal(t, fmt.Sprintf("fixture-image-%d", i), string(data))
			}
			assert.Equal(t, []string{"happywan"}, form.Value["model"])
			assert.Equal(t, []string{"fixture prompt"}, form.Value["prompt"])
			if tc.zenveo {
				assert.Equal(t, []string{"45"}, form.Value["seconds"])
				assert.Equal(t, []string{"720p"}, form.Value["resolution"])
				assert.NotContains(t, form.Value, "mode")
			}
		})
	}
}
