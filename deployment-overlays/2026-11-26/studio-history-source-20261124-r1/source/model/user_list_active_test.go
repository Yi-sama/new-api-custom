package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserListDefaultsToActiveAccounts(t *testing.T) {
	truncateTables(t)
	insertUsersForPaginationTest(t, 8)
	require.NoError(t, DB.Model(&User{}).Where("id IN ?", []int{2, 5, 6}).Update("status", common.UserStatusDisabled).Error)
	require.NoError(t, DB.Delete(&User{}, []int{3, 6}).Error)
	require.NoError(t, DB.Model(&User{}).Where("id IN ?", []int{5, 7, 8}).Update("group", "vip").Error)
	require.NoError(t, DB.Model(&User{}).Where("id IN ?", []int{5, 8}).Update("role", common.RoleAdminUser).Error)

	order := NewUserSortOptions("id", "asc")
	for page, want := range [][]int{{1, 4}, {7, 8}, {}} {
		users, total, err := GetAllUsers(&common.PageInfo{Page: page + 1, PageSize: 2}, order)
		require.NoError(t, err)
		assert.Equal(t, int64(4), total)
		assert.Equal(t, want, collectUserIDs(users))
		for _, user := range users {
			assert.Empty(t, user.Password)
			assert.Nil(t, user.AccessToken)
		}
	}
	users, total, err := GetAllUsers(&common.PageInfo{Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, int64(4), total)
	assert.Equal(t, []int{8, 7, 4, 1}, collectUserIDs(users))

	enabled, disabled, deleted, admin := common.UserStatusEnabled, common.UserStatusDisabled, -1, common.RoleAdminUser
	tests := []struct {
		name    string
		keyword string
		group   string
		role    *int
		status  *int
		offset  int
		total   int64
		ids     []int
	}{
		{name: "default first page", total: 4, ids: []int{1, 4}},
		{name: "default second page", keyword: "user", offset: 2, total: 4, ids: []int{7, 8}},
		{name: "default empty page", offset: 4, total: 4, ids: []int{}},
		{name: "disabled numeric id", keyword: "2", ids: []int{}},
		{name: "deleted numeric id", keyword: "3", ids: []int{}},
		{name: "enabled numeric id", keyword: "4", total: 1, ids: []int{4}},
		{name: "disabled email", keyword: "user02@example.com", ids: []int{}},
		{name: "deleted display name", keyword: "User 03", ids: []int{}},
		{name: "group", group: "vip", total: 2, ids: []int{7, 8}},
		{name: "role", role: &admin, total: 1, ids: []int{8}},
		{name: "group and role", group: "vip", role: &admin, total: 1, ids: []int{8}},
		{name: "explicit enabled", status: &enabled, total: 4, ids: []int{1, 4}},
		{name: "explicit disabled", status: &disabled, total: 2, ids: []int{2, 5}},
		{name: "explicit deleted", status: &deleted, total: 2, ids: []int{3, 6}},
		{name: "explicit disabled keyword", status: &disabled, keyword: "02", total: 1, ids: []int{2}},
		{name: "explicit deleted keyword", status: &deleted, keyword: "User 06", total: 1, ids: []int{6}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			users, total, err := SearchUsers(test.keyword, test.group, test.role, test.status, test.offset, 2, order)
			require.NoError(t, err)
			assert.Equal(t, test.total, total)
			assert.Equal(t, test.ids, collectUserIDs(users))
			for _, user := range users {
				assert.Empty(t, user.Password)
				assert.Nil(t, user.AccessToken)
			}
		})
	}

	var all, disabledCount, deletedCount int64
	require.NoError(t, DB.Unscoped().Model(&User{}).Count(&all).Error)
	require.NoError(t, DB.Unscoped().Model(&User{}).Where("status = ?", disabled).Count(&disabledCount).Error)
	require.NoError(t, DB.Unscoped().Model(&User{}).Where("deleted_at IS NOT NULL").Count(&deletedCount).Error)
	assert.Equal(t, int64(8), all)
	assert.Equal(t, int64(3), disabledCount)
	assert.Equal(t, int64(2), deletedCount)
}
