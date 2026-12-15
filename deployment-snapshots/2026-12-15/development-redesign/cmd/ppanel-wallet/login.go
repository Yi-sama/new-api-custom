package bridge

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/escrow"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Separate requests prevent a linking code from becoming a login capability.
type loginRequest linkRequest

func (loginRequest) TableName() string { return "ppanel_wallet_login_requests" }

// Persist provisioning before Bind, so a crash cannot create a second account.
// Never infer ownership from an email, username, or client-supplied identifier.
type loginAccount struct {
	NewAPIID  int   `gorm:"column:new_api_id;primaryKey;autoIncrement:false"`
	PPanelID  int64 `gorm:"column:ppanel_id;not null;uniqueIndex"`
	CreatedAt int64 `gorm:"not null"`
}

func (loginAccount) TableName() string { return "ppanel_wallet_login_accounts" }

const loginNonceCookie = "__Host-wallet-login"

// Existing browser sessions must not be silently switched or merged by SSO.
func (b *bridge) loginBrowserIdentity(r *http.Request) (int64, error) {
	auth := r.Header.Get("Authorization")
	cookie, err := r.Cookie("Authorization")
	if err == nil {
		if auth != "" && auth != cookie.Value {
			return 0, errors.New("conflicting browser sessions")
		}
		auth = cookie.Value
	}
	if auth == "" {
		return 0, nil
	}
	request := r.Clone(r.Context())
	request.Header = r.Header.Clone()
	request.Header.Set("Authorization", auth)
	return b.remote.ppanelUser(request)
}

func (b *bridge) startLogin(w http.ResponseWriter, r *http.Request) {
	if b.login == nil {
		reply(w, http.StatusServiceUnavailable, "login_unavailable", "NewAPI 登录暂时不可用。", nil)
		return
	}
	ppID, err := b.loginBrowserIdentity(r)
	if err != nil {
		reply(w, http.StatusUnauthorized, "ppanel_login_required", "原 VPN 登录已失效，请退出原账号后重试。", nil)
		return
	}
	if ppID > 0 {
		var binding escrow.Binding
		err := b.db.WithContext(r.Context()).Where("ppanel_id = ?", ppID).First(&binding).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			reply(w, http.StatusConflict, "explicit_link_required", "当前为独立 VPN 账户，请前往共享钱包确认绑定，或退出后使用 NewAPI 登录。", nil)
			return
		}
		if err != nil {
			b.fail(w, err)
			return
		}
	}
	request, err := opaque()
	if err != nil {
		b.fail(w, err)
		return
	}
	nonce, err := opaque()
	if err != nil {
		b.fail(w, err)
		return
	}
	now := time.Now().Unix()
	login := loginRequest{Request: request, PPanelID: ppID, NonceHash: digest(nonce), CreatedAt: now, ExpiresAt: now + 600}
	if err := b.db.WithContext(r.Context()).Create(&login).Error; err != nil {
		b.fail(w, err)
		return
	}
	writeCookie(w, loginNonceCookie, nonce, true, 600)
	reply(w, http.StatusOK, "", "", map[string]any{
		"authorize_url": b.cfg.NewAPIOrigin + "/vpn-connect?request=" + url.QueryEscape(request),
	})
}

func (b *bridge) completeLogin(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Request string `json:"request"`
		Code    string `json:"code"`
	}
	nonce, cookieErr := r.Cookie(loginNonceCookie)
	if decodeBody(r, &input) != nil || len(input.Request) != 43 || len(input.Code) != 43 ||
		cookieErr != nil || len(nonce.Value) != 43 {
		reply(w, http.StatusForbidden, "login_rejected", "登录验证失败，请在当前浏览器中重新发起。", nil)
		return
	}
	ppBrowserID, err := b.loginBrowserIdentity(r)
	if err != nil {
		reply(w, http.StatusUnauthorized, "ppanel_login_required", "原 VPN 登录已失效，请退出原账号后重试。", nil)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var login loginRequest
	if err := b.db.WithContext(r.Context()).Where("request = ?", input.Request).First(&login).Error; err != nil ||
		login.NewAPIID <= 0 || login.ExpiresAt <= time.Now().Unix() ||
		login.UsedAt != 0 || login.AuthorizedAt == 0 ||
		!matchesHash(nonce.Value, login.NonceHash) || !matchesHash(input.Code, login.CodeHash) {
		reply(w, http.StatusForbidden, "login_rejected", "登录请求已过期、已使用或与当前浏览器不符。", nil)
		return
	}
	if ppBrowserID != login.PPanelID {
		reply(w, http.StatusConflict, "browser_account_changed", "VPN 登录账户已改变，请重新发起登录。", nil)
		return
	}
	// Account eligibility is rechecked at redemption, not only at consent.
	if _, err := b.native.Available(login.NewAPIID); err != nil {
		b.fail(w, err)
		return
	}
	if b.login == nil {
		reply(w, http.StatusServiceUnavailable, "login_unavailable", "NewAPI 登录暂时不可用。", nil)
		return
	}
	var ppID int64
	var token string
	err = b.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var binding escrow.Binding
		err := tx.Where("new_api_id = ?", login.NewAPIID).First(&binding).Error
		if err == nil {
			ppID = binding.PPanelID
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var account loginAccount
		err = tx.Where("new_api_id = ?", login.NewAPIID).First(&account).Error
		if err == nil {
			if ppID != 0 && ppID != account.PPanelID {
				return escrow.ErrBindingConflict
			}
			ppID = account.PPanelID
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if ppBrowserID > 0 && ppID != ppBrowserID {
			return escrow.ErrBindingConflict
		}
		existing := ppID
		ppID, token, err = b.login(r.Context(), tx, login.NewAPIID, existing)
		if err != nil {
			return err
		}
		if ppID <= 0 || token == "" || (existing > 0 && ppID != existing) {
			return escrow.ErrBindingConflict
		}
		if account.PPanelID == 0 {
			return tx.Create(&loginAccount{NewAPIID: login.NewAPIID, PPanelID: ppID, CreatedAt: time.Now().Unix()}).Error
		}
		return nil
	})
	if err != nil {
		b.fail(w, err)
		return
	}
	if err := b.coord.Bind(ppID, login.NewAPIID); err != nil {
		b.fail(w, err)
		return
	}
	err = b.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		mode := bridgeMode{PPanelID: ppID, UpdatedAt: time.Now().Unix()}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "ppanel_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"paused", "updated_at"}),
		}).Create(&mode).Error; err != nil {
			return err
		}
		result := tx.Model(&loginRequest{}).Where("request = ? AND used_at = ? AND expires_at > ?",
			login.Request, 0, time.Now().Unix()).Update("used_at", time.Now().Unix())
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return escrow.ErrBindingConflict
		}
		return nil
	})
	if err != nil {
		b.fail(w, err)
		return
	}
	// PPanel's official SPA reads this native JWT cookie. Never expose it in
	// callback URLs, JSON responses, logs, or NewAPI storage.
	writeCookie(w, "Authorization", token, false, 0)
	writeCookie(w, loginNonceCookie, "", true, -1)
	reply(w, http.StatusOK, "", "", map[string]any{"ppanel_id": ppID, "redirect": "/"})
}
