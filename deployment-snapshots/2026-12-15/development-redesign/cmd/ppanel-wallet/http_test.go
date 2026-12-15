package bridge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/escrow"
	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/ledger"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type testWallet struct {
	UserID     int64 `gorm:"column:user_id;primaryKey;autoIncrement:false"`
	Balance    int64
	GiftAmount int64
}

func (testWallet) TableName() string { return "user_wallet" }

type testHold struct {
	user     int
	quota    int64
	actual   int64
	finished bool
}

type testNative struct {
	budget       int64
	holds        map[string]testHold
	reserves     []string
	finishes     []string
	finishErr    error
	availableErr error
}

func (n *testNative) Available(int) (int64, error) { return n.budget, n.availableErr }
func (n *testNative) Reserve(id string, user int, quota int64) error {
	n.reserves = append(n.reserves, id)
	if prior, ok := n.holds[id]; ok {
		if prior.user != user || prior.quota != quota {
			return ledger.ErrConflict
		}
		return nil
	}
	if quota > n.budget {
		return ledger.ErrInsufficientQuota
	}
	n.budget -= quota
	n.holds[id] = testHold{user: user, quota: quota}
	return nil
}
func (n *testNative) Finish(id string, user int, actual int64) error {
	n.finishes = append(n.finishes, id)
	prior, ok := n.holds[id]
	if !ok || prior.user != user || actual < 0 || actual > prior.quota {
		return ledger.ErrConflict
	}
	if prior.finished {
		if prior.actual != actual {
			return ledger.ErrConflict
		}
	} else {
		n.budget += prior.quota - actual
		prior.finished, prior.actual = true, actual
		n.holds[id] = prior
	}
	return n.finishErr
}

type httpFixture struct {
	db          *gorm.DB
	bridge      *bridge
	coord       *escrow.Coordinator
	native      *testNative
	ppCode      int
	twoFA       bool
	loginMethod string
	marker      string
	proxied     []struct{ path, auth, body string }
}

func newHTTPFixture(t *testing.T) *httpFixture {
	t.Helper()
	f := &httpFixture{ppCode: 200, loginMethod: "password", marker: "database-v1"}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/public/user/info":
			id := 0
			switch r.Header.Get("Authorization") {
			case "pp-one":
				id = 1
			case "pp-two":
				id = 2
			}
			data, err := common.Marshal(map[string]any{"code": f.ppCode, "data": map[string]any{"id": id}})
			require.NoError(t, err)
			_, _ = w.Write(data)
		case "/api/user/self":
			auth := r.Header.Get("Authorization")
			if auth != "Bearer browser" && auth != "Bearer pat" {
				w.WriteHeader(401)
				return
			}
			_, _ = io.WriteString(w, `{"success":true,"data":{"id":42}}`)
		case "/api/user/sessions":
			if r.Header.Get("Authorization") == "Bearer pat" {
				w.WriteHeader(403)
				return
			}
			data, err := common.Marshal(map[string]any{"success": true, "data": []any{
				map[string]any{"current": true, "login_method": f.loginMethod},
			}})
			require.NoError(t, err)
			_, _ = w.Write(data)
		case "/api/user/2fa/status":
			data, err := common.Marshal(map[string]any{"success": true, "data": map[string]any{"enabled": f.twoFA}})
			require.NoError(t, err)
			_, _ = w.Write(data)
		case "/api/status":
			data, err := common.Marshal(map[string]any{"success": true, "data": map[string]any{"wallet_authority": f.marker}})
			require.NoError(t, err)
			_, _ = w.Write(data)
		default:
			data, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			f.proxied = append(f.proxied, struct{ path, auth, body string }{r.URL.Path, r.Header.Get("Authorization"), string(data)})
			w.Header().Set("Access-Control-Allow-Origin", "*")
			_, _ = io.WriteString(w, `{"code":200,"data":{"native":true}}`)
		}
	}))
	t.Cleanup(upstream.Close)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	for _, table := range []any{&testWallet{}, &checkoutOrder{}, &paygEntry{}} {
		require.NoError(t, db.Migrator().CreateTable(table))
	}
	require.NoError(t, db.Create(&[]testWallet{{UserID: 1}, {UserID: 2}}).Error)
	f.db = db
	f.native = &testNative{budget: 10000 * escrow.QuotaPerFen, holds: make(map[string]testHold)}
	f.coord = escrow.New(db, f.native)
	require.NoError(t, f.coord.Init())
	cfg := Config{
		Listen: "127.0.0.1:32855", PPanelDSN: "test-only", NewAPIDSN: "test-only",
		VPNOrigin: "https://vpn.example", NewAPIOrigin: "https://api.example",
		PPanelUpstream: upstream.URL, NewAPIUpstream: upstream.URL,
	}
	f.bridge, err = newBridge(cfg, db, f.coord, f.native, newUpstreams(cfg))
	require.NoError(t, err)
	f.bridge.readBalance = func(int) (ledger.Balance, error) {
		if f.native.availableErr != nil {
			return ledger.Balance{}, f.native.availableErr
		}
		balance := model.WalletBalance{Quota: f.native.budget, SettledQuota: f.native.budget}
		for _, hold := range f.native.holds {
			if !hold.finished {
				balance.PendingQuota += hold.quota
				balance.PendingRequestCount++
				balance.SettledQuota += hold.quota
			}
		}
		return ledger.Balance{WalletBalance: balance, AvailableQuota: f.native.budget}, nil
	}
	return f
}

