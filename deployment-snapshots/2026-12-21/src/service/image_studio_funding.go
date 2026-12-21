package service

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/yisama/credit"
	"github.com/gin-gonic/gin"
)

const BillingSourceImageStudio = "image_studio"

func imageStudioCreditEligible(c *gin.Context, info *relaycommon.RelayInfo) bool {
	if info == nil || !info.IsPlayground || !c.GetBool("image_studio_authenticated") ||
		c.Request == nil || c.Request.Method != http.MethodPost {
		return false
	}
	switch c.Request.URL.Path {
	case "/pg/chat/completions", "/pg/responses", "/pg/images/generations", "/pg/images/edits",
		"/pg/audio/speech", "/pg/audio/transcriptions", "/pg/audio/translations":
		return true
	default:
		return false
	}
}

// ImageStudioFunding reserves restricted credit first, retaining the user's paid billing preference.
type ImageStudioFunding struct {
	context           *gin.Context
	info              *relaycommon.RelayInfo
	fallback          *BillingSession
	giftReserved      int
	totalReserved     int
	committed         bool
	refunded          bool
	pendingGiftRefund int
}

func (s *ImageStudioFunding) Source() string              { return BillingSourceImageStudio }
func (s *ImageStudioFunding) PreConsume(amount int) error { return s.Reserve(amount) }

func (s *ImageStudioFunding) session(beforeSubmit bool) *credit.Session {
	return (*restrictedFunding)(s).session(beforeSubmit, credit.Session{
		Name:        "studio",
		ReserveGift: func(amount int) (int, error) { return model.ReserveImageStudioCredit(s.info.UserId, amount) },
		RefundGift:  func(amount int) error { return model.RefundImageStudioCredit(s.info.UserId, amount) },
		LogError:    common.SysError,
		Consumed: func(gift, paid int) {
			s.info.ImageStudioGiftConsumed = gift
			s.info.ImageStudioPaidConsumed = paid
		},
		Sync: s.syncInfo,
	})
}

func (s *ImageStudioFunding) Reserve(amount int) error { return s.session(false).Reserve(amount) }
func (s *ImageStudioFunding) Settle(delta int) error   { return s.session(false).Settle(delta) }
func (s *ImageStudioFunding) Refund() error            { return s.session(false).Refund() }

func (s *ImageStudioFunding) syncInfo() {
	s.info.ImageStudioGiftPreConsumed = s.giftReserved
	if s.fallback != nil {
		s.info.ImageStudioFallbackSource = s.fallback.relayInfo.BillingSource
		(*restrictedFunding)(s).syncSubscription()
	}
}

// Both funding sources keep their original fields for BillingSession. Pointer
// conversions share the live state and require identical layouts at compile time.
type restrictedFunding ImageStudioFunding

type creditFallback struct {
	*restrictedFunding
	beforeSubmit bool
}

func (s *restrictedFunding) session(beforeSubmit bool, session credit.Session) *credit.Session {
	session.State = credit.State{
		GiftReserved: s.giftReserved, TotalReserved: s.totalReserved,
		Committed: s.committed, Refunded: s.refunded, PendingGiftRefund: s.pendingGiftRefund,
	}
	session.Paid = creditFallback{s, beforeSubmit}
	session.Save = func(state credit.State) {
		s.giftReserved, s.totalReserved = state.GiftReserved, state.TotalReserved
		s.committed, s.refunded = state.Committed, state.Refunded
		s.pendingGiftRefund = state.PendingGiftRefund
	}
	return &session
}

func (s *restrictedFunding) HasPaid() bool { return s.fallback != nil }

func (s *restrictedFunding) OpenPaid(amount int, allowEmptyWallet bool) error {
	info := *s.info
	info.Billing = nil
	info.ForcePreConsume = true
	session, apiErr := newRegularBillingSession(s.context, &info, amount, allowEmptyWallet)
	if apiErr != nil {
		return apiErr
	}
	s.fallback = session
	return nil
}

func (s creditFallback) ReservePaid(delta int) error {
	target := s.fallback.preConsumedQuota + delta
	if s.beforeSubmit {
		return s.fallback.ReserveBeforeSubmit(target)
	}
	return s.fallback.Reserve(target)
}

func (s *restrictedFunding) SettlePaid(actual int) error {
	return s.fallback.Settle(actual)
}

func (s *restrictedFunding) RefundPaid() error {
	if !s.fallback.refunded {
		if err := s.fallback.funding.Refund(); err != nil {
			return err
		}
		s.fallback.refunded = true
	}
	if s.fallback.extraReserved > 0 && s.fallback.funding.Source() == BillingSourceSubscription {
		if err := model.PostConsumeUserSubscriptionDelta(s.fallback.relayInfo.SubscriptionId, -int64(s.fallback.extraReserved)); err != nil {
			return err
		}
	}
	s.fallback = nil
	return nil
}

func (s *restrictedFunding) syncSubscription() {
	base := s.fallback.relayInfo
	s.info.SubscriptionId = base.SubscriptionId
	s.info.SubscriptionChargeRequestId = base.SubscriptionChargeRequestId
	s.info.SubscriptionWalletAllowed = base.SubscriptionWalletAllowed
	s.info.SubscriptionWalletConsumed = base.SubscriptionWalletConsumed
	s.info.SubscriptionAllocations = base.SubscriptionAllocations
	s.info.SubscriptionPreConsumed = base.SubscriptionPreConsumed
	s.info.SubscriptionPostDelta = base.SubscriptionPostDelta
	s.info.SubscriptionPlanId = base.SubscriptionPlanId
	s.info.SubscriptionPlanTitle = base.SubscriptionPlanTitle
	s.info.SubscriptionAmountTotal = base.SubscriptionAmountTotal
	s.info.SubscriptionAmountUsedAfterPreConsume = base.SubscriptionAmountUsedAfterPreConsume
}
