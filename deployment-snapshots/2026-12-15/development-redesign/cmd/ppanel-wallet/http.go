package bridge

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/escrow"
	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/ledger"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

//go:embed assets/*
var assets embed.FS

type linkRequest struct {
	Request      string `gorm:"type:varchar(64);primaryKey"`
	PPanelID     int64  `gorm:"column:ppanel_id;not null;index"`
	NonceHash    string `gorm:"type:char(64);not null"`
	NewAPIID     int    `gorm:"column:new_api_id;not null"`
	CodeHash     string `gorm:"type:char(64);not null"`
	CreatedAt    int64  `gorm:"not null"`
	ExpiresAt    int64  `gorm:"not null;index"`
	AuthorizedAt int64  `gorm:"not null"`
	UsedAt       int64  `gorm:"not null"`
}

func (linkRequest) TableName() string { return "ppanel_wallet_link_requests" }

type bridgeMode struct {
	PPanelID  int64 `gorm:"column:ppanel_id;primaryKey;autoIncrement:false"`
	Paused    bool  `gorm:"not null"`
	UpdatedAt int64 `gorm:"not null"`
}

func (bridgeMode) TableName() string { return "ppanel_wallet_bridge_modes" }

type bridge struct {
	cfg         Config
	db          *gorm.DB
	coord       *escrow.Coordinator
	native      escrow.Native
	remote      *upstreams
	login       LoginProvider
	billingMode BillingModeProvider
	proxy       *httputil.ReverseProxy
	readBalance func(int) (ledger.Balance, error)
	// Serialize worker, pause/resume, binding completion and the entire native
	// checkout round trip. The pinned PG advisory lock owns process exclusion.
	mu sync.Mutex
}

func newBridge(cfg Config, db *gorm.DB, coord *escrow.Coordinator, native escrow.Native, remote *upstreams) (*bridge, error) {
	for _, table := range []any{&linkRequest{}, &bridgeMode{}, &loginRequest{}, &loginAccount{}} {
		if !db.Migrator().HasTable(table) {
			if err := db.Migrator().CreateTable(table); err != nil {
				return nil, err
			}
		}
	}
	target, err := url.Parse(cfg.PPanelUpstream)
	if err != nil {
		return nil, err
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &http.Transport{
		Proxy: nil, ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout: 60 * time.Second, MaxIdleConnsPerHost: 6,
		DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	}
	director := proxy.Director
	proxy.Director = func(r *http.Request) {
		director(r)
		r.Header.Del("Forwarded")
		r.Header.Del("X-Forwarded-For")
		r.Header.Set("X-Forwarded-Host", originHost(cfg.VPNOrigin))
		r.Header.Set("X-Forwarded-Proto", "https")
	}
	proxy.ErrorLog = log.New(io.Discard, "", 0)
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		reply(w, http.StatusBadGateway, "upstream_unavailable", "请求未确认，请先查看订单或钱包状态，勿重复付款。", nil)
	}
	result := &bridge{cfg: cfg, db: db, coord: coord, native: native, remote: remote, proxy: proxy}
	proxy.ModifyResponse = func(response *http.Response) error {
		// Never relay a permissive native CORS policy through this host.
		for key := range response.Header {
			if strings.HasPrefix(strings.ToLower(key), "access-control-") {
				response.Header.Del(key)
			}
		}
		response.Header.Set("Cache-Control", "no-store")
		response.Header.Set("Referrer-Policy", "no-referrer")
		response.Header.Set("Content-Security-Policy", securityPolicy)
		response.Header.Set("X-Frame-Options", "DENY")
		return result.sharedUserInfo(response)
	}
	return result, nil
}

const securityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

