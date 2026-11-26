package model

import "errors"

var ErrSubscriptionFundingInsufficient = errors.New("subscription quota insufficient")

// ResizeSubscriptionPreConsume redistributes the whole request oldest-first.
// Success always returns a result, including wallet-only funding (primary ID 0).
// Settlement permits bounded wallet debt; reservation does not.
func ResizeSubscriptionPreConsume(requestID string, userID int, amount int64, allowWallet, settling bool) (*SubscriptionPreConsumeResult, error) {
	return resizeSubscriptionCharge(requestID, userID, amount, allowWallet, settling, false, false)
}
