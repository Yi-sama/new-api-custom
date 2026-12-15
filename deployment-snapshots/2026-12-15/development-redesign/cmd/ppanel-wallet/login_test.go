package bridge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/ledger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func loginFixture(t *testing.T) (*httpFixture, *int) {
	t.Helper()
	f := newHTTPFixture(t)
	created := 0
	f.bridge.login = func(_ context.Context, tx *gorm.DB, _ int, existing int64) (int64, string, error) {
		if existing > 0 {
			return existing, "native-session", nil
		}
		created++
		id := int64(100 + created)
		err := tx.Create(&testWallet{UserID: id}).Error
		return id, "native-session", err
	}
	return f, &created
}

func loginGrant(t *testing.T, f *httpFixture, auth string) (map[string]any, *http.Cookie) {
	t.Helper()
	start := f.request(t, "POST", "https://vpn.example/wallet/api/login/start", auth, map[string]any{})
	require.Equal(t, 200, start.Code, start.Body.String())
	uri, err := url.Parse(responseData(t, start)["authorize_url"].(string))
	require.NoError(t, err)
	request := uri.Query().Get("request")
	var nonce *http.Cookie
	for _, cookie := range start.Result().Cookies() {
		if cookie.Name == loginNonceCookie {
			nonce = cookie
		}
	}
	require.NotNil(t, nonce)
	assert.True(t, nonce.HttpOnly)
	assert.True(t, nonce.Secure)
	assert.Empty(t, nonce.Domain)
	pending := f.request(t, "GET", "https://api.example/vpn-connect/request?request="+request, "", nil)
	require.Equal(t, 200, pending.Code)
	assert.Equal(t, "login", responseData(t, pending)["kind"])
	bad := f.request(t, "POST", "https://api.example/vpn-connect/authorize", "Bearer pat", map[string]any{"request": request})
	require.Equal(t, 401, bad.Code)
	consent := f.request(t, "POST", "https://api.example/vpn-connect/authorize", "Bearer browser", map[string]any{"request": request})
	require.Equal(t, 200, consent.Code, consent.Body.String())
	back, err := url.Parse(responseData(t, consent)["return_url"].(string))
	require.NoError(t, err)
	assert.Equal(t, "/wallet/login", back.Path)
	assert.NotContains(t, back.RawQuery, "native-session")
	return map[string]any{"request": request, "code": back.Query().Get("code")}, nonce
}

func TestLoginProvisioningOneUseAndRepeatIdentity(t *testing.T) {
	f, created := loginFixture(t)
	input, nonce := loginGrant(t, f, "")
	var stored loginRequest
	require.NoError(t, f.db.First(&stored, "request = ?", input["request"]).Error)
	assert.NotEqual(t, input["code"], stored.CodeHash)
	assert.NotEqual(t, nonce.Value, stored.NonceHash)
	wrong := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "", input,
		&http.Cookie{Name: loginNonceCookie, Value: strings.Repeat("x", 43)})
	assert.Equal(t, 403, wrong.Code)
	require.Equal(t, 0, *created)
	result := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "", input, nonce)
	require.Equal(t, 200, result.Code, result.Body.String())
	assert.Equal(t, float64(101), responseData(t, result)["ppanel_id"])
	assert.NotContains(t, result.Body.String(), "native-session")
	var session *http.Cookie
	for _, cookie := range result.Result().Cookies() {
		if cookie.Name == "Authorization" {
			session = cookie
		}
	}
	require.NotNil(t, session)
	assert.True(t, session.Secure)
	assert.False(t, session.HttpOnly) // Native PPanel SPA forwards this cookie.
	assert.Empty(t, session.Domain)
	state, err := f.coord.Status(101)
	require.NoError(t, err)
	assert.Equal(t, 42, state.NewAPIID)
	paused, err := f.bridge.paused(101)
	require.NoError(t, err)
	assert.False(t, paused)
	replay := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "", input, nonce)
	assert.Equal(t, 403, replay.Code)
	assert.Empty(t, replay.Result().Cookies())
	require.NoError(t, f.db.Model(&bridgeMode{}).Where("ppanel_id = ?", 101).Update("paused", true).Error)
	input, nonce = loginGrant(t, f, "")
	result = f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "", input, nonce)
	require.Equal(t, 200, result.Code)
	assert.Equal(t, float64(101), responseData(t, result)["ppanel_id"])
	assert.Equal(t, 1, *created)
	paused, err = f.bridge.paused(101)
	require.NoError(t, err)
	assert.False(t, paused, "a fresh authorized login restores automatic billing")
}

