package common

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func TestVideoSecondRoundingIncrement(t *testing.T) {
	for _, tc := range []struct{ price, unit, want string }{
		{"0.1725", "second", "0.18"},
		{"0.253", "second", "0.26"},
		{"0.4025", "second", "0.42"},
		{"0.42", "second", "0.42"},
		{"0.420000001", "second", "0.44"},
		{"0", "second", "0"},
		{"-1", "second", "-1"},
		{"1.01", "request", "1.5"},
		{"1.5", "request", "1.5"},
		{"0.253", "token", "0.253"},
	} {
		t.Run(tc.price+"/"+tc.unit, func(t *testing.T) {
			got := RoundUnitPrice(decimal.RequireFromString(tc.price), tc.unit)
			assert.Equal(t, tc.want, got.String())
			assert.Equal(t, got, RoundUnitPrice(got, tc.unit))
			assert.Equal(t, got.InexactFloat64(), RoundUnitPriceFloat(decimal.RequireFromString(tc.price).InexactFloat64(), tc.unit))
		})
	}
}
