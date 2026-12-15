package sora

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGenericVideoBillingUsesCatalogUnit(t *testing.T) {
	oldDB, oldPrices := model.DB, ratio_setting.ModelPrice2JSONString()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	model.DB = db
	model.InvalidatePricingCache()
	t.Cleanup(func() {
		model.DB = oldDB
		model.InvalidatePricingCache()
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrices))
		require.NoError(t, conn.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.Model{}, &model.Channel{}, &model.Ability{}, &model.Vendor{}))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"magi-2":3.5,"fixture-per-second":0.35}`))
	require.NoError(t, db.Create(&model.Channel{Id: 90, Type: constant.ChannelTypeOpenAI, Name: "fixture"}).Error)

	for _, tc := range []struct {
		name, unit, currency string
	}{
		{"magi-2", "request", "USD"},
		{"fixture-per-second", "second", "CNY"},
	} {
		params := fmt.Sprintf(`{"video":{"currency":%q,"billing_unit":%q,"durations":[5,30],"resolutions":["1080p"]}}`, tc.currency, tc.unit)
		require.NoError(t, db.Create(&model.Model{ModelName: tc.name, Status: 1, Parameters: params}).Error)
		require.NoError(t, db.Create(&model.Ability{Model: tc.name, Group: "default", ChannelId: 90, Enabled: true}).Error)
	}

	prices := model.GetPricing()
	require.Len(t, prices, 2)
	for _, price := range prices {
		require.NotNil(t, price.VideoPricing, price.ModelName)
		for _, seconds := range []int{5, 30} {
			t.Run(fmt.Sprintf("%s/%ds", price.ModelName, seconds), func(t *testing.T) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				body := fmt.Sprintf(`{"model":%q,"prompt":"fixture","seconds":"%d","resolution":"1080p"}`, price.ModelName, seconds)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(body))
				c.Request.Header.Set("Content-Type", "application/json")
				defer common.CleanupBodyStorage(c)
				info := &relaycommon.RelayInfo{
					OriginModelName: price.ModelName, UsingGroup: "default",
					ChannelMeta:   &relaycommon.ChannelMeta{ChannelId: 90, ChannelBaseUrl: "http://127.0.0.1"},
					TaskRelayInfo: &relaycommon.TaskRelayInfo{},
				}
				adaptor := &TaskAdaptor{}
				adaptor.Init(info)
				require.Nil(t, adaptor.ValidateRequestAndSetAction(c, info))
				info.PriceData, err = helper.ModelPriceHelperPerCall(c, info)
				require.NoError(t, err)
				for name, ratio := range adaptor.EstimateBilling(c, info) {
					info.PriceData.AddOtherRatio(name, ratio)
				}
				expected := price.VideoPricing.Prices[0].PricePerRequest
				if price.VideoPricing.Unit == "second" {
					expected = price.VideoPricing.Prices[0].PricePerSecond * float64(seconds)
				} else {
					require.Equal(t, 3.5, expected)
					require.Empty(t, info.PriceData.OtherRatios())
				}
				require.InDelta(t, expected*common.QuotaPerUnit, info.PriceData.ApplyOtherRatiosToFloat(float64(info.PriceData.Quota)), 1)
			})
		}
	}
}
