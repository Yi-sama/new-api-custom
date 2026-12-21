package common

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const RegistrationAbuseWindowSeconds int64 = 24 * 60 * 60

var ErrRegistrationIPLimit = errors.New("registration limit reached: at most 2 accounts per IP in 24 hours")

func CanonicalRegistrationIP(raw string) (string, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || ip.Zone() != "" {
		return "", errors.New("invalid client IP address")
	}
	return ip.Unmap().String(), nil
}

const registrationReserveScript = `
local now = tonumber(redis.call('TIME')[1])
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now - ARGV[2])
if redis.call('ZCARD', KEYS[1]) >= 2 then return 0 end
redis.call('ZADD', KEYS[1], now, ARGV[1])
redis.call('EXPIRE', KEYS[1], ARGV[2])
return 1
`

const registrationFinishScript = `
if ARGV[2] ~= '' then
  local now = tonumber(redis.call('TIME')[1])
  redis.call('ZADD', KEYS[1], now, 'user:' .. ARGV[2])
  redis.call('EXPIRE', KEYS[1], ARGV[3])
end
redis.call('ZREM', KEYS[1], ARGV[1])
return 1
`

type RegistrationIPReservation struct {
	key    string
	member string
}

func ReserveRegistrationIP(ctx context.Context, rawIP string) (*RegistrationIPReservation, error) {
	ip, err := CanonicalRegistrationIP(rawIP)
	if err != nil {
		return nil, err
	}
	if !RedisEnabled || RDB == nil {
		return nil, errors.New("registration protection is unavailable")
	}
	reservation := &RegistrationIPReservation{
		key:    "registration-abuse:v1:register:" + ip,
		member: "pending:" + uuid.NewString(),
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	allowed, err := RDB.Eval(ctx, registrationReserveScript, []string{reservation.key},
		reservation.member, RegistrationAbuseWindowSeconds).Int64()
	if err != nil {
		return nil, fmt.Errorf("reserve registration IP: %w", err)
	}
	if allowed != 1 {
		return nil, ErrRegistrationIPLimit
	}
	return reservation, nil
}

func (reservation *RegistrationIPReservation) Finish(userID int) {
	if reservation == nil {
		return
	}
	// A pending slot also survives a process crash, conservatively preventing
	// registration bursts between a DB commit and the Redis confirmation.
	member := ""
	if userID > 0 {
		member = strconv.Itoa(userID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := RDB.Eval(ctx, registrationFinishScript, []string{reservation.key},
		reservation.member, member, RegistrationAbuseWindowSeconds).Err(); err != nil {
		SysError(fmt.Sprintf("registration IP confirmation failed for user %d: %v", userID, err))
	}
}

func RegistrationAbuseWatchedIP(rawIP string) (string, bool) {
	ip, err := CanonicalRegistrationIP(rawIP)
	if err != nil {
		return "", false
	}
	return ip, ip == "2a0c:b641:614:1e5::1" || ip == "2.27.98.204"
}

func RegistrationAbuseProtectedUser(userID int) bool {
	switch userID {
	case 187, 190, 191, 206, 220, 227, 228, 239, 240, 241, 250, 253, 304:
		return true
	}
	return false
}

const callIPAccountsScript = `
local now = tonumber(redis.call('TIME')[1])
local cutoff = now - tonumber(ARGV[2])
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', cutoff)
redis.call('ZREMRANGEBYSCORE', KEYS[2], '-inf', cutoff)
local existing = redis.call('ZSCORE', KEYS[1], ARGV[1])
local denied = redis.call('ZSCORE', KEYS[2], ARGV[1])
redis.call('ZADD', KEYS[1], now, ARGV[1])
local count = redis.call('ZCARD', KEYS[1])
redis.call('EXPIRE', KEYS[1], ARGV[2])
if denied or (not existing and count > 3) then
  redis.call('ZADD', KEYS[2], now, ARGV[1])
  redis.call('EXPIRE', KEYS[2], ARGV[2])
  return 0
end
return 1
`

func TakeRegistrationAbuseCallIP(ctx context.Context, ip string, userID int) (bool, error) {
	if !RedisEnabled || RDB == nil {
		return false, errors.New("call IP protection is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	key := "registration-abuse:v1:calls:" + ip
	allowed, err := RDB.Eval(ctx, callIPAccountsScript,
		[]string{key, key + ":denied"}, userID, RegistrationAbuseWindowSeconds).Int64()
	return allowed == 1, err
}
