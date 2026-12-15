package bridge

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

type upstreams struct {
	ppanel string
	newapi string
	client *http.Client
}

func newUpstreams(cfg Config) *upstreams {
	return &upstreams{
		ppanel: strings.TrimSuffix(cfg.PPanelUpstream, "/"),
		newapi: strings.TrimSuffix(cfg.NewAPIUpstream, "/"),
		client: &http.Client{
			Timeout:       8 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (u *upstreams) get(ctx context.Context, ppanel bool, path, authorization string, out any) error {
	base := u.newapi
	if ppanel {
		base = u.ppanel
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return errors.New("upstream request failed")
	}
	req.Header.Set("Accept", "application/json")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	response, err := u.client.Do(req)
	if err != nil {
		return errors.New("upstream unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("upstream denied authentication or authority check")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 || common.Unmarshal(data, out) != nil {
		return errors.New("invalid upstream response")
	}
	return nil
}

func authorization(r *http.Request) (string, error) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 || strings.TrimSpace(values[0]) == "" || len(values[0]) > 8192 {
		return "", errors.New("authorization required")
	}
	return values[0], nil
}

func (u *upstreams) ppanelUser(r *http.Request) (int64, error) {
	raw, err := authorization(r)
	if err != nil {
		return 0, err
	}
	var response struct {
		Code int `json:"code"`
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := u.get(r.Context(), true, "/v1/public/user/info", raw, &response); err != nil {
		return 0, err
	}
	if response.Code != 200 || response.Data.ID <= 0 {
		return 0, errors.New("PPanel login required")
	}
	return response.Data.ID, nil
}

func (u *upstreams) newapiUser(r *http.Request) (int, error) {
	raw, err := authorization(r)
	if err != nil || !strings.HasPrefix(raw, "Bearer ") || len(strings.TrimPrefix(raw, "Bearer ")) == 0 {
		return 0, errors.New("请先在浏览器中登录 NewAPI 账户。")
	}
	var self struct {
		Success bool `json:"success"`
		Data    struct {
			ID int `json:"id"`
		} `json:"data"`
	}
	if err := u.get(r.Context(), false, "/api/user/self", raw, &self); err != nil ||
		!self.Success || self.Data.ID <= 0 {
		return 0, errors.New("NewAPI 登录验证失败，请重新登录。")
	}
	var sessions struct {
		Success bool `json:"success"`
		Data    []struct {
			Current     bool   `json:"current"`
			LoginMethod string `json:"login_method"`
		} `json:"data"`
	}
	if err := u.get(r.Context(), false, "/api/user/sessions", raw, &sessions); err != nil || !sessions.Success {
		return 0, errors.New("绑定需要浏览器登录，不能使用 API 密钥。")
	}
	method, count := "", 0
	for _, session := range sessions.Data {
		if session.Current {
			method = session.LoginMethod
			count++
		}
	}
	if count != 1 || method == "" {
		return 0, errors.New("无法确认当前浏览器登录，请重新登录 NewAPI。")
	}
	var twoFA struct {
		Success bool `json:"success"`
		Data    struct {
			Enabled *bool `json:"enabled"`
		} `json:"data"`
	}
	if err := u.get(r.Context(), false, "/api/user/2fa/status", raw, &twoFA); err != nil ||
		!twoFA.Success || twoFA.Data.Enabled == nil {
		return 0, errors.New("无法确认 NewAPI 两步验证状态，请稍后重试。")
	}
	if *twoFA.Data.Enabled && method != "2fa" {
		return 0, errors.New("请使用两步验证重新登录 NewAPI 后再绑定。")
	}
	return self.Data.ID, nil
}

func opaque() (string, error) {
	var data [32]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data[:]), nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func matchesHash(value, hash string) bool {
	return subtle.ConstantTimeCompare([]byte(digest(value)), []byte(hash)) == 1
}

const csrfCookie = "__Host-wallet-csrf"
const nonceCookie = "__Host-wallet-link"

func writeCookie(w http.ResponseWriter, name, value string, httpOnly bool, age int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", Secure: true, HttpOnly: httpOnly,
		SameSite: http.SameSiteLaxMode, MaxAge: age,
	})
}

func csrfOK(r *http.Request, origin string) bool {
	if r.Header.Get("Origin") != origin || len(r.Header.Values("Origin")) != 1 {
		return false
	}
	cookie, err := r.Cookie(csrfCookie)
	header := r.Header.Get("X-Wallet-CSRF")
	return err == nil && len(cookie.Value) == 43 && len(header) == 43 &&
		subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(header)) == 1
}

func originHost(origin string) string {
	u, _ := url.Parse(origin)
	return u.Host
}
