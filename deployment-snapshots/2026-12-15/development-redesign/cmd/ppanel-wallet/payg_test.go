package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPaygPageShowsOwnedRateAndScopedNodesWithoutCredentials(t *testing.T) {
	f := newHTTPFixture(t)
	t.Setenv("PPANEL_PAYG_PLAN_ID", "1")
	t.Setenv("PPANEL_PAYG_RATE_MINOR_PER_GIB", "10")
	for _, table := range []any{&paygMapping{}, &paygPlan{}, &paygNode{}} {
		require.NoError(t, f.db.Migrator().CreateTable(table))
	}
	require.NoError(t, f.db.Exec("ALTER TABLE nodes ADD COLUMN sort INTEGER DEFAULT 0").Error)
	require.NoError(t, f.db.Exec("ALTER TABLE nodes ADD COLUMN secret_key TEXT").Error)
	require.NoError(t, f.db.Exec("CREATE TABLE user_subscribe (id INTEGER PRIMARY KEY, user_id INTEGER, subscribe_id INTEGER)").Error)
	require.NoError(t, f.db.Exec("CREATE TABLE system (category TEXT, key TEXT, value TEXT)").Error)
	require.NoError(t, f.db.Exec("CREATE TABLE payg_accounts (user_id INTEGER PRIMARY KEY, mode TEXT)").Error)
	require.NoError(t, f.db.Exec("INSERT INTO payg_accounts VALUES (1, 'subscription')").Error)
	require.NoError(t, f.db.Create(&paygPlan{ID: 1, Name: "Default", Nodes: "1,2", NodeTags: "shared"}).Error)
	require.NoError(t, f.db.Create(&paygPlan{ID: 2, Name: "Owner plan", Nodes: "1,2"}).Error)
	require.NoError(t, f.db.Create(&[]paygNode{
		{ID: 1, Name: "Direct", Enabled: true, Protocol: "vless"},
		{ID: 2, Name: "Residential - disabled", Enabled: false, Protocol: "vless"},
		{ID: 3, Name: "Other private node", Enabled: true},
		{ID: 4, Name: "Tagged", Tags: "shared", Enabled: true},
	}).Error)
	require.NoError(t, f.db.Exec("UPDATE nodes SET secret_key = ?", "never-expose-this-secret").Error)
	require.NoError(t, f.db.Create(&paygMapping{UserID: 1, SubscriptionID: 11, RateMinorPerGib: 20}).Error)
	require.NoError(t, f.db.Create(&paygMapping{UserID: 9, SubscriptionID: 99, RateMinorPerGib: 999}).Error)
	require.NoError(t, f.db.Exec("INSERT INTO user_subscribe VALUES (11,1,2)").Error)
	require.NoError(t, f.db.Exec("INSERT INTO system VALUES (?,?,?)",
		"server", "NodeMultiplierConfig", `[{"start_time":"00:00","end_time":"06:00","multiplier":0.5}]`).Error)

	denied := f.request(t, "GET", "https://vpn.example/wallet/api/payg", "", nil)
	assert.Equal(t, 401, denied.Code)
	page := f.request(t, "GET", "https://vpn.example/wallet/payg", "", nil)
	assert.Equal(t, 303, page.Code)
	assert.Equal(t, "/#/subscribe", page.Header().Get("Location"))

	owned := f.request(t, "GET", "https://vpn.example/wallet/api/payg", "pp-one", nil)
	require.Equal(t, 200, owned.Code, owned.Body.String())
	result := responseData(t, owned)
	assert.Equal(t, true, result["enrolled"])
	assert.Equal(t, "subscription", result["mode"])
	assert.EqualValues(t, 20, result["rate_minor_per_gib"])
	assert.EqualValues(t, 2, result["plan"].(map[string]any)["id"])
	nodes := result["nodes"].([]any)
	require.Len(t, nodes, 2)
	assert.Equal(t, true, nodes[0].(map[string]any)["enabled"])
	assert.Equal(t, false, nodes[1].(map[string]any)["enabled"])
	assert.NotContains(t, owned.Body.String(), "Other private node")
	assert.NotContains(t, owned.Body.String(), "Tagged")
	assert.NotContains(t, owned.Body.String(), "secret")
	require.Len(t, result["multiplier_periods"], 1)

	unenrolled := f.request(t, "GET", "https://vpn.example/wallet/api/payg", "pp-two", nil)
	require.Equal(t, 200, unenrolled.Code, unenrolled.Body.String())
	defaults := responseData(t, unenrolled)
	assert.Equal(t, false, defaults["enrolled"])
	assert.Equal(t, "subscription", defaults["mode"])
	assert.EqualValues(t, 10, defaults["rate_minor_per_gib"])
	assert.Len(t, defaults["nodes"], 3)
	// Selecting no nodes must not accidentally publish every node.
	require.NoError(t, f.db.Model(&paygPlan{}).Where("id = ?", 1).Updates(map[string]any{"nodes": "", "node_tags": ""}).Error)
	empty := f.request(t, "GET", "https://vpn.example/wallet/api/payg", "pp-two", nil)
	require.Equal(t, 200, empty.Code)
	assert.Empty(t, responseData(t, empty)["nodes"])
	// Damaged rules must not be displayed as a free or default-rate offer.
	require.NoError(t, f.db.Exec("UPDATE system SET value = ?", "{broken").Error)
	broken := f.request(t, "GET", "https://vpn.example/wallet/api/payg", "pp-one", nil)
	assert.Equal(t, 503, broken.Code)
}

func TestBillingModeEndpointUsesAuthenticatedOwnerAndCSRF(t *testing.T) {
	f := newHTTPFixture(t)
	var owners []int64
	f.bridge.billingMode = func(_ context.Context, _ *gorm.DB, owner int64, mode string) (func() error, error) {
		owners = append(owners, owner)
		assert.Equal(t, "subscription", mode)
		return func() error { return nil }, nil
	}
	body := map[string]any{"mode": "subscription", "user_id": 999}
	denied := f.request(t, "POST", "https://vpn.example/wallet/api/billing-mode", "", body)
	assert.Equal(t, 401, denied.Code)
	badMode := f.request(t, "POST", "https://vpn.example/wallet/api/billing-mode", "pp-one", map[string]any{"mode": "both"})
	assert.Equal(t, 400, badMode.Code)
	r := httptest.NewRequest("POST", "https://vpn.example/wallet/api/billing-mode", strings.NewReader(`{"mode":"subscription"}`))
	r.Header.Set("Authorization", "pp-one")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	f.bridge.ServeHTTP(w, r)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Empty(t, owners)
	accepted := f.request(t, "POST", "https://vpn.example/wallet/api/billing-mode", "pp-one", body)
	require.Equal(t, 200, accepted.Code, accepted.Body.String())
	assert.Equal(t, []int64{1}, owners)
	assert.Equal(t, "subscription", responseData(t, accepted)["mode"])
}