func (b *bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", securityPolicy)
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	vpn := r.Host == originHost(b.cfg.VPNOrigin)
	api := r.Host == originHost(b.cfg.NewAPIOrigin)
	if !vpn && !api {
		reply(w, http.StatusMisdirectedRequest, "wrong_host", "访问地址不正确。", nil)
		return
	}
	if vpn && r.Method == http.MethodGet && r.URL.Path == "/wallet/payg" {
		http.Redirect(w, r, "/#/subscribe", http.StatusSeeOther)
		return
	}
	if api && r.Method == http.MethodGet && (r.URL.Path == "/api/user/self" || r.URL.Path == "/api/user/self/balance") {
		b.nativeBalance(w, r)
		return
	}
	if vpn && (strings.HasPrefix(r.URL.Path, "/v1/public/") || strings.HasPrefix(r.URL.Path, "/v2/public/")) {
		b.proxyPublic(w, r)
		return
	}
	if r.Method == http.MethodGet && ((vpn && (r.URL.Path == "/wallet" || r.URL.Path == "/wallet/login")) || (api && r.URL.Path == "/vpn-connect")) {
		token, err := opaque()
		if err != nil {
			b.fail(w, err)
			return
		}
		// Reuse the host-only CSRF cookie so two open tabs do not invalidate
		// each other's in-memory request headers.
		if existing, err := r.Cookie(csrfCookie); err == nil && len(existing.Value) == 43 {
			token = existing.Value
		}
		writeCookie(w, csrfCookie, token, false, 3600)
		name := "wallet.html"
		if api {
			name = "connect.html"
		} else if r.URL.Path == "/wallet/login" {
			name = "login.html"
		}
		b.asset(w, name)
		return
	}
	prefix := "/wallet/assets/"
	if api {
		prefix = "/vpn-connect/assets/"
	}
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, prefix) {
		name := strings.TrimPrefix(r.URL.Path, prefix)
		if name == "app.css" || name == "wallet.js" || name == "connect.js" || name == "login.js" || name == "nav.js" || name == "logo.png" {
			b.asset(w, name)
			return
		}
	}
	if vpn && r.Method == http.MethodGet && r.URL.Path == "/wallet/api/status" {
		b.walletStatus(w, r)
		return
	}
	if vpn && r.Method == http.MethodGet && r.URL.Path == "/wallet/api/history" {
		b.walletHistory(w, r)
		return
	}
	if vpn && r.Method == http.MethodGet && r.URL.Path == "/wallet/api/payg" {
		b.paygInfo(w, r)
		return
	}
	if api && r.Method == http.MethodGet && r.URL.Path == "/vpn-connect/request" {
		b.pendingRequest(w, r)
		return
	}
	if r.Method != http.MethodPost {
		reply(w, http.StatusNotFound, "not_found", "页面不存在。", nil)
		return
	}
	origin := b.cfg.VPNOrigin
	if api {
		origin = b.cfg.NewAPIOrigin
	}
	if !csrfOK(r, origin) {
		reply(w, http.StatusForbidden, "csrf_rejected", "安全验证已失效，请刷新页面后重试。", nil)
		return
	}
	if api && r.URL.Path == "/vpn-connect/authorize" {
		b.authorizeLink(w, r)
		return
	}
	if !vpn {
		reply(w, http.StatusNotFound, "not_found", "页面不存在。", nil)
		return
	}
	switch r.URL.Path {
	case "/wallet/api/login/start":
		b.startLogin(w, r)
	case "/wallet/api/login/complete":
		b.completeLogin(w, r)
	case "/wallet/api/link/start":
		b.startLink(w, r)
	case "/wallet/api/link/complete":
		b.completeLink(w, r)
	case "/wallet/api/release":
		b.setPaused(w, r, true)
	case "/wallet/api/resume":
		b.setPaused(w, r, false)
	case "/wallet/api/billing-mode":
		b.setBillingMode(w, r)
	default:
		reply(w, http.StatusNotFound, "not_found", "页面不存在。", nil)
	}
}

func (b *bridge) asset(w http.ResponseWriter, name string) {
	data, err := assets.ReadFile("assets/" + name)
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	switch path.Ext(name) {
	case ".html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	}
	_, _ = w.Write(data)
}

func decodeBody(r *http.Request, out any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return errors.New("JSON required")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, 65537))
	if err != nil || len(data) > 65536 || common.Unmarshal(data, out) != nil {
		return errors.New("invalid JSON body")
	}
	return nil
}

