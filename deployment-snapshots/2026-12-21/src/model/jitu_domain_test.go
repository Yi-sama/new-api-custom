package model

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJituMigrationPreservesPriceRoutes(t *testing.T) {
	previous := gwayPriceSyncOn.Swap(true)
	t.Cleanup(func() { gwayPriceSyncOn.Store(previous) })
	for _, id := range []int{59, 91} {
		for _, host := range []string{
			"gway.dev", "www.gway.dev", "chuangwujie.com", "www.chuangwujie.com",
			"6606.ai", "www.6606.ai", "api.6606.ai", "cf.6606.ai",
		} {
			assert.True(t, IsGwayVideoPriceRoute(id, constant.ChannelTypeOpenAI, "https://"+host), host)
		}
	}
	for _, endpoint := range []string{
		"http://cf.6606.ai", "https://cf.6606.ai.evil.example",
		"https://user@cf.6606.ai", "https://unrelated.example",
	} {
		assert.False(t, IsGwayVideoPriceRoute(59, constant.ChannelTypeOpenAI, endpoint), endpoint)
	}
	assert.False(t, IsGwayVideoPriceRoute(88, constant.ChannelTypeOpenAI, "https://cf.6606.ai"))
	assert.False(t, IsGwayVideoPriceRoute(59, constant.ChannelTypeAnthropic, "https://cf.6606.ai"))
	gwayPriceSyncOn.Store(false)
	assert.False(t, IsGwayVideoPriceRoute(59, constant.ChannelTypeOpenAI, "https://cf.6606.ai"))
}

func TestJituMigrationPricingCredentialScope(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gway-pricing-auth.json"),
		[]byte(`{"token":"not-a-real-key","user_id":283}`), 0600))
	for _, endpoint := range []string{
		"https://cf.6606.ai/api/pricing", "https://chuangwujie.com/api/pricing",
		"https://cf.6606.ai/other", "https://cf.6606.ai.evil.example/api/pricing",
	} {
		req, err := http.NewRequest(http.MethodGet, endpoint, nil)
		require.NoError(t, err)
		require.NoError(t, applyGwayPricingAuth(req, filepath.Join(dir, "prices.json")))
		if endpoint == "https://cf.6606.ai/api/pricing" {
			assert.Equal(t, "Bearer not-a-real-key", req.Header.Get("Authorization"))
			assert.Equal(t, "283", req.Header.Get("New-Api-User"))
		} else {
			assert.Empty(t, req.Header.Get("Authorization"), endpoint)
		}
	}
}