func (f *httpFixture) request(t *testing.T, method, target, auth string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var data []byte
	var err error
	if body != nil {
		data, err = common.Marshal(body)
		require.NoError(t, err)
	}
	r := httptest.NewRequest(method, target, bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	r.Header.Set("Origin", "https://"+r.Host)
	r.Header.Set("X-Wallet-CSRF", strings.Repeat("c", 43))
	r.AddCookie(&http.Cookie{Name: csrfCookie, Value: strings.Repeat("c", 43)})
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	f.bridge.ServeHTTP(w, r)
	return w
}

func responseData(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var result struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &result))
	return result.Data
}

func (f *httpFixture) linked(t *testing.T) {
	t.Helper()
	require.NoError(t, f.coord.Bind(1, 42))
	require.NoError(t, f.db.Create(&bridgeMode{PPanelID: 1, UpdatedAt: time.Now().Unix()}).Error)
}

func (f *httpFixture) grant(t *testing.T) (string, string, *http.Cookie) {
	t.Helper()
	start := f.request(t, "POST", "https://vpn.example/wallet/api/link/start", "pp-one", map[string]any{})
	require.Equal(t, 200, start.Code, start.Body.String())
	u, err := url.Parse(responseData(t, start)["authorize_url"].(string))
	require.NoError(t, err)
	var nonce *http.Cookie
	for _, cookie := range start.Result().Cookies() {
		if cookie.Name == nonceCookie {
			nonce = cookie
		}
	}
	require.NotNil(t, nonce)
	assert.True(t, nonce.Secure)
	assert.True(t, nonce.HttpOnly)
	assert.Empty(t, nonce.Domain)
	assert.Equal(t, http.SameSiteLaxMode, nonce.SameSite)
	request := u.Query().Get("request")
	authorize := f.request(t, "POST", "https://api.example/vpn-connect/authorize", "Bearer browser", map[string]any{"request": request})
	require.Equal(t, 200, authorize.Code, authorize.Body.String())
	back, err := url.Parse(responseData(t, authorize)["return_url"].(string))
	require.NoError(t, err)
	return request, back.Query().Get("code"), nonce
}