func reply(w http.ResponseWriter, status int, code, message string, data any) {
	payload, err := common.Marshal(map[string]any{
		"success": status >= 200 && status < 300, "code": code, "message": message, "data": data,
	})
	if err != nil {
		http.Error(w, "response unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}

func (b *bridge) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, escrow.ErrNotBound):
		reply(w, http.StatusNotFound, "not_bound", "尚未绑定 NewAPI 钱包。", nil)
	case errors.Is(err, escrow.ErrWalletConflict), errors.Is(err, escrow.ErrBindingConflict),
		errors.Is(err, ledger.ErrConflict), errors.Is(err, ledger.ErrReconciliationRequired):
		reply(w, http.StatusConflict, "reconciliation_required", "钱包存在账目异常，记录已保留。请联系管理员核对后再使用。", nil)
	case errors.Is(err, ledger.ErrInsufficientQuota):
		reply(w, http.StatusPaymentRequired, "insufficient_quota", "NewAPI 余额不足，请充值后重试；原操作记录已保留。", nil)
	case errors.Is(err, ledger.ErrAccountUnavailable):
		reply(w, http.StatusForbidden, "account_unavailable", "NewAPI 账户当前不可用，原操作记录已保留。", nil)
	case errors.Is(err, escrow.ErrInvalidInput), errors.Is(err, ledger.ErrInvalidInput):
		reply(w, http.StatusBadRequest, "invalid_input", "钱包请求参数不正确。", nil)
	default:
		reply(w, http.StatusServiceUnavailable, "operation_pending", "操作结果尚未确认，记录已保留并将自动核对；请勿重复付款。", nil)
	}
}

func (b *bridge) ppanelIdentity(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := b.remote.ppanelUser(r)
	if err != nil {
		reply(w, http.StatusUnauthorized, "ppanel_login_required", "请重新登录 VPN 账户。", nil)
		return 0, false
	}
	return id, true
}

