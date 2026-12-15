package bridge

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// These are read-only projections. Native PPanel owns these tables and all
// accounting; the page never uses a displayed balance as spendable local credit.
type paygMapping struct {
	UserID          int64
	SubscriptionID  int64
	RateMinorPerGib int64
}

func (paygMapping) TableName() string { return "payg_subscriptions" }

type paygPlan struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Nodes       string `json:"-"`
	NodeTags    string `json:"-"`
	SpeedLimit  int64  `json:"speed_limit"`
	DeviceLimit int64  `json:"device_limit"`
}

func (paygPlan) TableName() string { return "subscribe" }

type paygNode struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Port     uint16 `json:"port"`
	Enabled  bool   `json:"enabled"`
	Tags     string `json:"-"`
}

func (paygNode) TableName() string { return "nodes" }

type paygPeriod struct {
	StartTime  string  `json:"start_time"`
	EndTime    string  `json:"end_time"`
	Multiplier float64 `json:"multiplier"`
}

func (b *bridge) paygInfo(w http.ResponseWriter, r *http.Request) {
	id, ok := b.ppanelIdentity(w, r)
	if !ok {
		return
	}
	planID, planErr := strconv.ParseInt(os.Getenv("PPANEL_PAYG_PLAN_ID"), 10, 64)
	rate, rateErr := strconv.ParseInt(os.Getenv("PPANEL_PAYG_RATE_MINOR_PER_GIB"), 10, 64)
	if planErr != nil || rateErr != nil || planID <= 0 || rate <= 0 {
		reply(w, 503, "policy_unavailable", "暂时无法确认计费规则，请稍后刷新。", nil)
		return
	}
	db := b.db.WithContext(r.Context())
	var account struct{ Mode string }
	account.Mode = "subscription"
	var mapping paygMapping
	err := db.Where("user_id = ?", id).First(&mapping).Error
	enrolled := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		b.fail(w, err)
		return
	}
	if enrolled {
		if err := db.Table("payg_accounts").Select("mode").Where("user_id = ?", id).Take(&account).Error; err != nil {
			b.fail(w, err)
			return
		}
		// An existing account's persisted rate, not the new-account default.
		rate = mapping.RateMinorPerGib
		var subscription struct{ SubscribeID int64 }
		if err := db.Table("user_subscribe").Select("subscribe_id").
			Where("id = ? AND user_id = ?", mapping.SubscriptionID, id).Take(&subscription).Error; err != nil {
			b.fail(w, err)
			return
		}
		planID = subscription.SubscribeID
	}
	var plan paygPlan
	if rate <= 0 {
		b.fail(w, errors.New("invalid persisted PAYG rate"))
		return
	}
	if err := db.First(&plan, planID).Error; err != nil {
		b.fail(w, err)
		return
	}
	nodeIDs := map[int64]bool{}
	for _, raw := range strings.Split(plan.Nodes, ",") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || value <= 0 {
			b.fail(w, errors.New("invalid native node scope"))
			return
		}
		nodeIDs[value] = true
	}
	tags := map[string]bool{}
	for _, tag := range strings.Split(plan.NodeTags, ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			tags[tag] = true
		}
	}
	nodes := []paygNode{}
	if len(nodeIDs)+len(tags) > 0 {
		var candidates []paygNode
		if err := db.Select("id", "name", "protocol", "address", "port", "enabled", "tags").
			Order("sort ASC").Order("id ASC").Find(&candidates).Error; err != nil {
			b.fail(w, err)
			return
		}
		for _, node := range candidates {
			matches := nodeIDs[node.ID]
			for _, tag := range strings.Split(node.Tags, ",") {
				matches = matches || tags[strings.TrimSpace(tag)]
			}
			if matches {
				nodes = append(nodes, node)
			}
		}
	}
	var config struct{ Value string }
	if err := db.Table("system").Select("value").
		Where(map[string]any{"category": "server", "key": "NodeMultiplierConfig"}).Find(&config).Error; err != nil {
		b.fail(w, err)
		return
	}
	periods := []paygPeriod{}
	if config.Value != "" && common.Unmarshal([]byte(config.Value), &periods) != nil {
		b.fail(w, errors.New("invalid native multiplier periods"))
		return
	}
	// Native SPA clients obtain the same host-only CSRF token without opening
	// a standalone bridge page. Preserve it across simultaneous tabs.
	if cookie, err := r.Cookie(csrfCookie); err != nil || len(cookie.Value) != 43 {
		token, err := opaque()
		if err != nil {
			b.fail(w, err)
			return
		}
		writeCookie(w, csrfCookie, token, false, 3600)
	}
	reply(w, 200, "", "", map[string]any{
		"enrolled": enrolled, "rate_minor_per_gib": rate, "gib_bytes": int64(1 << 30),
		"plan": plan, "nodes": nodes, "multiplier_periods": periods,
		"mode": account.Mode, "subscription_id": mapping.SubscriptionID,
	})
}

func (b *bridge) setBillingMode(w http.ResponseWriter, r *http.Request) {
	id, ok := b.ppanelIdentity(w, r)
	if !ok {
		return
	}
	var request struct {
		Mode string `json:"mode"`
	}
	if decodeBody(r, &request) != nil || (request.Mode != "payg" && request.Mode != "subscription") {
		reply(w, 400, "invalid_mode", "请选择有效的计费方式。", nil)
		return
	}
	if b.billingMode == nil {
		reply(w, 503, "mode_unavailable", "计费方式暂时无法切换。", nil)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var afterCommit func() error
	err := b.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var err error
		afterCommit, err = b.billingMode(r.Context(), tx, id, request.Mode)
		return err
	})
	if err != nil {
		b.fail(w, err)
		return
	}
	if afterCommit != nil {
		if err := afterCommit(); err != nil {
			reply(w, 503, "mode_refresh_pending", "计费方式已保存，节点状态刷新未确认，请刷新查看，勿重复提交。", nil)
			return
		}
	}
	reply(w, 200, "", "", map[string]any{"mode": request.Mode})
}