func TestLinkRequiresBothIdentitiesNonceAndOneTimeCode(t *testing.T) {
	f := newHTTPFixture(t)
	request, code, nonce := f.grant(t)
	var stored linkRequest
	require.NoError(t, f.db.First(&stored, "request = ?", request).Error)
	assert.NotEqual(t, code, stored.CodeHash)
	assert.NotEqual(t, nonce.Value, stored.NonceHash)
	assert.True(t, matchesHash(code, stored.CodeHash))
	assert.InDelta(t, 600, stored.ExpiresAt-stored.CreatedAt, 0)
	input := map[string]any{"request": request, "code": code}
	wrongUser := f.request(t, "POST", "https://vpn.example/wallet/api/link/complete", "pp-two", input, nonce)
	assert.Equal(t, 403, wrongUser.Code)
	wrongNonce := f.request(t, "POST", "https://vpn.example/wallet/api/link/complete", "pp-one", input,
		&http.Cookie{Name: nonceCookie, Value: strings.Repeat("x", 43)})
	assert.Equal(t, 403, wrongNonce.Code)
	wrongCode := f.request(t, "POST", "https://vpn.example/wallet/api/link/complete", "pp-one",
		map[string]any{"request": request, "code": strings.Repeat("x", 43)}, nonce)
	assert.Equal(t, 403, wrongCode.Code)
	completed := f.request(t, "POST", "https://vpn.example/wallet/api/link/complete", "pp-one", input, nonce)
	require.Equal(t, 200, completed.Code, completed.Body.String())
	bound, err := f.coord.Status(1)
	require.NoError(t, err)
	assert.Equal(t, 42, bound.NewAPIID)
	assert.Equal(t, escrow.PhaseIdle, bound.Phase)
	assert.Empty(t, f.native.reserves)
	replay := f.request(t, "POST", "https://vpn.example/wallet/api/link/complete", "pp-one", input, nonce)
	assert.Equal(t, 403, replay.Code)
	assert.Empty(t, f.native.holds)
}

func TestConsentRejectsPATAndRequiresTwoFactorLoginWhenEnabled(t *testing.T) {
	for _, tc := range []struct {
		name, auth, method string
		twoFA              bool
		status             int
	}{
		{"PAT", "Bearer pat", "password", false, 401},
		{"non bearer", "browser", "password", false, 401},
		{"2fa bypass", "Bearer browser", "password", true, 401},
		{"2fa verified", "Bearer browser", "2fa", true, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHTTPFixture(t)
			f.loginMethod, f.twoFA = tc.method, tc.twoFA
			start := f.request(t, "POST", "https://vpn.example/wallet/api/link/start", "pp-one", nil)
			require.Equal(t, 200, start.Code)
			u, err := url.Parse(responseData(t, start)["authorize_url"].(string))
			require.NoError(t, err)
			request := u.Query().Get("request")
			result := f.request(t, "POST", "https://api.example/vpn-connect/authorize", tc.auth, map[string]any{"request": request})
			assert.Equal(t, tc.status, result.Code, result.Body.String())
			if tc.status == 200 {
				replay := f.request(t, "POST", "https://api.example/vpn-connect/authorize", tc.auth, map[string]any{"request": request})
				assert.Equal(t, 410, replay.Code)
			}
		})
	}
}

func TestBindingRefusesGiftMoneyExpiryAndMappingConflicts(t *testing.T) {
	for _, tc := range []string{"gift", "balance", "expired", "mapping"} {
		t.Run(tc, func(t *testing.T) {
			f := newHTTPFixture(t)
			request, code, nonce := f.grant(t)
			want := 409
			switch tc {
			case "gift":
				require.NoError(t, f.db.Model(&testWallet{}).Where("user_id = ?", 1).Update("gift_amount", 1).Error)
			case "balance":
				require.NoError(t, f.db.Model(&testWallet{}).Where("user_id = ?", 1).Update("balance", 1).Error)
			case "expired":
				require.NoError(t, f.db.Model(&linkRequest{}).Where("request = ?", request).Update("expires_at", time.Now().Unix()-1).Error)
				want = 403
			case "mapping":
				require.NoError(t, f.coord.Bind(2, 42))
			}
			result := f.request(t, "POST", "https://vpn.example/wallet/api/link/complete", "pp-one",
				map[string]any{"request": request, "code": code}, nonce)
			assert.Equal(t, want, result.Code, result.Body.String())
			_, err := f.coord.Status(1)
			assert.ErrorIs(t, err, escrow.ErrNotBound)
			assert.Empty(t, f.native.reserves)
		})
	}
}