func (b *bridge) startLink(w http.ResponseWriter, r *http.Request) {
	id, ok := b.ppanelIdentity(w, r)
	if !ok {
		return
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
	link := linkRequest{Request: request, PPanelID: id, NonceHash: digest(nonce), CreatedAt: now, ExpiresAt: now + 600}
	if err := b.db.WithContext(r.Context()).Create(&link).Error; err != nil {
		b.fail(w, err)
		return
	}
	writeCookie(w, nonceCookie, nonce, true, 600)
	reply(w, http.StatusOK, "", "", map[string]any{
		"authorize_url": b.cfg.NewAPIOrigin + "/vpn-connect?request=" + url.QueryEscape(request),
	})
}

func (b *bridge) pendingRequest(w http.ResponseWriter, r *http.Request) {
	request := r.URL.Query().Get("request")
	var link linkRequest
	if len(request) != 43 || b.db.WithContext(r.Context()).
		Where("request = ? AND expires_at > ? AND used_at = ? AND authorized_at = ?", request, time.Now().Unix(), 0, 0).
		First(&link).Error != nil {
		var login loginRequest
		if len(request) == 43 && b.db.WithContext(r.Context()).
			Where("request = ? AND expires_at > ? AND used_at = ? AND authorized_at = ?", request, time.Now().Unix(), 0, 0).
			First(&login).Error == nil {
			reply(w, http.StatusOK, "", "", map[string]any{"kind": "login", "ppanel_id": login.PPanelID})
			return
		}
		reply(w, http.StatusGone, "link_expired", "绑定请求已过期，请从 VPN 共享钱包页面重新发起。", nil)
		return
	}
	reply(w, http.StatusOK, "", "", map[string]any{"kind": "link", "ppanel_id": link.PPanelID})
}

func (b *bridge) authorizeLink(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Request string `json:"request"`
	}
	if decodeBody(r, &input) != nil || len(input.Request) != 43 {
		reply(w, http.StatusBadRequest, "invalid_request", "绑定请求不正确，请重新发起。", nil)
		return
	}
	id, err := b.remote.newapiUser(r)
	if err != nil {
		// These are fixed verification messages, never upstream content.
		reply(w, http.StatusUnauthorized, "browser_login_required", err.Error(), nil)
		return
	}
	code, err := opaque()
	if err != nil {
		b.fail(w, err)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	result := b.db.WithContext(r.Context()).Model(&linkRequest{}).
		Where("request = ? AND expires_at > ? AND used_at = ? AND authorized_at = ? AND new_api_id = ?",
			input.Request, time.Now().Unix(), 0, 0, 0).
		Updates(map[string]any{"new_api_id": id, "code_hash": digest(code), "authorized_at": time.Now().Unix()})
	if result.Error != nil {
		b.fail(w, result.Error)
		return
	}
	if result.RowsAffected != 1 {
		result = b.db.WithContext(r.Context()).Model(&loginRequest{}).
			Where("request = ? AND expires_at > ? AND used_at = ? AND authorized_at = ? AND new_api_id = ?",
				input.Request, time.Now().Unix(), 0, 0, 0).
			Updates(map[string]any{"new_api_id": id, "code_hash": digest(code), "authorized_at": time.Now().Unix()})
		if result.Error != nil {
			b.fail(w, result.Error)
			return
		}
		if result.RowsAffected == 1 {
			reply(w, http.StatusOK, "", "", map[string]any{
				"return_url": b.cfg.VPNOrigin + "/wallet/login?request=" + url.QueryEscape(input.Request) + "&code=" + url.QueryEscape(code),
			})
			return
		}
		reply(w, http.StatusGone, "link_consumed", "此绑定请求已过期或已授权，请返回 VPN 钱包查看。", nil)
		return
	}
	reply(w, http.StatusOK, "", "", map[string]any{
		"return_url": b.cfg.VPNOrigin + "/wallet?request=" + url.QueryEscape(input.Request) + "&code=" + url.QueryEscape(code),
	})
}

func (b *bridge) completeLink(w http.ResponseWriter, r *http.Request) {
	ppID, ok := b.ppanelIdentity(w, r)
	if !ok {
		return
	}
	var input struct {
		Request string `json:"request"`
		Code    string `json:"code"`
	}
	nonce, cookieErr := r.Cookie(nonceCookie)
	if decodeBody(r, &input) != nil || len(input.Request) != 43 || len(input.Code) != 43 ||
		cookieErr != nil || len(nonce.Value) != 43 {
		reply(w, http.StatusForbidden, "link_rejected", "绑定验证失败，请在当前浏览器中重新发起。", nil)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var link linkRequest
	if err := b.db.WithContext(r.Context()).Where("request = ?", input.Request).First(&link).Error; err != nil ||
		link.PPanelID != ppID || link.NewAPIID <= 0 || link.ExpiresAt <= time.Now().Unix() ||
		link.UsedAt != 0 || link.AuthorizedAt == 0 ||
		!matchesHash(nonce.Value, link.NonceHash) || !matchesHash(input.Code, link.CodeHash) {
		reply(w, http.StatusForbidden, "link_rejected", "绑定请求已过期、已使用或与当前登录账户不符。", nil)
		return
	}
	if err := b.coord.Bind(ppID, link.NewAPIID); err != nil {
		b.fail(w, err)
		return
	}
	// Bind is independently idempotent. If this metadata commit fails after
	// Bind commits, the same nonce/code can finish without changing ownership.
	err := b.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		mode := bridgeMode{PPanelID: ppID, UpdatedAt: time.Now().Unix()}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&mode).Error; err != nil {
			return err
		}
		result := tx.Model(&linkRequest{}).Where("request = ? AND used_at = ?", link.Request, 0).
			Update("used_at", time.Now().Unix())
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
	writeCookie(w, nonceCookie, "", true, -1)
	reply(w, http.StatusOK, "", "", map[string]any{"ppanel_id": ppID, "newapi_id": link.NewAPIID})
}

func (b *bridge) paused(ppID int64) (bool, error) {
	var mode bridgeMode
	err := b.db.Where("ppanel_id = ?", ppID).First(&mode).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return true, nil
	}
	return mode.Paused, err
}

func (b *bridge) setPaused(w http.ResponseWriter, r *http.Request, paused bool) {
	id, ok := b.ppanelIdentity(w, r)
	if !ok {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.coord.Status(id); err != nil {
		b.fail(w, err)
		return
	}
	mode := bridgeMode{PPanelID: id, Paused: paused, UpdatedAt: time.Now().Unix()}
	if err := b.db.WithContext(r.Context()).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "ppanel_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"paused", "updated_at"}),
	}).Create(&mode).Error; err != nil {
		b.fail(w, err)
		return
	}
	var err error
	if paused {
		err = b.coord.Release(id)
	} else {
		err = b.coord.Ensure(id, 1)
	}
	if err != nil {
		b.fail(w, err)
		return
	}
	reply(w, http.StatusOK, "", "", map[string]any{"paused": paused})
}

