package types

// SubscriptionAllocation is the auditable share of one request's funding.
// SubscriptionId zero denotes the wallet portion.
type SubscriptionAllocation struct {
	SubscriptionId int   `json:"subscription_id"`
	Quota          int64 `json:"quota"`
}