func TestExactHostOriginCSRFAndPPanelEnvelopeAreRequired(t *testing.T) {
	f := newHTTPFixture(t)
	for _, tc := range []struct {
		name, host, origin, csrf string
		status                   int
	}{
		{"host", "evil.example", "https://vpn.example", strings.Repeat("c", 43), 421},
		{"origin", "vpn.example", "https://evil.example", strings.Repeat("c", 43), 403},
		{"csrf", "vpn.example", "https://vpn.example", "", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "https://"+tc.host+"/wallet/api/link/start", strings.NewReader("{}"))
			r.Header.Set("Authorization", "pp-one")
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("X-Wallet-CSRF", tc.csrf)
			r.AddCookie(&http.Cookie{Name: csrfCookie, Value: strings.Repeat("c", 43)})
			w := httptest.NewRecorder()
			f.bridge.ServeHTTP(w, r)
			assert.Equal(t, tc.status, w.Code)
			assert.Empty(t, w.Header().Get("Access-Control-Allow-Origin"))
		})
	}
	f.ppCode = 401
	result := f.request(t, "POST", "https://vpn.example/wallet/api/link/start", "pp-one", nil)
	assert.Equal(t, 401, result.Code, "an ID in a rejected PPanel envelope is not authentication")
}

func TestCheckoutUsesOnlyOwnedPendingDatabaseAmount(t *testing.T) {
	for _, version := range []string{"v1", "v2"} {
		t.Run(version, func(t *testing.T) {
			f := newHTTPFixture(t)
			f.linked(t)
			require.NoError(t, f.db.Create(&checkoutOrder{OrderNo: "own-order", UserID: 1, Status: 1, Amount: 250, Type: 1, PaymentID: -1, Method: "balance"}).Error)
			target := "https://vpn.example/v1/public/portal/order/checkout"
			if version == "v2" {
				target = "https://vpn.example/v2/public/orders/own-order/checkout"
			}
			result := f.request(t, "POST", target, "pp-one", map[string]any{"orderNo": "own-order", "amount": 1, "user_id": 2, "payment_id": 77})
			require.Equal(t, 200, result.Code, result.Body.String())
			state, err := f.coord.Status(1)
			require.NoError(t, err)
			assert.EqualValues(t, 250, state.Balance)
			assert.Equal(t, int64(250)*5000, f.native.holds[state.RequestID].quota)
			require.Len(t, f.proxied, 1)
			assert.Equal(t, "pp-one", f.proxied[0].auth)
			assert.NotContains(t, f.proxied[0].body, "amount")
			assert.NotContains(t, f.proxied[0].body, "user_id")
			assert.NotContains(t, f.proxied[0].body, "payment_id")
			assert.Empty(t, result.Header().Get("Access-Control-Allow-Origin"))
			assert.Equal(t, "no-store", result.Header().Get("Cache-Control"))
		})
	}
}

func TestCheckoutRefusesOwnershipStatusRechargeAndAmountConflicts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order checkoutOrder
	}{
		{"foreign", checkoutOrder{UserID: 2, Status: 1, Amount: 50, Type: 1, Method: "balance"}},
		{"paid", checkoutOrder{UserID: 1, Status: 2, Amount: 50, Type: 1, Method: "balance"}},
		{"negative", checkoutOrder{UserID: 1, Status: 1, Amount: -1, Type: 1, Method: "balance"}},
		{"oversized", checkoutOrder{UserID: 1, Status: 1, Amount: escrow.MaxTargetFen + 1, Type: 1, Method: "balance"}},
		{"recharge", checkoutOrder{UserID: 1, Status: 1, Amount: 50, Type: 4, Method: "balance"}},
		{"gateway", checkoutOrder{UserID: 1, Status: 1, Amount: 50, Type: 1, Method: "stripe"}},
		{"gift", checkoutOrder{UserID: 1, Status: 1, Amount: 50, Type: 1, Method: "balance", GiftAmount: 1}},
		{"payment mismatch", checkoutOrder{UserID: 1, Status: 1, Amount: 50, Type: 1, PaymentID: 7, Method: "balance"}},
		{"method mismatch", checkoutOrder{UserID: 1, Status: 1, Amount: 50, Type: 1, PaymentID: -1, Method: "stripe"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHTTPFixture(t)
			f.linked(t)
			tc.order.OrderNo = "order"
			if tc.name != "payment mismatch" && tc.name != "method mismatch" {
				tc.order.PaymentID = -1
			}
			require.NoError(t, f.db.Create(&tc.order).Error)
			result := f.request(t, "POST", "https://vpn.example/v1/public/portal/order/checkout", "pp-one", map[string]any{"orderNo": "order"})
			assert.Equal(t, 409, result.Code, result.Body.String())
			assert.Empty(t, f.proxied)
			assert.Empty(t, f.native.reserves)
		})
	}
}

