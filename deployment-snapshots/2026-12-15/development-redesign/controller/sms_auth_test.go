package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSMSPasswordLoginUsesBoundAccount(t *testing.T) {
	setupAuthFlowControllerTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.SMSIdentity{}))
	t.Setenv("SMS_AUTH_ENABLED", "true")
	hash, err := common.Password2Hash("test-password")
	require.NoError(t, err)
	legacy := model.User{Username: "legacy", Password: hash, AffCode: "old1"}
	mobile := model.User{Username: "sms_test", Password: hash, AffCode: "new1"}
	require.NoError(t, model.DB.Create(&legacy).Error)
	require.NoError(t, model.DB.Create(&mobile).Error)
	require.NoError(t, model.DB.Create(&model.SMSIdentity{UserID: mobile.Id, PhoneHash: smsIdentityHash("13800000000")}).Error)
	for _, tc := range []struct {
		name string
		id   int
	}{{"legacy", legacy.Id}, {"13800000000", mobile.Id}, {"+8613800000000", mobile.Id}} {
		user := model.User{Username: tc.name, Password: "test-password"}
		require.NoError(t, validatePasswordLogin(&user))
		assert.Equal(t, tc.id, user.Id)
		user = model.User{Username: tc.name, Password: "wrong-password"}
		assert.ErrorIs(t, validatePasswordLogin(&user), model.ErrInvalidCredentials)
	}
}

func TestSMSRegistrationOnly(t *testing.T) {
	t.Setenv("SMS_AUTH_ENABLED", "true")
	for _, tc := range []struct {
		handler       gin.HandlerFunc
		body, message string
	}{
		{SendSMSAuthentication, `{"mode":"login","phone":"13800000000"}`, "Invalid phone authentication request"},
		{SendSMSAuthentication, `{"mode":"bind","phone":"13800000000"}`, "Invalid phone authentication request"},
		{VerifySMSAuthentication, `{"mode":"register","phone":"13800000000","code":"123456"}`, "Password must contain 8 to 20 characters"},
	} {
		previous := common.RegisterEnabled
		common.RegisterEnabled = true
		t.Cleanup(func() { common.RegisterEnabled = previous })
		res := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(res)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/sms", strings.NewReader(tc.body))
		tc.handler(ctx)
		assert.Equal(t, http.StatusBadRequest, res.Code)
		assert.Contains(t, res.Body.String(), tc.message)
	}
}

func TestSMSModeDisablesLegacyEmailRoutes(t *testing.T) {
	r := gin.New()
	r.GET("/email", RequireLegacyEmailAuth, func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	for _, tc := range []struct {
		enabled string
		code    int
	}{{"false", http.StatusNoContent}, {"true", http.StatusForbidden}} {
		t.Setenv("SMS_AUTH_ENABLED", tc.enabled)
		res := httptest.NewRecorder()
		r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/email", nil))
		assert.Equal(t, tc.code, res.Code)
	}
}

func TestSMSResetRemainsAvailableWhenSignupsAreClosed(t *testing.T) {
	previous := common.RegisterEnabled
	common.RegisterEnabled = false
	t.Cleanup(func() { common.RegisterEnabled = previous })
	assert.True(t, (&smsAuthRequest{Mode: "reset", Phone: "13800000000"}).valid())
	assert.False(t, (&smsAuthRequest{Mode: "register", Phone: "13800000000"}).valid())
}

func TestSMSResetConsumesOnlyResetProofAndChangesBoundPassword(t *testing.T) {
	setupAuthFlowControllerTest(t)
	cache := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: cache.Addr()})
	previousCache, previousEnabled := common.RDB, common.RedisEnabled
	common.RDB, common.RedisEnabled = client, true
	t.Cleanup(func() {
		common.RDB, common.RedisEnabled = previousCache, previousEnabled
		_ = client.Close()
	})
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.SMSIdentity{}))
	t.Setenv("SMS_AUTH_ENABLED", "true")
	oldHash, err := common.Password2Hash("old-password")
	require.NoError(t, err)
	user := model.User{Username: "sms_reset", Password: oldHash, AffCode: "rst1", Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(&user).Error)
	phone := "13800000000"
	phoneHash := smsIdentityHash(phone)
	require.NoError(t, model.DB.Create(&model.SMSIdentity{UserID: user.Id, PhoneHash: phoneHash}).Error)
	register, _, err := model.CreateAuthFlow(model.AuthFlowCreate{Purpose: smsChallengePurpose, Intent: "register", ExpiresAt: time.Now().Add(time.Minute)})
	require.NoError(t, err)
	reset, _, err := model.CreateAuthFlow(model.AuthFlowCreate{Purpose: smsChallengePurpose, Intent: "reset", ExpiresAt: time.Now().Add(time.Minute)})
	require.NoError(t, err)
	match := model.AuthFlowMatch{Purpose: smsChallengePurpose, Intent: "reset"}
	_, err = model.ResetSMSPassword(register, match, phoneHash, "new-password")
	require.Error(t, err)
	_, err = model.ResetSMSPassword(reset, match, phoneHash, "new-password")
	require.NoError(t, err)
	_, err = model.ResetSMSPassword(reset, match, phoneHash, "another-password")
	require.ErrorIs(t, err, model.ErrAuthFlowConsumed)
	assert.ErrorIs(t, validatePasswordLogin(&model.User{Username: phone, Password: "old-password"}), model.ErrInvalidCredentials)
	primary := model.User{Username: phone, Password: "new-password"}
	require.NoError(t, validatePasswordLogin(&primary))
	assert.Equal(t, user.Id, primary.Id)
	assert.Greater(t, primary.AuthVersion, user.AuthVersion)
}
