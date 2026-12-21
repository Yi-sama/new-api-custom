package service

import (
	"errors"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// FundingSource — 资金来源接口（钱包 or 订阅）
// ---------------------------------------------------------------------------

// FundingSource 抽象了预扣费的资金来源。
type FundingSource interface {
	// Source 返回资金来源标识："wallet" 或 "subscription"
	Source() string
	// PreConsume 从该资金来源预扣 amount 额度
	PreConsume(amount int) error
	// Settle 根据差额调整资金来源（正数补扣，负数退还）
	Settle(delta int) error
	// Refund 退还所有预扣费
	Refund() error
}

// ---------------------------------------------------------------------------
// WalletFunding — 钱包资金来源实现
// ---------------------------------------------------------------------------

// ErrInsufficientWalletQuota 钱包原子预扣失败（余额不足），未发生任何扣减。
// BillingSession 据此映射为 ErrorCodeInsufficientUserQuota，
// 使 wallet_first 等计费偏好可以回退到订阅。
var ErrInsufficientWalletQuota = errors.New("wallet quota insufficient")

type WalletFunding struct {
	requestId string
	userId    int
	consumed  int // 实际预扣的用户额度
}

func (w *WalletFunding) Source() string { return BillingSourceWallet }

func (w *WalletFunding) PreConsume(amount int) error {
	if amount <= 0 {
		return nil
	}
	if w.requestId == "" {
		// Legacy sessions without a hold settle and refund directly.
		reserved, err := model.TryReserveUserQuota(w.userId, amount)
		if err != nil {
			return err
		}
		if !reserved {
			return ErrInsufficientWalletQuota
		}
		w.consumed += amount
		return nil
	}
	if w.consumed > 0 {
		return w.increaseBeforeSubmit(amount)
	}
	reserved, err := model.PreConsumeWalletQuota(w.requestId, w.userId, amount)
	if err != nil {
		return err
	}
	if !reserved {
		return ErrInsufficientWalletQuota
	}
	w.consumed = amount
	return nil
}

// A retry extends the existing request's hold. Unlike an adjustment after
// delivery, it cannot incur debt. Both writes must succeed or neither does.
func (w *WalletFunding) increaseBeforeSubmit(delta int) error {
	if delta <= 0 || delta > common.MaxWalletQuota-w.consumed {
		return errors.New("invalid wallet pre-consume adjustment")
	}
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		debit := tx.Model(&model.User{}).
			Where("id = ? AND status = ? AND quota >= ?", w.userId, common.UserStatusEnabled, delta).
			Update("quota", gorm.Expr("quota - ?", delta))
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected != 1 {
			return ErrInsufficientWalletQuota
		}
		hold := tx.Model(&model.WalletPreConsumeRecord{}).
			Where("request_id = ? AND user_id = ? AND status = ? AND quota = ?", w.requestId, w.userId, "pending", w.consumed).
			Updates(map[string]any{"quota": w.consumed + delta, "updated_at": common.GetTimestamp()})
		if hold.Error != nil {
			return hold.Error
		}
		if hold.RowsAffected != 1 {
			return errors.New("wallet pre-consume request conflict")
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.consumed += delta
	return nil
}

func (w *WalletFunding) Settle(delta int) error {
	if w.requestId != "" && w.consumed > 0 {
		return model.SettleWalletPreConsume(w.requestId, w.userId, w.consumed+delta)
	}
	if delta == 0 {
		return nil
	}
	if delta > 0 {
		return model.DecreaseUserQuota(w.userId, delta, false)
	}
	return model.IncreaseUserQuota(w.userId, -delta, false)
}

func (w *WalletFunding) Refund() error {
	if w.consumed <= 0 {
		return nil
	}
	if w.requestId != "" {
		return model.RefundWalletPreConsume(w.requestId, w.userId)
	}
	// IncreaseUserQuota 是 quota += N 的非幂等操作，不能重试，否则会多退额度。
	// 订阅的 RefundSubscriptionPreConsume 有 requestId 幂等保护所以可以重试。
	return model.IncreaseUserQuota(w.userId, w.consumed, false)
}

// ---------------------------------------------------------------------------
// SubscriptionFunding — 订阅资金来源实现
// ---------------------------------------------------------------------------

type SubscriptionFunding struct {
	requestId      string
	userId         int
	modelName      string
	amount         int64 // 预扣的订阅额度（subConsume）
	subscriptionId int
	preConsumed    int64
	walletConsumed int64
	allowWallet    bool
	initialized    bool
	allocations    []model.SubscriptionChargeAllocation
	// 以下字段在 PreConsume 成功后填充，供 RelayInfo 同步使用
	AmountTotal     int64
	AmountUsedAfter int64
	PlanId          int
	PlanTitle       string
}

func (s *SubscriptionFunding) Source() string {
	if s.initialized && s.subscriptionId == 0 {
		return BillingSourceWallet
	}
	return BillingSourceSubscription
}

func (s *SubscriptionFunding) PreConsume(_ int) error {
	// amount 参数被忽略，使用内部 s.amount（已在构造时根据 preConsumedQuota 计算）
	res, err := model.PreConsumeUserSubscriptionWithWallet(s.requestId, s.userId, s.modelName, 0, s.amount, s.allowWallet)
	if err != nil {
		return err
	}
	s.applyReservation(res)
	return nil
}

func (s *SubscriptionFunding) applyReservation(res *model.SubscriptionPreConsumeResult) {
	s.subscriptionId = res.UserSubscriptionId
	s.preConsumed = res.PreConsumed
	s.walletConsumed = res.WalletConsumed
	s.initialized = true
	s.allocations = res.Allocations
	s.AmountTotal = res.AmountTotal
	s.AmountUsedAfter = res.AmountUsedAfter
	s.PlanId, s.PlanTitle = 0, ""
	var titles []string
	for _, allocation := range res.Allocations {
		if allocation.UserSubscriptionId <= 0 || allocation.Amount <= 0 {
			continue
		}
		if plan, err := model.GetSubscriptionPlanInfoByUserSubscriptionId(allocation.UserSubscriptionId); err == nil && plan != nil {
			if s.PlanId == 0 {
				s.PlanId = plan.PlanId
			}
			titles = append(titles, plan.PlanTitle)
		}
	}
	s.PlanTitle = strings.Join(titles, " + ")
}

func (s *SubscriptionFunding) Settle(delta int) error {
	_, err := s.resize(int(s.preConsumed)+delta, s.allowWallet, true)
	return err
}

func (s *SubscriptionFunding) resize(amount int, allowWallet, settling bool) (FundingSource, error) {
	res, err := model.ResizeSubscriptionPreConsume(s.requestId, s.userId, int64(amount), allowWallet, settling)
	if err != nil {
		return nil, err
	}
	s.applyReservation(res)
	return s, nil
}

func (s *SubscriptionFunding) Refund() error {
	if s.preConsumed <= 0 {
		return nil
	}
	return refundWithRetry(func() error {
		return model.RefundSubscriptionPreConsume(s.requestId)
	})
}

// refundWithRetry 尝试多次执行退款操作以提高成功率，只能用于基于事务的退款函数！！！！！！
// try to refund with retries, only for refund functions based on transactions!!!
func refundWithRetry(fn func() error) error {
	if fn == nil {
		return nil
	}
	const maxAttempts = 3
	var lastErr error
	for i := range maxAttempts {
		if err := fn(); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if i < maxAttempts-1 {
			time.Sleep(time.Duration(200*(i+1)) * time.Millisecond)
		}
	}
	return lastErr
}