func TestBoundNativeInflowsAndCombinedV2AreBlockedUnboundFlowUnchanged(t *testing.T) {
	for _, route := range []string{"/v1/public/order/recharge", "/v1/public/user/commission_withdraw", "/v2/public/orders"} {
		t.Run(route, func(t *testing.T) {
			f := newHTTPFixture(t)
			f.linked(t)
			bound := f.request(t, "POST", "https://vpn.example"+route, "pp-one", map[string]any{"amount": 50})
			assert.Equal(t, 409, bound.Code)
			assert.Empty(t, f.proxied)
			unbound := f.request(t, "POST", "https://vpn.example"+route, "pp-two", map[string]any{"amount": 50})
			assert.Equal(t, 200, unbound.Code)
			assert.Len(t, f.proxied, 1)
			assert.Empty(t, f.native.reserves)
		})
	}
}

func TestInsufficientCheckoutKeepsSameFundableIntent(t *testing.T) {
	f := newHTTPFixture(t)
	f.linked(t)
	f.native.budget = 0
	require.NoError(t, f.db.Create(&checkoutOrder{OrderNo: "order", UserID: 1, Status: 1, Amount: 250, Type: 1, PaymentID: -1, Method: "balance"}).Error)
	first := f.request(t, "POST", "https://vpn.example/v1/public/portal/order/checkout", "pp-one", map[string]any{"orderNo": "order"})
	require.Equal(t, 402, first.Code, first.Body.String())
	pending, err := f.coord.Status(1)
	require.NoError(t, err)
	assert.Equal(t, escrow.PhaseReserving, pending.Phase)
	assert.Empty(t, f.proxied)
	f.native.budget = 250 * escrow.QuotaPerFen
	second := f.request(t, "POST", "https://vpn.example/v1/public/portal/order/checkout", "pp-one", map[string]any{"orderNo": "order"})
	require.Equal(t, 200, second.Code, second.Body.String())
	active, err := f.coord.Status(1)
	require.NoError(t, err)
	assert.Equal(t, pending.RequestID, active.RequestID)
	require.Len(t, f.native.reserves, 2)
	assert.Equal(t, f.native.reserves[0], f.native.reserves[1])
	assert.Len(t, f.native.holds, 1)
}

func TestOptionalOrderSessionCannotBypassVerifiedBalanceCheckout(t *testing.T) {
	for _, version := range []string{"v1", "v2"} {
		for _, kind := range []string{"balance", "bound gateway", "prebinding recharge", "guest gateway"} {
			t.Run(version+"/"+kind, func(t *testing.T) {
				f := newHTTPFixture(t)
				f.linked(t)
				order := checkoutOrder{OrderNo: "order", UserID: 1, Status: 1, Amount: 50, Type: 1, PaymentID: -1, Method: "balance"}
				want := 401
				switch kind {
				case "bound gateway":
					order.Method, order.PaymentID = "stripe", 7
				case "prebinding recharge":
					order.Type, order.Method, order.PaymentID = 4, "stripe", 7
				case "guest gateway":
					order.UserID, order.Method, order.PaymentID, want = 0, "stripe", 7, 200
				}
				require.NoError(t, f.db.Create(&order).Error)
				target := "https://vpn.example/v1/public/portal/order/checkout"
				if version == "v2" {
					target = "https://vpn.example/v2/public/orders/order/checkout"
				}
				result := f.request(t, "POST", target, "", map[string]any{
					"orderNo": "order", "checkout_token": "synthetic-order-session", "payment_id": -1,
				}, &http.Cookie{Name: "order_session", Value: "synthetic"})
				require.Equal(t, want, result.Code, result.Body.String())
				assert.Empty(t, f.native.reserves)
				if want == 200 {
					require.Len(t, f.proxied, 1)
					assert.NotContains(t, f.proxied[0].body, "payment_id", "checkout cannot replace the persisted method")
				} else {
					assert.Empty(t, f.proxied)
				}
			})
		}
	}
}

