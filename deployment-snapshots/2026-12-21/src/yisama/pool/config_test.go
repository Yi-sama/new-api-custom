package pool

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultConfigAndValidationBounds(t *testing.T) {
	config := DefaultConfig()
	require.NoError(t, config.Validate())
	assert.Equal(t, Config{
		Title: "Daily shared token pool", DailyLimit: 10_000_000, PublicVisible: true,
		ResetTimezone: "Asia/Shanghai", Groups: []string{}, ChannelIDs: []int{},
	}, config)

	config.FreeUsage = true
	config.Groups = []string{strings.Repeat("g", 128)}
	config.ChannelIDs = []int{1, 2147483647}
	config.Title = strings.Repeat("\u00e9", 80)
	config.DailyLimit = 1_000_000_000_000
	require.NoError(t, config.Validate())
	for _, test := range []struct {
		name   string
		change func(*Config)
		want   string
	}{
		{"zero limit", func(c *Config) { c.DailyLimit = 0 }, "daily_limit must be between 1 and 1000000000000"},
		{"excess limit", func(c *Config) { c.DailyLimit++ }, "daily_limit must be between 1 and 1000000000000"},
		{"blank title", func(c *Config) { c.Title = " \t" }, "title must contain 1 to 160 bytes"},
		{"title bytes", func(c *Config) { c.Title += "x" }, "title must contain 1 to 160 bytes"},
		{"long zone", func(c *Config) { c.ResetTimezone = strings.Repeat("z", 81) }, "invalid reset timezone"},
		{"implicit zone", func(c *Config) { c.ResetTimezone = "" }, "reset_timezone must be an explicit IANA timezone"},
		{"local zone", func(c *Config) { c.ResetTimezone = "Local" }, "reset_timezone must be an explicit IANA timezone"},
		{"many groups", func(c *Config) { c.Groups = make([]string, 257) }, "too many groups or channels"},
		{"many channels", func(c *Config) { c.ChannelIDs = make([]int, 1025) }, "too many groups or channels"},
		{"no free groups", func(c *Config) { c.Groups = nil }, "free shared usage requires explicit groups and channel_ids"},
		{"no free channels", func(c *Config) { c.ChannelIDs = nil }, "free shared usage requires explicit groups and channel_ids"},
		{"auto group", func(c *Config) { c.Groups = []string{"auto"} }, "groups must contain concrete routing group names"},
		{"long group", func(c *Config) { c.Groups = []string{c.Groups[0] + "x"} }, "groups must contain concrete routing group names"},
		{"zero channel", func(c *Config) { c.ChannelIDs = []int{0} }, "channel_ids must contain positive channel IDs"},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalid := config
			test.change(&invalid)
			assert.EqualError(t, invalid.Validate(), test.want)
		})
	}
}

func TestScopeMatchesBothFiltersAndCountsReservations(t *testing.T) {
	config := Config{Enabled: true, DailyLimit: 100}
	assert.True(t, config.Matches("shared", 7))
	config.Groups = []string{"shared"}
	assert.True(t, config.Matches("shared", 8))
	config.ChannelIDs = []int{7}
	assert.True(t, config.Matches("shared", 7))
	assert.False(t, config.Matches("paid", 7))
	assert.False(t, config.Matches("shared", 8))
	config.Enabled = false
	assert.False(t, config.Matches("shared", 7))

	assert.EqualValues(t, 10, config.Remaining(60, 30))
	assert.Zero(t, config.Remaining(60, 40))
	assert.Zero(t, config.Remaining(110, 0))
}

func TestWindowUsesLocalCalendarMidnight(t *testing.T) {
	for _, test := range []struct {
		zone, start, day, reset string
	}{
		{"Asia/Shanghai", "2026-12-31T15:59:59Z", "2026-12-31", "2027-01-01T00:00:00+08:00"},
		{"Asia/Shanghai", "2026-12-31T16:00:00Z", "2027-01-01", "2027-01-02T00:00:00+08:00"},
		{"America/New_York", "2026-03-08T05:00:00Z", "2026-03-08", "2026-03-09T00:00:00-04:00"},
		{"America/New_York", "2026-11-01T04:00:00Z", "2026-11-01", "2026-11-02T00:00:00-05:00"},
	} {
		t.Run(test.day, func(t *testing.T) {
			now, err := time.Parse(time.RFC3339, test.start)
			require.NoError(t, err)
			day, reset, err := (Config{ResetTimezone: test.zone}).Window(now)
			require.NoError(t, err)
			assert.Equal(t, test.day+"@"+test.zone, day)
			assert.Equal(t, test.reset, reset.Format(time.RFC3339))
		})
	}
	day, reset, err := (Config{ResetTimezone: "../invalid"}).Window(time.Time{})
	require.Error(t, err)
	assert.Empty(t, day)
	assert.Zero(t, reset)
}
