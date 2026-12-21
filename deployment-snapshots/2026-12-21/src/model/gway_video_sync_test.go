package model

import (
	"errors"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGwayVideoSyncRechecksRoutesAndKeepsPrices(t *testing.T) {
	previous := gwayPriceSyncOn.Swap(true)
	rates := &GwayVideoRates{}
	oldCatalog := gwayCurrentCatalog.Swap(&gwayVideoCatalog{models: map[string]*GwayVideoRates{"video": rates}})
	t.Cleanup(func() {
		gwayCurrentCatalog.Store(oldCatalog)
		gwayPriceSyncOn.Store(previous)
	})

	base := "https://cf.6606.ai"
	primary := Channel{Id: GwayVideoChannelID, Type: constant.ChannelTypeOpenAI, BaseURL: &base, Status: common.ChannelStatusManuallyDisabled, Models: "video"}
	owner := primary
	owner.Id = GwayOwnerVideoChannelID
	channels := map[int]*Channel{primary.Id: &primary, owner.Id: &owner}
	getChannel := func(id int, selectAll bool) (*Channel, error) {
		require.False(t, selectAll)
		if channel := channels[id]; channel != nil {
			return channel, nil
		}
		return nil, gorm.ErrRecordNotFound
	}
	calls := 0
	refresh := func() error {
		calls++
		return nil
	}

	require.NoError(t, syncGwayVideoPrices(getChannel, refresh))
	assert.Zero(t, calls)
	assert.Same(t, rates, GwayVideoRatesFor("video"))

	owner.Status = common.ChannelStatusEnabled
	owner.Models = " ,\t,, "
	require.NoError(t, syncGwayVideoPrices(getChannel, refresh))
	assert.Zero(t, calls)

	delete(channels, primary.Id)
	owner.Models = " ,new-video"
	require.NoError(t, syncGwayVideoPrices(getChannel, refresh))
	assert.Equal(t, 1, calls)

	primary.Status = common.ChannelStatusEnabled
	channels[primary.Id] = &primary
	require.NoError(t, syncGwayVideoPrices(getChannel, refresh))
	assert.Equal(t, 2, calls)

	owner.Status = common.ChannelStatusAutoDisabled
	other := "https://unrelated.example"
	primary.BaseURL = &other
	require.NoError(t, syncGwayVideoPrices(getChannel, refresh))
	assert.Equal(t, 2, calls)
	assert.Same(t, rates, GwayVideoRatesFor("video"))
}

func TestGwayVideoSyncReportsErrors(t *testing.T) {
	previous := gwayPriceSyncOn.Swap(true)
	t.Cleanup(func() { gwayPriceSyncOn.Store(previous) })

	readErr := errors.New("channel configuration unavailable")
	refreshErr := errors.New("upstream HTTP 401")
	calls := 0
	refresh := func() error {
		calls++
		return refreshErr
	}
	err := syncGwayVideoPrices(func(id int, _ bool) (*Channel, error) {
		if id == GwayVideoChannelID {
			return nil, gorm.ErrRecordNotFound
		}
		return nil, readErr
	}, refresh)
	require.ErrorIs(t, err, readErr)
	assert.ErrorContains(t, err, "91")
	assert.Zero(t, calls)

	base := "https://cf.6606.ai"
	err = syncGwayVideoPrices(func(id int, _ bool) (*Channel, error) {
		return &Channel{Id: id, Type: constant.ChannelTypeOpenAI, BaseURL: &base, Status: common.ChannelStatusEnabled, Models: "video"}, nil
	}, refresh)
	require.ErrorIs(t, err, refreshErr)
	assert.Equal(t, 1, calls)
}
