package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/yisama/credit"
	"github.com/gin-gonic/gin"
)

const BillingSourceTavern = "tavern"

// TavernFunding uses restricted credit first and delegates paid usage to the
// existing wallet/subscription session, retaining the user's billing preference.
type TavernFunding struct {
	context           *gin.Context
	info              *relaycommon.RelayInfo
	fallback          *BillingSession
	giftReserved      int
	totalReserved     int
	committed         bool
	refunded          bool
	pendingGiftRefund int
}

func (t *TavernFunding) Source() string { return BillingSourceTavern }

func (t *TavernFunding) PreConsume(amount int) error {
	return t.Reserve(amount)
}

func (t *TavernFunding) session(beforeSubmit bool) *credit.Session {
	return (*restrictedFunding)(t).session(beforeSubmit, credit.Session{
		Name:        "tavern",
		ReserveGift: func(amount int) (int, error) { return model.ReserveTavernCredit(t.info.UserId, amount) },
		RefundGift:  func(amount int) error { return model.RefundTavernCredit(t.info.UserId, amount) },
		LogError:    common.SysError,
		Consumed: func(gift, paid int) {
			t.info.TavernGiftConsumed = gift
			t.info.TavernPaidConsumed = paid
		},
		Sync: t.syncInfo,
	})
}

func (t *TavernFunding) Reserve(amount int) error { return t.session(false).Reserve(amount) }
func (t *TavernFunding) Settle(delta int) error   { return t.session(false).Settle(delta) }
func (t *TavernFunding) Refund() error            { return t.session(false).Refund() }

func (t *TavernFunding) syncInfo() {
	t.info.TavernGiftPreConsumed = t.giftReserved
	if t.fallback != nil {
		t.info.TavernFallbackSource = t.fallback.relayInfo.BillingSource
		(*restrictedFunding)(t).syncSubscription()
	}
}
