package model

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const subscriptionRepurchaseRate = 0.9

type SubscriptionQuote struct {
	PurchaseCount int64   `json:"purchase_count"`
	Eligible      bool    `json:"repurchase_eligible"`
	DiscountRate  float64 `json:"repurchase_discount_rate"`
	Amount        float64 `json:"repurchase_price_amount"`
}

func QuoteSubscription(plan *SubscriptionPlan, count int64) SubscriptionQuote {
	q := SubscriptionQuote{PurchaseCount: count, DiscountRate: subscriptionRepurchaseRate, Amount: plan.PriceAmount}
	if count < 1 || (plan.MaxPurchasePerUser > 0 && count >= int64(plan.MaxPurchasePerUser)) {
		return q
	}
	switch plan.DurationUnit {
	case SubscriptionDurationYear:
		q.Eligible = true
	case SubscriptionDurationMonth:
		q.Eligible = plan.DurationValue >= 1
	case SubscriptionDurationCustom:
		q.Eligible = plan.CustomSeconds >= 30*24*60*60
	}
	if q.Eligible {
		q.Amount = decimal.NewFromFloat(plan.PriceAmount).Mul(decimal.NewFromFloat(subscriptionRepurchaseRate)).Round(2).InexactFloat64()
	}
	return q
}

func SubscriptionPurchaseCounts(userID int) (map[int]int64, error) {
	counts := make(map[int]int64)
	if userID <= 0 {
		return counts, nil
	}
	var rows []struct {
		PlanId int
		Count  int64
	}
	if err := DB.Model(&UserSubscription{}).Select("plan_id, count(*) AS count").
		Where("user_id = ?", userID).Group("plan_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.PlanId] = row.Count
	}
	return counts, nil
}

func GetSubscriptionCheckoutQuote(userID int, plan *SubscriptionPlan) (SubscriptionQuote, error) {
	return subscriptionCheckoutQuote(DB, userID, plan)
}

func subscriptionCheckoutQuote(tx *gorm.DB, userID int, plan *SubscriptionPlan) (SubscriptionQuote, error) {
	var count int64
	if err := tx.Model(&UserSubscription{}).Where("user_id = ? AND plan_id = ?", userID, plan.Id).Count(&count).Error; err != nil {
		return SubscriptionQuote{}, err
	}
	if plan.MaxPurchasePerUser > 0 && count >= int64(plan.MaxPurchasePerUser) {
		return SubscriptionQuote{}, common.NewMessage("Purchase limit for this plan has been reached")
	}
	return QuoteSubscription(plan, count), nil
}
