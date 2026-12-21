package setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFastModeAllowedGroups(t *testing.T) {
	original := FastModeAllowedGroups2JSONString()
	t.Cleanup(func() { require.NoError(t, UpdateFastModeAllowedGroupsByJSONString(original)) })
	require.NoError(t, UpdateFastModeAllowedGroupsByJSONString(`[]`))
	assert.False(t, IsFastModeAllowedForGroup("default"), "empty selection disables Fast for every group")
	require.NoError(t, UpdateFastModeAllowedGroupsByJSONString(`["gpt-paid","gpt-pro"]`))
	assert.True(t, IsFastModeAllowedForGroup("gpt-paid"))
	assert.True(t, IsFastModeAllowedForGroup("gpt-pro"))
	for _, group := range []string{"", "auto", "default", "gpt", "gpt-paid-other", "GPT-paid"} {
		assert.False(t, IsFastModeAllowedForGroup(group), group)
	}
	for _, invalid := range []string{`null`, `{}`, `"gpt-paid"`, `[1]`, `[""]`, `[" "]`, `["auto"]`} {
		assert.Error(t, UpdateFastModeAllowedGroupsByJSONString(invalid), invalid)
		assert.JSONEq(t, `["gpt-paid","gpt-pro"]`, FastModeAllowedGroups2JSONString(), "invalid updates preserve the live policy")
	}
	require.NoError(t, UpdateFastModeAllowedGroupsByJSONString(`[]`))
	assert.False(t, IsFastModeAllowedForGroup("gpt-paid"), "revocation takes effect without restarting")
}

func TestFastModeOfficialRates(t *testing.T) {
	rates := FastModeModelRates()
	for model, want := range map[string]float64{
		"gpt-6.3-astra": 2, "gpt-6.2-astra": 2, "gpt-6.2-sol": 2,
		"gpt-6.1-sol": 2, "gpt-6.1-terra": 2,
		"gpt-6-astra": 2, "gpt-6-sol": 2, "gpt-6-luna": 2, "gpt-6": 2,
		"gpt-5.6-sol": 2, "gpt-5.6-terra": 2, "gpt-5.6-luna": 2,
		"gpt-5.5": 2.5, "gpt-5.4": 2, "gpt-5.4-mini": 2, "gpt-5.2": 2, "gpt-5.1": 2,
		"gpt-4.1": 1.75, "gpt-4.1-mini": 1.75, "gpt-4o": 1.7, "gpt-4o-mini": 5.0 / 3,
	} {
		assert.True(t, IsFastModeModel(model), model)
		assert.Equal(t, want, rates[model], model)
		assert.Equal(t, want, FastModeModelRatio(model), model)
	}
	rates["gpt-5.5"] = 9
	assert.Equal(t, 2.5, FastModeModelRatio("gpt-5.5"), "callers cannot modify the live rate")
	assert.True(t, IsFastModeModel("gpt-5.5-2026-12-01"))
	assert.Equal(t, 2.5, FastModeModelRatio("gpt-5.5-2026-12-01"))
	for _, model := range []string{
		"", "gpt-image-2", "gpt-6.9-sol", "gpt-5.4-codex", "o3", "o4-mini",
		"gpt-6.1-sol-2026-02-30", "gpt-6.1-sol-2026-12-01-extra", "gpt-6.9-sol-2026-12-01",
	} {
		assert.False(t, IsFastModeModel(model), model)
		assert.Equal(t, 1.0, FastModeModelRatio(model), model)
	}
}
