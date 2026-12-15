package bridge

import (
	"errors"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/escrow"
	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/ledger"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOriginalBalanceShowsActualSharedMoneyWithoutCountingHoldsTwice(t *testing.T) {
	f := newHTTPFixture(t)
	f.linked(t)
	total := f.native.budget
	for _, phase := range []string{"idle", "active", "consumed", "settled"} {
		t.Run(phase, func(t *testing.T) {
			switch phase {
			case "active":
				require.NoError(t, f.coord.Ensure(1, 1))
			case "consumed":
				require.NoError(t, f.db.Model(&testWallet{}).Where("user_id = ?", 1).Update("balance", 90).Error)
				total -= 10 * escrow.QuotaPerFen
			case "settled":
				require.NoError(t, f.coord.Release(1))
			}
			info := f.request(t, http.MethodGet, "https://vpn.example/v1/public/user/info", "pp-one", nil)
			require.Equal(t, 200, info.Code, info.Body.String())
			data := responseData(t, info)
			assert.Equal(t, float64(total/escrow.QuotaPerFen), data["balance"])
			assert.Equal(t, true, data["wallet_shared"])
			assert.Equal(t, "https://api.example/wallet", data["wallet_recharge_url"])
			for _, path := range []string{"/api/user/self", "/api/user/self/balance"} {
				native := f.request(t, http.MethodGet, "https://api.example"+path, "Bearer browser", nil)
				require.Equal(t, 200, native.Code, native.Body.String())
				data := responseData(t, native)
				assert.Equal(t, float64(total), data["quota"])
				if path != "/api/user/self" {
					assert.Zero(t, data["pending_quota"])
					assert.Equal(t, float64(total), data["settled_quota"])
				}
			}
		})
	}
	other := f.request(t, http.MethodGet, "https://vpn.example/v1/public/user/info", "pp-two", nil)
	assert.Nil(t, responseData(t, other)["wallet_shared"])
}

func TestSharedBalancePreservesOtherAPIHoldsAndFailsClosedDuringUncertainSettlement(t *testing.T) {
	f := newHTTPFixture(t)
	f.linked(t)
	require.NoError(t, f.coord.Ensure(1, 1))
	read := f.bridge.readBalance
	f.bridge.readBalance = func(id int) (ledger.Balance, error) {
		balance, err := read(id)
		balance.Quota -= 12345
		balance.PendingQuota += 12345
		balance.PendingRequestCount++
		return balance, err
	}
	balance, err := f.bridge.accountBalance(1)
	require.NoError(t, err)
	assert.Equal(t, int64(12345), balance.PendingQuota)
	assert.Equal(t, int64(1), balance.PendingRequestCount)
	assert.Equal(t, int64(50000000), balance.SettledQuota)
	assert.Equal(t, int64(49987655), balance.Quota)
	f.native.finishErr = errors.New("reply lost after native commit")
	require.Error(t, f.coord.Release(1))
	_, err = f.bridge.accountBalance(1)
	require.ErrorIs(t, err, ledger.ErrReconciliationRequired)
	response := f.request(t, http.MethodGet, "https://api.example/api/user/self", "Bearer browser", nil)
	assert.Equal(t, http.StatusConflict, response.Code)
	f.native.finishErr = nil
	require.NoError(t, f.coord.Release(1))
	balance, err = f.bridge.accountBalance(1)
	require.NoError(t, err)
	assert.Equal(t, model.WalletBalance{
		Quota: 49987655, SettledQuota: 50000000, PendingQuota: 12345, PendingRequestCount: 1,
	}, balance)
	f.native.availableErr = ledger.ErrAccountUnavailable
	_, err = f.bridge.accountBalance(1)
	require.ErrorIs(t, err, ledger.ErrAccountUnavailable)
}
