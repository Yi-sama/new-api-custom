package credit

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Rebind a fresh Session for each call, as the host does. Only saved state
// and the original paid funding source survive a failed operation.
type account struct {
	state          State
	balance        int
	paid           bool
	openErr        error
	reserveErr     error
	settleErr      error
	paidRefundErr  error
	giftReserveErr error
	giftRefundErr  error
	calls          []string
	logs           []string
}

func (a *account) session(name string) *Session {
	return &Session{
		State: a.state,
		Name:  name,
		Paid:  a,
		ReserveGift: func(amount int) (int, error) {
			a.calls = append(a.calls, fmt.Sprintf("gift reserve %d", amount))
			if a.giftReserveErr != nil {
				return 0, a.giftReserveErr
			}
			gift := min(a.balance, amount)
			a.balance -= gift
			return gift, nil
		},
		RefundGift: func(amount int) error {
			a.calls = append(a.calls, fmt.Sprintf("gift refund %d", amount))
			if a.giftRefundErr != nil {
				return a.giftRefundErr
			}
			a.balance += amount
			return nil
		},
		LogError: func(message string) { a.logs = append(a.logs, message) },
		Save:     func(state State) { a.state = state },
		Consumed: func(gift, paid int) {
			a.calls = append(a.calls, fmt.Sprintf("consumed %d %d", gift, paid))
		},
		Sync: func() {
			a.calls = append(a.calls, fmt.Sprintf("preconsumed %d", a.state.GiftReserved))
		},
	}
}

func (a *account) HasPaid() bool { return a.paid }

func (a *account) OpenPaid(amount int, allowEmptyWallet bool) error {
	a.calls = append(a.calls, fmt.Sprintf("paid open %d %t", amount, allowEmptyWallet))
	a.paid = a.openErr == nil
	return a.openErr
}

func (a *account) ReservePaid(delta int) error {
	a.calls = append(a.calls, fmt.Sprintf("paid reserve %d", delta))
	return a.reserveErr
}

func (a *account) SettlePaid(actual int) error {
	a.calls = append(a.calls, fmt.Sprintf("paid settle %d", actual))
	return a.settleErr
}

func (a *account) RefundPaid() error {
	a.calls = append(a.calls, "paid refund")
	if a.paidRefundErr == nil {
		a.paid = false
	}
	return a.paidRefundErr
}

func TestReserveAddsOnlyUncoveredDeltaAndSettlementRechecksGifts(t *testing.T) {
	a := account{balance: 50}
	require.NoError(t, a.session("studio").Reserve(60))
	require.NoError(t, a.session("studio").Reserve(25))
	assert.Equal(t, State{GiftReserved: 50, TotalReserved: 85}, a.state)
	a.balance = 5
	require.NoError(t, a.session("studio").Settle(-10))
	assert.Equal(t, State{GiftReserved: 55, TotalReserved: 75, Committed: true}, a.state)
	assert.Equal(t, []string{
		"gift reserve 60", "paid open 10 false", "preconsumed 50",
		"gift reserve 25", "paid reserve 25", "preconsumed 50",
		"gift reserve 25", "paid settle 20", "consumed 55 20", "preconsumed 55",
		"gift refund 0", "preconsumed 55",
	}, a.calls)
}

func TestCommittedSettlementRetriesOnlyPendingGiftRefund(t *testing.T) {
	a := account{balance: 50}
	require.NoError(t, a.session("tavern").Reserve(60))
	a.calls = nil
	a.giftRefundErr = errors.New("gift refund unavailable")
	require.ErrorIs(t, a.session("tavern").Settle(-40), a.giftRefundErr)
	assert.Equal(t, State{GiftReserved: 50, TotalReserved: 20, Committed: true, PendingGiftRefund: 30}, a.state)
	assert.Equal(t, []string{"paid settle 0", "consumed 20 0", "preconsumed 50", "gift refund 30"}, a.calls)

	a.calls = nil
	require.NoError(t, a.session("tavern").Refund())
	a.giftRefundErr = nil
	require.NoError(t, a.session("tavern").Settle(100))
	require.NoError(t, a.session("tavern").Settle(-100))
	require.NoError(t, a.session("tavern").Refund())
	assert.Equal(t, []string{"gift refund 30", "preconsumed 20", "gift refund 0", "preconsumed 20"}, a.calls)
	assert.Equal(t, 30, a.balance)
	assert.Equal(t, State{GiftReserved: 20, TotalReserved: 20, Committed: true}, a.state)
}

