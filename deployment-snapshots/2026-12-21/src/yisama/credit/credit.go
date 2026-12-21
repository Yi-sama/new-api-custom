// Package credit coordinates restricted gifts and a request's regular funding.
package credit

import "errors"

// State survives retries, including a failed gift refund after paid settlement.
type State struct {
	GiftReserved      int
	TotalReserved     int
	Committed         bool
	Refunded          bool
	PendingGiftRefund int
}

// Fallback owns the paid session. ReservePaid adds a delta; SettlePaid takes
// the absolute final amount, including zero when gifts cover the entire bill.
type Fallback interface {
	HasPaid() bool
	OpenPaid(amount int, allowEmptyWallet bool) error
	ReservePaid(delta int) error
	SettlePaid(actual int) error
	RefundPaid() error
}

// Session is bound to one request. The caller serializes operations and
// persists each transition before publishing billing metadata or refunding.
type Session struct {
	State
	Name        string
	ReserveGift func(amount int) (int, error)
	RefundGift  func(amount int) error
	Paid        Fallback
	LogError    func(string)
	Save        func(State)
	Consumed    func(gift, paid int)
	Sync        func()
}

func (s *Session) Reserve(amount int) error {
	gift, err := s.ReserveGift(amount)
	if err != nil {
		return err
	}
	paid := amount - gift
	if paid > 0 {
		if !s.Paid.HasPaid() {
			err = s.Paid.OpenPaid(paid, false)
		} else {
			err = s.Paid.ReservePaid(paid)
		}
		if err != nil {
			if refundErr := s.RefundGift(gift); refundErr != nil {
				s.LogError("failed to restore " + s.Name + " credit after reserve failure: " + refundErr.Error())
			}
			return err
		}
	}
	s.GiftReserved += gift
	s.TotalReserved += amount
	s.Save(s.State)
	s.Sync()
	return nil
}

func (s *Session) Settle(delta int) error {
	if s.Committed {
		return s.finishGiftRefund()
	}
	actual := s.TotalReserved + delta
	if actual < 0 {
		return errors.New("negative " + s.Name + " settlement")
	}
	extraGift := 0
	if actual > s.GiftReserved {
		var err error
		extraGift, err = s.ReserveGift(actual - s.GiftReserved)
		if err != nil {
			return err
		}
	}
	giftUsed := min(s.GiftReserved+extraGift, actual)
	paid := actual - giftUsed
	var err error
	if paid > 0 && !s.Paid.HasPaid() {
		// Usage has already been delivered; the original estimate can be too low.
		err = s.Paid.OpenPaid(0, true)
	}
	if err == nil && s.Paid.HasPaid() {
		err = s.Paid.SettlePaid(paid)
	}
	if err != nil {
		if refundErr := s.RefundGift(extraGift); refundErr != nil {
			s.LogError("failed to restore extra " + s.Name + " credit: " + refundErr.Error())
		}
		return err
	}
	s.Committed = true
	s.PendingGiftRefund = s.GiftReserved + extraGift - giftUsed
	s.GiftReserved += extraGift
	s.TotalReserved = actual
	s.Save(s.State)
	s.Consumed(giftUsed, paid)
	s.Sync()
	return s.finishGiftRefund()
}

func (s *Session) finishGiftRefund() error {
	if err := s.RefundGift(s.PendingGiftRefund); err != nil {
		return err
	}
	s.GiftReserved -= s.PendingGiftRefund
	s.PendingGiftRefund = 0
	s.Save(s.State)
	s.Sync()
	return nil
}

func (s *Session) Refund() error {
	if s.Committed || s.Refunded {
		return nil
	}
	if s.Paid.HasPaid() {
		if err := s.Paid.RefundPaid(); err != nil {
			return err
		}
	}
	if err := s.RefundGift(s.GiftReserved); err != nil {
		return err
	}
	s.GiftReserved = 0
	s.Refunded = true
	s.Save(s.State)
	return nil
}
