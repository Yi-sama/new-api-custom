package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFastModeOptionPersistsReloadsAndRejectsInvalidChanges(t *testing.T) {
	db := useFrontendOptionMigrationDB(t)
	previousOptions := common.OptionMap
	previousGroups := setting.FastModeAllowedGroups2JSONString()
	common.OptionMap = map[string]string{"unrelated": "unchanged"}
	t.Cleanup(func() {
		common.OptionMap = previousOptions
		require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(previousGroups))
	})
	const key = setting.FastModeAllowedGroupsOptionKey
	const ratioKey = "FastModeModelRatios"
	const oldRatios = `{"gpt-6.1-sol":1.75,"gpt-6.2-sol":2.5}`
	require.NoError(t, UpdateOption(key, `["gpt-paid"]`))
	require.ErrorContains(t, UpdateOption(ratioKey, oldRatios), ratioKey)
	require.ErrorContains(t, UpdateOptionsBulk(map[string]string{key: `[]`, ratioKey: `{}`}), ratioKey)
	requireOptionMissing(t, db, ratioKey)
	assert.Equal(t, `["gpt-paid"]`, requireOptionValue(t, db, key))
	assert.True(t, setting.IsFastModeAllowedForGroup("gpt-paid"))

	// An existing row must neither override official rates nor reach the options API.
	require.NoError(t, db.Create(&Option{Key: ratioKey, Value: oldRatios}).Error)
	require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(`[]`))
	require.NoError(t, LoadOptionsFromDatabase())
	assert.NotContains(t, common.OptionMap, ratioKey)
	assert.Equal(t, 2.0, setting.FastModeModelRatio("gpt-6.1-sol"))
	assert.Equal(t, 2.0, setting.FastModeModelRatio("gpt-6.2-sol"))
	assert.True(t, setting.IsFastModeAllowedForGroup("gpt-paid"))
	assert.Equal(t, "unchanged", common.OptionMap["unrelated"])
	for _, invalid := range []string{`null`, `{}`, `[1]`, `["auto"]`} {
		require.Error(t, UpdateOption(key, invalid))
		assert.Equal(t, `["gpt-paid"]`, requireOptionValue(t, db, key))
		assert.True(t, setting.IsFastModeAllowedForGroup("gpt-paid"))
	}
	require.NoError(t, db.Migrator().DropTable(&Option{}))
	require.Error(t, UpdateOption(key, `[]`))
	assert.True(t, setting.IsFastModeAllowedForGroup("gpt-paid"), "failed persistence must not change the policy")
	assert.Equal(t, `["gpt-paid"]`, common.OptionMap[key])
}