func (b *bridge) walletStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := b.ppanelIdentity(w, r)
	if !ok {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	state, err := b.coord.Status(id)
	if errors.Is(err, escrow.ErrNotBound) {
		reply(w, http.StatusOK, "", "", map[string]any{"bound": false, "ppanel_id": id})
		return
	}
	if err != nil {
		b.fail(w, err)
		return
	}
	paused, err := b.paused(id)
	if err != nil {
		b.fail(w, err)
		return
	}
	available, err := b.native.Available(state.NewAPIID)
	if err != nil {
		b.fail(w, err)
		return
	}
	var balance *model.WalletBalance
	if b.readBalance != nil {
		value, balanceErr := b.accountBalance(id)
		if balanceErr == nil {
			balance = &value
		}
	}
	reply(w, http.StatusOK, "", "", map[string]any{
		"bound": true, "ppanel_id": id, "paused": paused, "escrow": state,
		"native_available_quota": available, "native_available_cny": quotaCNY(available),
		"local_available_cny": fenCNY(state.Balance), "held_cny": fenCNY(state.HeldMinor),
		"newapi_origin": b.cfg.NewAPIOrigin,
		"balance":       balance,
	})
}

type paygEntry struct {
	ID              int64     `json:"id"`
	UserID          int64     `json:"-"`
	SubscriptionID  int64     `json:"subscription_id"`
	UploadDelta     int64     `json:"upload_delta"`
	DownloadDelta   int64     `json:"download_delta"`
	WalletBytes     int64     `json:"wallet_bytes"`
	PackageBytes    int64     `json:"package_bytes"`
	UncoveredBytes  int64     `json:"uncovered_bytes"`
	BillingMode     string    `json:"billing_mode"`
	RateMinorPerGib int64     `json:"rate_minor_per_gib"`
	ChargedMinor    int64     `json:"charged_minor"`
	BalanceAfter    int64     `json:"balance_after"`
	CreatedAt       time.Time `json:"created_at"`
}

func (paygEntry) TableName() string { return "payg_ledger" }

func (b *bridge) walletHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := b.ppanelIdentity(w, r)
	if !ok {
		return
	}
	pageNo, err := strconv.Atoi(r.URL.Query().Get("page"))
	if r.URL.Query().Get("page") == "" {
		pageNo, err = 0, nil
	}
	if err != nil || pageNo < 0 || pageNo > 2000 {
		reply(w, http.StatusBadRequest, "invalid_page", "记录页码不正确。", nil)
		return
	}
	var leases []escrow.LeaseAudit
	var usage []paygEntry
	db := b.db.WithContext(r.Context())
	if err := db.Where("ppanel_id = ?", id).Order("created_at DESC").Order("request_id DESC").
		Offset(pageNo * 50).Limit(50).Find(&leases).Error; err != nil {
		b.fail(w, err)
		return
	}
	// Native PAYG tables are read-only here; only PPanel owns their schema.
	// A missing table is reported rather than silently showing empty history.
	if err := db.Where("user_id = ?", id).Order("id DESC").Offset(pageNo * 50).Limit(50).Find(&usage).Error; err != nil {
		reply(w, http.StatusServiceUnavailable, "history_unavailable", "VPN 消费记录暂时不可用，请稍后刷新。", nil)
		return
	}
	reply(w, http.StatusOK, "", "", map[string]any{
		"page": pageNo, "has_more": len(leases) == 50 || len(usage) == 50,
		"leases": leases, "payg": usage,
	})
}

func quotaCNY(value int64) string {
	sign := ""
	if value < 0 {
		sign = "-"
	}
	whole, fraction := value/500000, value%500000
	if whole < 0 {
		whole = -whole
	}
	if fraction < 0 {
		fraction = -fraction
	}
	return fmt.Sprintf("%s%d.%06d", sign, whole, fraction*2)
}

func fenCNY(value int64) string {
	sign := ""
	if value < 0 {
		sign = "-"
	}
	whole, fraction := value/100, value%100
	if whole < 0 {
		whole = -whole
	}
	if fraction < 0 {
		fraction = -fraction
	}
	return fmt.Sprintf("%s%d.%02d", sign, whole, fraction)
}

