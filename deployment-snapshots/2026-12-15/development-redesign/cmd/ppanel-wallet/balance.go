package bridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/escrow"
	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/ledger"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

type jsonValue = json.RawMessage

// Called under b.mu: the native hold cannot change between these two reads.
// PPanel traffic can still consume local credit; its fresh balance is read last.
func (b *bridge) accountBalance(ppID int64) (model.WalletBalance, error) {
	state, err := b.coord.Status(ppID)
	if err != nil {
		return model.WalletBalance{}, err
	}
	if b.readBalance == nil {
		return model.WalletBalance{}, errors.New("balance reader unavailable")
	}
	native, err := b.readBalance(state.NewAPIID)
	if err != nil {
		return model.WalletBalance{}, err
	}
	state, err = b.coord.Status(ppID)
	if err != nil {
		return model.WalletBalance{}, err
	}
	if state.LastError != "" || state.GiftAmount != 0 || state.Balance < 0 ||
		(state.Phase != escrow.PhaseIdle && state.Phase != escrow.PhaseActive) {
		return model.WalletBalance{}, ledger.ErrReconciliationRequired
	}
	result := native.WalletBalance
	if state.Phase == escrow.PhaseActive {
		held := state.HeldMinor * escrow.QuotaPerFen
		local := state.Balance * escrow.QuotaPerFen
		if state.HeldMinor <= 0 || state.HeldMinor > escrow.MaxTargetFen ||
			state.Balance > state.HeldMinor || result.PendingQuota < held ||
			result.PendingRequestCount < 1 || result.Quota > ledger.MaxQuota-local {
			return model.WalletBalance{}, ledger.ErrReconciliationRequired
		}
		// Replace this VPN hold with its unspent credit, not its original size.
		// Other in-flight API holds retain the native display semantics.
		result.Quota += local
		result.PendingQuota -= held
		result.PendingRequestCount--
		result.SettledQuota += local - held
	} else if state.Balance != 0 || state.HeldMinor != 0 {
		return model.WalletBalance{}, ledger.ErrReconciliationRequired
	}
	return result, nil
}

func (b *bridge) nativeBalance(w http.ResponseWriter, r *http.Request) {
	raw, err := authorization(r)
	if err != nil {
		reply(w, http.StatusUnauthorized, "login_required", "请先登录。", nil)
		return
	}
	var self struct {
		Success bool                 `json:"success"`
		Data    map[string]jsonValue `json:"data"`
	}
	if err := b.remote.get(r.Context(), false, "/api/user/self", raw, &self); err != nil || !self.Success {
		reply(w, http.StatusUnauthorized, "login_required", "请重新登录。", nil)
		return
	}
	var id int
	if common.Unmarshal(self.Data["id"], &id) != nil || id <= 0 {
		reply(w, http.StatusUnauthorized, "login_required", "请重新登录。", nil)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var binding escrow.Binding
	err = b.db.WithContext(r.Context()).Where("new_api_id = ?", id).First(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if r.URL.Path == "/api/user/self" {
			reply(w, http.StatusOK, "", "", self.Data)
			return
		}
		var response struct {
			Success bool                `json:"success"`
			Data    model.WalletBalance `json:"data"`
		}
		if err := b.remote.get(r.Context(), false, "/api/user/self/balance", raw, &response); err != nil || !response.Success {
			b.fail(w, errors.New("native balance unavailable"))
			return
		}
		reply(w, http.StatusOK, "", "", response.Data)
		return
	}
	if err != nil {
		b.fail(w, err)
		return
	}
	balance, err := b.accountBalance(binding.PPanelID)
	if err != nil {
		b.fail(w, err)
		return
	}
	if r.URL.Path == "/api/user/self/balance" {
		reply(w, http.StatusOK, "", "", balance)
		return
	}
	self.Data["quota"], _ = common.Marshal(balance.Quota)
	self.Data["wallet_shared"] = []byte("true")
	reply(w, http.StatusOK, "", "", self.Data)
}

func (b *bridge) sharedUserInfo(response *http.Response) error {
	if response.StatusCode != http.StatusOK || response.Request.Method != http.MethodGet ||
		response.Request.URL.Path != "/v1/public/user/info" {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	response.Body.Close()
	if err != nil || len(data) > 1<<20 {
		return errors.New("user info unavailable")
	}
	var envelope map[string]jsonValue
	var user map[string]jsonValue
	var code int
	var id int64
	if common.Unmarshal(data, &envelope) != nil || common.Unmarshal(envelope["code"], &code) != nil ||
		code != 200 || common.Unmarshal(envelope["data"], &user) != nil ||
		common.Unmarshal(user["id"], &id) != nil || id <= 0 {
		response.Body = io.NopCloser(bytes.NewReader(data))
		return nil
	}
	b.mu.Lock()
	balance, err := b.accountBalance(id)
	b.mu.Unlock()
	if errors.Is(err, escrow.ErrNotBound) {
		response.Body = io.NopCloser(bytes.NewReader(data))
		return nil
	}
	if err != nil {
		return err
	}
	user["balance"], _ = common.Marshal(max(balance.Quota, 0) / escrow.QuotaPerFen)
	user["wallet_shared"] = []byte("true")
	user["wallet_recharge_url"], _ = common.Marshal(b.cfg.NewAPIOrigin + "/wallet")
	user["wallet_details_url"], _ = common.Marshal("/wallet")
	envelope["data"], err = common.Marshal(user)
	if err != nil {
		return err
	}
	data, err = common.Marshal(envelope)
	if err != nil {
		return err
	}
	response.Body = io.NopCloser(bytes.NewReader(data))
	response.ContentLength = int64(len(data))
	response.Header.Set("Content-Length", strconv.Itoa(len(data)))
	return nil
}