func TestUnauthenticatedCombinedV2BalanceIsRefused(t *testing.T) {
	f := newHTTPFixture(t)
	result := f.request(t, "POST", "https://vpn.example/v2/public/orders", "",
		map[string]any{"type": "purchase", "payment_id": -1, "subscribe_id": 1})
	assert.Equal(t, 401, result.Code)
	assert.Empty(t, f.proxied)
	gateway := f.request(t, "POST", "https://vpn.example/v2/public/orders", "",
		map[string]any{"type": "purchase", "payment_id": 7, "subscribe_id": 1})
	assert.Equal(t, 200, gateway.Code)
	require.Len(t, f.proxied, 1)
	assert.Contains(t, f.proxied[0].body, `"payment_id":7`)
}

func TestDifferentUnboundLoginCannotUseBoundOrderGuestCapability(t *testing.T) {
	for _, version := range []string{"v1", "v2"} {
		for _, method := range []string{"balance", "stripe"} {
			t.Run(version+"/"+method, func(t *testing.T) {
				f := newHTTPFixture(t)
				f.linked(t)
				order := checkoutOrder{OrderNo: "linked-order", UserID: 1, Status: 1, Amount: 50, Type: 1, PaymentID: -1, Method: method}
				if method == "stripe" {
					order.PaymentID = 7
				}
				require.NoError(t, f.db.Create(&order).Error)
				target := "https://vpn.example/v1/public/portal/order/checkout"
				if version == "v2" {
					target = "https://vpn.example/v2/public/orders/linked-order/checkout"
				}
				result := f.request(t, "POST", target, "pp-two",
					map[string]any{"orderNo": order.OrderNo, "checkout_token": "synthetic-guest-capability"})
				assert.Equal(t, 403, result.Code, result.Body.String())
				assert.Contains(t, result.Body.String(), `"code":"order_owner_required"`)
				assert.Empty(t, f.proxied)
				assert.Empty(t, f.native.reserves)
			})
		}
	}
}

func TestPendingGatewayOrderCannotBeChangedToBalanceAtCheckout(t *testing.T) {
	for _, version := range []string{"v1", "v2"} {
		t.Run(version, func(t *testing.T) {
			f := newHTTPFixture(t)
			f.linked(t)
			require.NoError(t, f.db.Create(&checkoutOrder{
				OrderNo: "gateway", UserID: 1, Status: 1, Amount: 50, Type: 1, PaymentID: 7, Method: "stripe",
			}).Error)
			target := "https://vpn.example/v1/public/portal/order/checkout"
			if version == "v2" {
				target = "https://vpn.example/v2/public/orders/gateway/checkout"
			}
			result := f.request(t, "POST", target+"?payment_id=-1&method=balance", "pp-one",
				map[string]any{"orderNo": "gateway", "payment_id": -1, "payment": -1, "method": "balance"})
			assert.Equal(t, 409, result.Code, result.Body.String())
			assert.Empty(t, f.proxied)
			assert.Empty(t, f.native.reserves)
			var unchanged checkoutOrder
			require.NoError(t, f.db.First(&unchanged, "order_no = ?", "gateway").Error)
			assert.EqualValues(t, 7, unchanged.PaymentID)
			assert.Equal(t, "stripe", unchanged.Method)
		})
	}
}

func TestPauseSurvivesUncertainReleaseAndWorkerNeverReholds(t *testing.T) {
	f := newHTTPFixture(t)
	f.linked(t)
	require.NoError(t, f.coord.Ensure(1, 1))
	f.native.finishErr = errors.New("uncertain finish after commit")
	release := f.request(t, "POST", "https://vpn.example/wallet/api/release", "pp-one", map[string]any{})
	assert.Equal(t, 503, release.Code)
	paused, err := f.bridge.paused(1)
	require.NoError(t, err)
	assert.True(t, paused)
	f.native.finishErr = nil
	f.bridge.recoverWallets(context.Background())
	f.bridge.recoverWallets(context.Background())
	state, err := f.coord.Status(1)
	require.NoError(t, err)
	assert.Equal(t, escrow.PhaseIdle, state.Phase)
	assert.Len(t, f.native.reserves, 1)
	resume := f.request(t, "POST", "https://vpn.example/wallet/api/resume", "pp-one", map[string]any{})
	require.Equal(t, 200, resume.Code, resume.Body.String())
	assert.Len(t, f.native.reserves, 2)
}

