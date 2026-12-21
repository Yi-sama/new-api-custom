package controller

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
)

type creemSubscriptionDiscount struct {
	originalCents int64
	chargedCents  int64
	currency      string
}

func createCreemSubscriptionDiscount(ctx context.Context, client *http.Client, base, product, reference string, quote creemSubscriptionDiscount) (string, string, error) {
	request := func(method, path string, data []byte, result any) error {
		req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("x-api-key", setting.CreemApiKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return fmt.Errorf("Creem %s %s: HTTP %d", method, path, resp.StatusCode)
		}
		return common.DecodeJson(resp.Body, result)
	}

	var catalog struct {
		Price         int64  `json:"price"`
		Currency      string `json:"currency"`
		BillingPeriod string `json:"billing_period"`
		TrialPrice    *int64 `json:"trial_price"`
	}
	if err := request(http.MethodGet, "/products?product_id="+url.QueryEscape(product), nil, &catalog); err != nil {
		return "", "", err
	}
	if catalog.Price != quote.originalCents || !strings.EqualFold(catalog.Currency, quote.currency) ||
		strings.HasPrefix(catalog.BillingPeriod, "trial") || catalog.TrialPrice != nil {
		return "", "", fmt.Errorf("Creem product amount, currency, or trial does not match subscription quote")
	}
	amount := quote.originalCents - quote.chargedCents
	if amount <= 0 {
		return "", "", nil
	}
	code := "SUB" + strings.ToUpper(common.Sha1([]byte(reference))[:20])
	data, err := common.Marshal(map[string]any{
		"name": code, "code": code, "type": "fixed", "amount": amount, "currency": strings.ToUpper(quote.currency),
		"duration": "once", "applies_to_products": []string{product}, "max_redemptions": 1,
		"expiry_date": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		return "", "", err
	}
	var response struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	if err := request(http.MethodPost, "/discounts", data, &response); err != nil {
		return "", "", err
	}
	if response.ID == "" || response.Code != code {
		return "", "", fmt.Errorf("Creem did not confirm the subscription discount")
	}
	return code, response.ID, nil
}