func TestLoginRequiresExplicitBindingForIndependentBrowserAccount(t *testing.T) {
	f, created := loginFixture(t)
	start := f.request(t, "POST", "https://vpn.example/wallet/api/login/start", "pp-one", map[string]any{})
	assert.Equal(t, 409, start.Code)
	cookieOnly := f.request(t, "POST", "https://vpn.example/wallet/api/login/start", "", map[string]any{},
		&http.Cookie{Name: "Authorization", Value: "pp-one"})
	assert.Equal(t, 409, cookieOnly.Code)
	invalid := f.request(t, "POST", "https://vpn.example/wallet/api/login/start", "", map[string]any{},
		&http.Cookie{Name: "Authorization", Value: "expired"})
	assert.Equal(t, 401, invalid.Code)
	input, nonce := loginGrant(t, f, "")
	switched := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "pp-one", input, nonce)
	assert.Equal(t, 409, switched.Code)
	assert.Empty(t, switched.Result().Cookies())
	assert.Equal(t, 0, *created)
}

func TestLoginRecoversCommittedProvisionAfterBindFailure(t *testing.T) {
	f, created := loginFixture(t)
	input, nonce := loginGrant(t, f, "")
	fail := true
	f.coord.SetWalletBoundary(func(*gorm.DB, int64) (func() error, error) {
		if fail {
			return nil, errors.New("native refresh unavailable")
		}
		return nil, nil
	})
	first := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "", input, nonce)
	require.Equal(t, 503, first.Code)
	assert.Empty(t, first.Result().Cookies())
	var mapping loginAccount
	require.NoError(t, f.db.First(&mapping, "new_api_id = ?", 42).Error)
	assert.Equal(t, int64(101), mapping.PPanelID)
	fail = false
	retry := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "", input, nonce)
	require.Equal(t, 200, retry.Code, retry.Body.String())
	assert.Equal(t, 1, *created)
}

func TestLoginExistingBindingAndExpiryCannotCreateAnotherAccount(t *testing.T) {
	f, created := loginFixture(t)
	f.linked(t)
	input, nonce := loginGrant(t, f, "pp-one")
	result := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "pp-one", input, nonce)
	require.Equal(t, 200, result.Code, result.Body.String())
	assert.Equal(t, float64(1), responseData(t, result)["ppanel_id"])
	assert.Equal(t, 0, *created)
	input, nonce = loginGrant(t, f, "")
	require.NoError(t, f.db.Model(&loginRequest{}).Where("request = ?", input["request"]).
		Update("expires_at", time.Now().Unix()-1).Error)
	expired := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "", input, nonce)
	assert.Equal(t, 403, expired.Code)
	assert.Empty(t, expired.Result().Cookies())
	assert.Equal(t, 0, *created)
}

func TestLoginCodeCannotCompleteOldLinkOrBypassCSRF(t *testing.T) {
	f, created := loginFixture(t)
	input, nonce := loginGrant(t, f, "")
	oldLink := f.request(t, "POST", "https://vpn.example/wallet/api/link/complete", "pp-one", input, nonce)
	assert.Equal(t, 403, oldLink.Code)
	r := httptest.NewRequest("POST", "https://vpn.example/wallet/api/login/complete", strings.NewReader("{}"))
	r.AddCookie(nonce)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://evil.example")
	w := f.request(t, "GET", "https://vpn.example/wallet/login?request="+input["request"].(string)+"&code="+input["code"].(string), "", nil, nonce)
	require.Equal(t, 200, w.Code)
	for _, cookie := range w.Result().Cookies() {
		assert.NotEqual(t, loginNonceCookie, cookie.Name)
	}
	blocked := httptest.NewRecorder()
	f.bridge.ServeHTTP(blocked, r)
	assert.Equal(t, 403, blocked.Code)
	assert.Equal(t, 0, *created)
}

func TestLoginRechecksNativeAccountAndLinkedAccountBeforeSessionDelivery(t *testing.T) {
	f, created := loginFixture(t)
	input, nonce := loginGrant(t, f, "")
	f.native.availableErr = ledger.ErrAccountUnavailable
	disabled := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "", input, nonce)
	assert.Equal(t, 403, disabled.Code)
	assert.Empty(t, disabled.Result().Cookies())
	assert.Equal(t, 0, *created)
	f.native.availableErr = nil
	require.NoError(t, f.coord.Bind(1, 42))
	f.bridge.login = func(context.Context, *gorm.DB, int, int64) (int64, string, error) {
		return 0, "", errors.New("native account disabled")
	}
	refused := f.request(t, "POST", "https://vpn.example/wallet/api/login/complete", "", input, nonce)
	assert.Equal(t, 503, refused.Code)
	assert.Empty(t, refused.Result().Cookies())
	assert.Equal(t, 0, *created)
}