func TestLateFallbackRetainedAfterPaidSettlementFailure(t *testing.T) {
	a := account{balance: 50, settleErr: errors.New("paid settlement failed")}
	require.NoError(t, a.session("studio").Reserve(10))
	a.calls = nil
	require.ErrorIs(t, a.session("studio").Settle(45), a.settleErr)
	assert.Equal(t, []string{"gift reserve 45", "paid open 0 true", "paid settle 5", "gift refund 40"}, a.calls)
	assert.Equal(t, State{GiftReserved: 10, TotalReserved: 10}, a.state)
	assert.Equal(t, 40, a.balance)
	assert.True(t, a.paid)

	a.calls = nil
	a.settleErr = nil
	require.NoError(t, a.session("studio").Settle(45))
	assert.Equal(t, []string{
		"gift reserve 45", "paid settle 5", "consumed 50 5", "preconsumed 50",
		"gift refund 0", "preconsumed 50",
	}, a.calls)
	assert.Equal(t, State{GiftReserved: 50, TotalReserved: 55, Committed: true}, a.state)
	assert.Zero(t, a.balance)
}

func TestPaidFailuresPreservePrimaryErrorAndOnlyCompensateNewGifts(t *testing.T) {
	denied := errors.New("denied")
	a := account{balance: 50, openErr: denied}
	require.NoError(t, a.session("tavern").Reserve(30))
	a.calls = nil
	require.ErrorIs(t, a.session("tavern").Reserve(25), denied)
	assert.Equal(t, []string{"gift reserve 25", "paid open 5 false", "gift refund 20"}, a.calls)
	assert.Equal(t, State{GiftReserved: 30, TotalReserved: 30}, a.state)
	assert.Equal(t, 20, a.balance)

	a.calls = nil
	a.giftRefundErr = errors.New("restore unavailable")
	require.ErrorIs(t, a.session("tavern").Settle(25), denied)
	assert.Equal(t, []string{"gift reserve 25", "paid open 0 true", "gift refund 20"}, a.calls)
	assert.Equal(t, []string{"failed to restore extra tavern credit: restore unavailable"}, a.logs)
	assert.Equal(t, State{GiftReserved: 30, TotalReserved: 30}, a.state)

	b := account{balance: 40, reserveErr: denied}
	require.NoError(t, b.session("studio").Reserve(60))
	b.calls = nil
	b.balance = 5
	b.giftRefundErr = a.giftRefundErr
	require.ErrorIs(t, b.session("studio").Reserve(15), denied)
	assert.Equal(t, []string{"gift reserve 15", "paid reserve 10", "gift refund 5"}, b.calls)
	assert.Equal(t, []string{"failed to restore studio credit after reserve failure: restore unavailable"}, b.logs)
	assert.Equal(t, State{GiftReserved: 40, TotalReserved: 60}, b.state)
}

func TestRefundStopsOnFirstFailureAndSkipsAlreadyRefundedPaidSource(t *testing.T) {
	a := account{balance: 50, paidRefundErr: errors.New("paid refund failed"), giftRefundErr: errors.New("gift refund failed")}
	require.NoError(t, a.session("tavern").Reserve(60))
	a.calls = nil
	require.ErrorIs(t, a.session("tavern").Refund(), a.paidRefundErr)
	assert.Equal(t, []string{"paid refund"}, a.calls)
	assert.True(t, a.paid)
	a.paidRefundErr = nil
	require.ErrorIs(t, a.session("tavern").Refund(), a.giftRefundErr)
	assert.False(t, a.paid)
	assert.Equal(t, State{GiftReserved: 50, TotalReserved: 60}, a.state)
	a.giftRefundErr = nil
	require.NoError(t, a.session("tavern").Refund())
	require.NoError(t, a.session("tavern").Refund())
	assert.Equal(t, []string{"paid refund", "paid refund", "gift refund 50", "gift refund 50"}, a.calls)
	assert.Equal(t, 50, a.balance)
	assert.Equal(t, State{TotalReserved: 60, Refunded: true}, a.state)
}

func TestInvalidActualAndGiftErrorsDoNotReachPaidFunding(t *testing.T) {
	for _, name := range []string{"studio", "tavern"} {
		t.Run(name, func(t *testing.T) {
			a := account{giftReserveErr: errors.New("gift unavailable")}
			require.EqualError(t, a.session(name).Settle(-1), "negative "+name+" settlement")
			require.ErrorIs(t, a.session(name).Reserve(10), a.giftReserveErr)
			require.ErrorIs(t, a.session(name).Settle(20), a.giftReserveErr)
			assert.Equal(t, []string{"gift reserve 10", "gift reserve 20"}, a.calls)
			assert.Zero(t, a.state)
		})
	}
}