func TestLowWaterWorkerRollsEveryPositiveBalanceBelowTwentyFen(t *testing.T) {
	for balance := int64(1); balance < 20; balance++ {
		t.Run(strconv.FormatInt(balance, 10), func(t *testing.T) {
			f := newHTTPFixture(t)
			f.linked(t)
			require.NoError(t, f.coord.Ensure(1, 1))
			before, err := f.coord.Status(1)
			require.NoError(t, err)
			require.NoError(t, f.db.Model(&testWallet{}).Where("user_id = ?", 1).Update("balance", balance).Error)
			f.native.budget = 20 * escrow.QuotaPerFen
			f.bridge.recoverWallets(context.Background())
			after, err := f.coord.Status(1)
			require.NoError(t, err)
			assert.Equal(t, escrow.PhaseActive, after.Phase)
			assert.NotEqual(t, before.RequestID, after.RequestID)
			assert.Equal(t, balance+20, after.Balance)
			require.Len(t, f.native.finishes, 1)
			assert.Equal(t, (100-balance)*escrow.QuotaPerFen, f.native.holds[before.RequestID].actual)
			assert.Len(t, f.native.reserves, 2)
			f.bridge.recoverWallets(context.Background())
			assert.Len(t, f.native.reserves, 2, "adequate new window must not roll again")
		})
	}
}

func TestLowWaterWorkerUsesSmallFundableTargetWithoutOversizedIntent(t *testing.T) {
	for available := int64(1); available < 20; available++ {
		t.Run(strconv.FormatInt(available, 10), func(t *testing.T) {
			f := newHTTPFixture(t)
			f.linked(t)
			f.native.budget = available * escrow.QuotaPerFen
			f.bridge.recoverWallets(context.Background())
			state, err := f.coord.Status(1)
			require.NoError(t, err)
			assert.Equal(t, escrow.PhaseActive, state.Phase)
			assert.Equal(t, available, state.Balance)
			assert.Equal(t, available, state.HeldMinor)
			require.Len(t, f.native.reserves, 1)
			assert.Equal(t, available*escrow.QuotaPerFen, f.native.holds[state.RequestID].quota)
			f.bridge.recoverWallets(context.Background())
			assert.Len(t, f.native.reserves, 1)
		})
	}
}

func TestLowWaterWorkerDoesNotCreateUnfundableIntentAndPreservesPendingRequest(t *testing.T) {
	f := newHTTPFixture(t)
	f.linked(t)
	f.native.budget = escrow.QuotaPerFen - 1
	f.bridge.recoverWallets(context.Background())
	state, err := f.coord.Status(1)
	require.NoError(t, err)
	assert.Equal(t, escrow.PhaseIdle, state.Phase)
	assert.Empty(t, f.native.reserves)
	require.ErrorIs(t, f.coord.Ensure(1, 1), ledger.ErrInsufficientQuota)
	pending, err := f.coord.Status(1)
	require.NoError(t, err)
	f.native.budget = 19 * escrow.QuotaPerFen
	f.bridge.recoverWallets(context.Background())
	replayed, err := f.coord.Status(1)
	require.NoError(t, err)
	assert.Equal(t, escrow.PhaseReserving, replayed.Phase)
	assert.Equal(t, pending.RequestID, replayed.RequestID)
	assert.Equal(t, pending.HeldMinor, replayed.HeldMinor)
	require.Len(t, f.native.reserves, 2)
	assert.Equal(t, f.native.reserves[0], f.native.reserves[1])
}

func TestBoundRefundAndRefundPreviewAreBlockedUnboundFlowUnchanged(t *testing.T) {
	for _, route := range []string{"/v1/public/user/unsubscribe", "/v1/public/user/unsubscribe/pre"} {
		t.Run(route, func(t *testing.T) {
			f := newHTTPFixture(t)
			f.linked(t)
			for _, suffix := range []string{"", "/"} {
				bound := f.request(t, "POST", "https://vpn.example"+route+suffix, "pp-one",
					map[string]any{"user_subscribe_id": 10})
				assert.Equal(t, 409, bound.Code, bound.Body.String())
				assert.Contains(t, bound.Body.String(), `"code":"native_wallet_disabled"`)
				assert.Empty(t, f.proxied)
				assert.Empty(t, f.native.reserves)
				assert.Empty(t, f.native.finishes)
			}
			unbound := f.request(t, "POST", "https://vpn.example"+route, "pp-two",
				map[string]any{"user_subscribe_id": 10})
			assert.Equal(t, 200, unbound.Code, unbound.Body.String())
			require.Len(t, f.proxied, 1)
			assert.Equal(t, route, f.proxied[0].path)
		})
	}
}

