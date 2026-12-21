package helper

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenFastModePricesStandardExactlyOnce(t *testing.T) {
	originalGroups := setting.FastModeAllowedGroups2JSONString()
	t.Cleanup(func() { require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(originalGroups)) })
	require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(`["default"]`))
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(k, v string) error { saved[k] = v; return nil }))
	ratios, err := common.Marshal(ratio_setting.GetModelRatioCopy())
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(ratios)))
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gpt-6.2-sol":1,"claude-opus-5":1}`))

	for _, tiered := range []bool{false, true} {
		t.Run(map[bool]string{false: "ratio", true: "tiered"}[tiered], func(t *testing.T) {
			mode, expr := `{}`, `{}`
			if tiered {
				mode = `{"gpt-6.2-sol":"tiered_expr"}`
				expr = `{"gpt-6.2-sol":"param(\"service_tier\") == \"priority\" ? tier(\"fast\", p * 6) : tier(\"standard\", p * 2)"}`
			}
			require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
				"billing_setting.billing_mode": mode, "billing_setting.billing_expr": expr,
			}))
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6.2-sol","service_tier":"priority"}`))
			ctx.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
			common.SetContextKey(ctx, constant.ContextKeyOriginalModel, "gpt-6.2-sol")
			info := &relaycommon.RelayInfo{TokenFastMode: true, RelayMode: relayconstant.RelayModeResponses,
				OriginModelName: "gpt-6.2-sol", UserGroup: "default", UsingGroup: "default"}
			meta := &types.TokenCountMeta{MaxTokens: 1}
			initialPrice, err := ModelPriceHelper(ctx, info, 1000, meta)
			require.NoError(t, err)
			assert.Nil(t, info.ChannelMeta, "initial pricing must preserve the selected channel sentinel")
			assert.Equal(t, 1000, initialPrice.QuotaToPreConsume, "initial pricing reserves only standard input")
			info.TieredBillingSnapshot = nil
			info.BillingRequestInput = nil
			info.InitChannelMeta(ctx)
			require.NoError(t, ModelMappedHelper(ctx, info, nil))
			info.ConfigureFastMode()
			price, err := ModelPriceHelper(ctx, info, 1000, meta)
			require.NoError(t, err)
			require.True(t, info.FastMode)
			assert.Equal(t, 2.0, price.OtherRatios()["fast_mode"])
			assert.Equal(t, 2000, price.QuotaToPreConsume, "standard input 1000 x 2, without an output reservation")
			if tiered {
				require.NotNil(t, info.TieredBillingSnapshot)
				assert.Equal(t, "standard", info.TieredBillingSnapshot.EstimatedTier)
				assert.Zero(t, info.TieredBillingSnapshot.EstimatedCompletionTokens)
			}
			meta.MaxTokens = 10000
			priceAgain, err := ModelPriceHelper(ctx, info, 1000, meta)
			require.NoError(t, err)
			assert.Equal(t, price.QuotaToPreConsume, priceAgain.QuotaToPreConsume, "retry repricing must not stack or reserve the changed output limit")
		})
	}
}
