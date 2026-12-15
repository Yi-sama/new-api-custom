package sora

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJituMigrationRetainsVideoAdaptor(t *testing.T) {
	for _, host := range []string{
		"gway.dev", "www.gway.dev", "chuangwujie.com", "www.chuangwujie.com",
		"6606.ai", "www.6606.ai", "api.6606.ai", "cf.6606.ai",
	} {
		adaptor := &TaskAdaptor{baseURL: "https://" + host}
		assert.True(t, adaptor.isGway(), host)
	}
	for _, host := range []string{"cf.6606.ai.evil.example", "other.example"} {
		adaptor := &TaskAdaptor{baseURL: "https://" + host}
		assert.False(t, adaptor.isGway(), host)
	}
}

func TestJituMigrationKeepsCurrentBillingUnits(t *testing.T) {
	previous := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(previous)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"demo":0.3,"demo-720p":0.45}`))
	for _, test := range []struct {
		unit     string
		price    float64
		quantity int
	}{
		{"second", 0.46, 10},
		{"request", 0.5, 1},
	} {
		profile := gwayVideoProfile{
			Currency: "CNY", BillingUnit: test.unit,
			Durations: []int{10}, Resolutions: []string{"720p"},
		}
		billing, err := normalizeGwayVideo(map[string]any{
			"model": "demo", "prompt": "test", "seconds": 10, "resolution": "720p",
		}, profile)
		require.NoError(t, err)
		assert.Equal(t, test.price, billing.UnitPrice)
		assert.Equal(t, test.quantity, billing.Quantity)
		assert.Equal(t, 10, billing.Fields["duration"])
	}
}
