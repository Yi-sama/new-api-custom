// Package pool defines daily shared token limits and free routing policy.
package pool

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"
)

const MaxDailyLimit int64 = 1_000_000_000_000

type Config struct {
	Enabled       bool
	FreeUsage     bool
	Title         string
	DailyLimit    int64
	ResetTimezone string
	Groups        []string
	ChannelIDs    []int
	PublicVisible bool
}

func DefaultConfig() Config {
	return Config{
		Title: "Daily shared token pool", DailyLimit: 10_000_000,
		ResetTimezone: "Asia/Shanghai", Groups: []string{},
		ChannelIDs: []int{}, PublicVisible: true,
	}
}

func (config Config) Validate() error {
	if config.DailyLimit < 1 || config.DailyLimit > MaxDailyLimit {
		return fmt.Errorf("daily_limit must be between 1 and %d", MaxDailyLimit)
	}
	if strings.TrimSpace(config.Title) == "" || len(config.Title) > 160 {
		return errors.New("title must contain 1 to 160 bytes")
	}
	if len(config.ResetTimezone) > 80 {
		return errors.New("invalid reset timezone")
	}
	if _, err := time.LoadLocation(config.ResetTimezone); err != nil || config.ResetTimezone == "" || config.ResetTimezone == "Local" {
		return errors.New("reset_timezone must be an explicit IANA timezone")
	}
	if len(config.Groups) > 256 || len(config.ChannelIDs) > 1024 {
		return errors.New("too many groups or channels")
	}
	if config.FreeUsage && (len(config.Groups) == 0 || len(config.ChannelIDs) == 0) {
		return errors.New("free shared usage requires explicit groups and channel_ids")
	}
	for _, group := range config.Groups {
		if strings.TrimSpace(group) == "" || len(group) > 128 || group == "auto" {
			return errors.New("groups must contain concrete routing group names")
		}
	}
	for _, id := range config.ChannelIDs {
		if id < 1 || id > 2147483647 {
			return errors.New("channel_ids must contain positive channel IDs")
		}
	}
	return nil
}

func (config Config) Matches(group string, channelID int) bool {
	return config.Enabled &&
		(len(config.Groups) == 0 || slices.Contains(config.Groups, group)) &&
		(len(config.ChannelIDs) == 0 || slices.Contains(config.ChannelIDs, channelID))
}

func (config Config) Window(now time.Time) (string, time.Time, error) {
	location, err := time.LoadLocation(config.ResetTimezone)
	if err != nil {
		return "", time.Time{}, err
	}
	local := now.In(location)
	next := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, location)
	return local.Format("2006-01-02") + "@" + config.ResetTimezone, next, nil
}

func (config Config) Remaining(used, reserved int64) int64 {
	return max(int64(0), config.DailyLimit-used-reserved)
}