func (b *bridge) recoverWallets(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var bindings []escrow.Binding
	if err := b.db.WithContext(ctx).Order("ppanel_id").Find(&bindings).Error; err != nil {
		log.Print("bridge recovery metadata unavailable")
		return
	}
	for _, binding := range bindings {
		if ctx.Err() != nil {
			return
		}
		paused, err := b.paused(binding.PPanelID)
		if err != nil {
			continue
		}
		state, err := b.coord.Status(binding.PPanelID)
		if err != nil {
			continue
		}
		if paused {
			if state.Phase != escrow.PhaseIdle {
				err = b.coord.Release(state.PPanelID)
			}
		} else if state.Phase == escrow.PhaseReserving || state.Phase == escrow.PhaseSettling ||
			state.LastError != "" {
			// Recover the immutable pending payload before choosing a new target.
			err = b.coord.Ensure(state.PPanelID, 1)
		} else if state.Balance < 20 {
			available, availableErr := b.native.Available(state.NewAPIID)
			if availableErr != nil || available < escrow.QuotaPerFen {
				continue
			}
			target := int64(1)
			if available >= 20*escrow.QuotaPerFen {
				target = 20
			}
			err = b.coord.Ensure(state.PPanelID, target)
		}
		if err != nil {
			// Do not log upstream bodies, URL queries, DSNs or credentials.
			log.Printf("bridge wallet %d remains pending reconciliation or recovery", state.PPanelID)
		}
	}
}

type checkoutOrder struct {
	OrderNo    string `gorm:"column:order_no"`
	UserID     int64  `gorm:"column:user_id"`
	Amount     int64
	Status     int
	Type       int
	PaymentID  int64 `gorm:"column:payment_id"`
	Method     string
	GiftAmount int64
}

func (checkoutOrder) TableName() string { return "order" }