func TestHistoryAndFreshBalancesAreScopedToVerifiedUser(t *testing.T) {
	f := newHTTPFixture(t)
	f.linked(t)
	require.NoError(t, f.coord.Ensure(1, 1))
	require.NoError(t, f.coord.Release(1))
	require.NoError(t, f.db.Create(&[]paygEntry{
		{ID: 1, UserID: 1, SubscriptionID: 7, ChargedMinor: 37, BalanceAfter: 63, CreatedAt: time.Now()},
		{ID: 2, UserID: 2, SubscriptionID: 99, ChargedMinor: 900, CreatedAt: time.Now()},
	}).Error)
	result := f.request(t, "GET", "https://vpn.example/wallet/api/history", "pp-one", nil)
	require.Equal(t, 200, result.Code, result.Body.String())
	data := responseData(t, result)
	require.Len(t, data["payg"], 1)
	require.Len(t, data["leases"], 1)
	assert.NotContains(t, result.Body.String(), `"subscription_id":99`)
	f.native.budget = 500000
	status := f.request(t, "GET", "https://vpn.example/wallet/api/status", "pp-one", nil)
	require.Equal(t, 200, status.Code)
	assert.Equal(t, "1.000000", responseData(t, status)["native_available_cny"])
	assert.Equal(t, "0.00", responseData(t, status)["local_available_cny"])
	noAuth := f.request(t, "GET", "https://vpn.example/wallet/api/history", "", nil)
	assert.Equal(t, 401, noAuth.Code)
}

func TestNativeAdapterFailsClosedUnlessLiveAuthorityIsConfirmed(t *testing.T) {
	f := newHTTPFixture(t)
	adapter := &nativeAdapter{remote: f.bridge.remote}
	require.NoError(t, adapter.authority(context.Background()))
	f.marker = "legacy-cache"
	require.Error(t, adapter.Reserve("vpn-test", 42, 500000))
	require.Error(t, adapter.Finish("vpn-test", 42, 0))
	f.marker = "database-v1"
	adapter.guard = func(context.Context) error { return errors.New("singleton lost") }
	require.ErrorContains(t, adapter.Reserve("vpn-test", 42, 500000), "singleton")
}

func TestConfigurationDefaultsAndStrictOriginContract(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bridge.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"ppanel_dsn":"private","newapi_dsn":"private"}`), 0600))
	cfg, err := LoadConfig(file)
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:32855", cfg.Listen)
	assert.Equal(t, "https://api.yisama.asia", cfg.NewAPIOrigin)
	assert.Equal(t, "http://127.0.0.1:32853", cfg.PPanelUpstream)
	cfg.Listen = "0.0.0.0:32855"
	assert.Error(t, cfg.validate())
	cfg.Listen = "127.0.0.1:32855"
	cfg.VPNOrigin = "https://vpn.example/"
	assert.Error(t, cfg.validate())
	require.NoError(t, os.WriteFile(file, []byte(`{"ppanel_dsn":"private","newapi_dsn":"private"} {}`), 0600))
	_, err = LoadConfig(file)
	assert.Error(t, err)
	assert.Equal(t, "-0.01", fenCNY(-1))
	assert.Equal(t, "0.000002", quotaCNY(1))
}

func TestWalletPagesHaveStrictHeadersAndExternalScripts(t *testing.T) {
	f := newHTTPFixture(t)
	for _, target := range []string{"https://vpn.example/wallet", "https://api.example/vpn-connect"} {
		result := f.request(t, "GET", target, "", nil)
		require.Equal(t, 200, result.Code)
		assert.Equal(t, "no-store", result.Header().Get("Cache-Control"))
		assert.Equal(t, "no-referrer", result.Header().Get("Referrer-Policy"))
		assert.Contains(t, result.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")
		assert.NotContains(t, result.Body.String(), "<script>")
		assert.Contains(t, result.Body.String(), `lang="zh-CN"`)
		assert.NotEmpty(t, result.Result().Cookies())
	}
}