func (b *bridge) proxyPublic(w http.ResponseWriter, r *http.Request) {
	route := strings.TrimSuffix(path.Clean(r.URL.Path), "/")
	v1 := route == "/v1/public/portal/order/checkout"
	v2 := strings.HasPrefix(route, "/v2/public/orders/") && strings.HasSuffix(route, "/checkout")
	combined := route == "/v2/public/orders"
	blocked := route == "/v1/public/order/recharge" || route == "/v1/public/user/commission_withdraw" ||
		route == "/v1/public/user/unsubscribe" || route == "/v1/public/user/unsubscribe/pre"
	if r.Method != http.MethodPost || (!v1 && !v2 && !combined && !blocked) {
		b.proxy.ServeHTTP(w, r)
		return
	}
	var input struct {
		OrderNo       string `json:"orderNo"`
		CheckoutToken string `json:"checkout_token,omitempty"`
		ReturnURL     string `json:"returnUrl,omitempty"`
	}
	var canonical []byte
	var err error
	if v1 {
		if decodeBody(r, &input) != nil {
			reply(w, http.StatusBadRequest, "invalid_checkout", "付款请求格式不正确。", nil)
			return
		}
		canonical, err = common.Marshal(input)
	} else if v2 {
		input.OrderNo = strings.TrimSuffix(strings.TrimPrefix(route, "/v2/public/orders/"), "/checkout")
		if strings.Contains(input.OrderNo, "/") {
			reply(w, http.StatusBadRequest, "invalid_order", "订单编号不正确。", nil)
			return
		}
		var v2Input struct {
			CheckoutToken string `json:"checkout_token,omitempty"`
			ReturnURL     string `json:"return_url,omitempty"`
		}
		if decodeBody(r, &v2Input) != nil {
			reply(w, http.StatusBadRequest, "invalid_checkout", "付款请求格式不正确。", nil)
			return
		}
		canonical, err = common.Marshal(v2Input)
	} else if combined {
		// Canonicalize the actual V2 contract so duplicate/case-variant JSON
		// payment selectors cannot be interpreted differently by the native
		// decoder after the unauthenticated balance check.
		var create struct {
			Type            string `json:"type"`
			PaymentID       int64  `json:"payment_id"`
			SubscribeID     int64  `json:"subscribe_id,omitempty"`
			UserSubscribeID int64  `json:"user_subscribe_id,omitempty"`
			Quantity        int64  `json:"quantity,omitempty"`
			Coupon          string `json:"coupon,omitempty"`
			Amount          int64  `json:"amount,omitempty"`
			ReturnURL       string `json:"return_url,omitempty"`
			Guest           any    `json:"guest,omitempty"`
		}
		if decodeBody(r, &create) != nil {
			reply(w, http.StatusBadRequest, "invalid_checkout", "付款请求格式不正确。", nil)
			return
		}
		if create.PaymentID == -1 && r.Header.Get("Authorization") == "" {
			reply(w, http.StatusUnauthorized, "ppanel_login_required", "余额付款需要先登录 VPN 账户。", nil)
			return
		}
		canonical, err = common.Marshal(create)
	}
	if err != nil || ((v1 || v2) && (input.OrderNo == "" || len(input.OrderNo) > 255)) {
		reply(w, http.StatusBadRequest, "invalid_order", "订单编号不正确。", nil)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var order checkoutOrder
	ownerBound := false
	if v1 || v2 {
		err = b.db.WithContext(r.Context()).Where("order_no = ?", input.OrderNo).First(&order).Error
		if err != nil {
			reply(w, http.StatusConflict, "order_not_payable", "请先创建订单，再使用共享钱包付款。", nil)
			return
		}
		if order.UserID > 0 {
			var owner escrow.Binding
			err := b.db.WithContext(r.Context()).Where("ppanel_id = ?", order.UserID).First(&owner).Error
			ownerBound = err == nil
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				b.fail(w, err)
				return
			}
		}
		// The native checkout DTOs cannot change an order's payment method.
		// Strip unknown selectors and query fields before any pass-through.
		r.URL.Path, r.URL.RawPath, r.URL.RawQuery, r.URL.ForceQuery = route, "", "", false
	}
	if canonical != nil {
		r.Body = io.NopCloser(bytes.NewReader(canonical))
		r.ContentLength = int64(len(canonical))
		r.Header.Set("Content-Type", "application/json")
	}
	if r.Header.Get("Authorization") == "" {
		// Optional native auth can accept guest/order sessions. Absence of a
		// bearer is NOT evidence that the owner is unbound.
		if blocked || ((v1 || v2) && (order.Method == "balance" || order.PaymentID == -1)) {
			reply(w, http.StatusUnauthorized, "ppanel_login_required", "余额付款需要先登录 VPN 账户。", nil)
			return
		}
		if ownerBound {
			reply(w, http.StatusUnauthorized, "ppanel_login_required", "共享钱包订单需要先登录对应的 VPN 账户。", nil)
			return
		}
		b.proxy.ServeHTTP(w, r)
		return
	}
	id, ok := b.ppanelIdentity(w, r)
	if !ok {
		return
	}
	// V2 authorizes guest capabilities even for a different signed-in user.
	// An unbound caller must not bypass the order owner's bridge policy.
	if ownerBound && order.UserID != id {
		reply(w, http.StatusForbidden, "order_owner_required", "请登录订单所属的 VPN 账户后付款。", nil)
		return
	}
	state, err := b.coord.Status(id)
	if errors.Is(err, escrow.ErrNotBound) {
		b.proxy.ServeHTTP(w, r)
		return
	}
	if err != nil {
		b.fail(w, err)
		return
	}
	// Storefront requests carry explicit Authorization but do not know the
	// bridge CSRF header. Require the exact VPN origin for bound finances.
	if r.Header.Get("Origin") != b.cfg.VPNOrigin || len(r.Header.Values("Origin")) != 1 {
		reply(w, http.StatusForbidden, "origin_rejected", "请从 VPN 网站内发起付款。", nil)
		return
	}
	if blocked || combined {
		reply(w, http.StatusConflict, "native_wallet_disabled", "此账户已使用 NewAPI 共享钱包，不支持独立充值、佣金转入或 V2 合并付款。请先创建订单后付款。", nil)
		return
	}
	paused, err := b.paused(id)
	if err != nil {
		b.fail(w, err)
		return
	}
	if paused {
		reply(w, http.StatusConflict, "bridge_paused", "共享钱包已暂停，请先恢复后再付款。", nil)
		return
	}
	if order.UserID != id || order.Status != 1 || order.Type == 4 ||
		order.PaymentID != -1 || order.Method != "balance" || order.GiftAmount != 0 ||
		order.Amount < 0 || order.Amount > escrow.MaxTargetFen || state.GiftAmount != 0 || state.Balance < 0 {
		reply(w, http.StatusConflict, "order_not_payable", "此订单不符合共享钱包付款条件，请核对订单归属、状态及支付方式。", nil)
		return
	}
	if order.Amount > 0 {
		if err := b.coord.Ensure(id, order.Amount); err != nil {
			b.fail(w, err)
			return
		}
	}
	b.proxy.ServeHTTP(w, r)
}
