package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
)

// validateCryptoOrderInput is the pure guard behind CreateCryptoTopUp.
func TestCryptoOrderGuardAcceptsAnyCoin(t *testing.T) {
	base := func() (*TopUp, *CryptoPayment) {
		return &TopUp{TradeNo: "CRY1", UserId: 1, PaymentMethod: PaymentMethodCryptomus,
				PaymentProvider: PaymentProviderCryptomus, Status: common.TopUpStatusPending},
			&CryptoPayment{TradeNo: "CRY1", UserId: 1, AmountUSD: "10", BaseQuota: 5000000,
				Currency: "USDT", Network: "TRON"}
	}

	order, payment := base()
	assert.NoError(t, validateCryptoOrderInput(order, payment), "usdt on tron")

	order, payment = base()
	payment.Currency = "BNB"
	payment.Network = "BSC"
	assert.NoError(t, validateCryptoOrderInput(order, payment), "bnb on bsc must be allowed")

	order, payment = base()
	payment.Currency = "ETH"
	payment.Network = "ETH"
	assert.NoError(t, validateCryptoOrderInput(order, payment), "eth on eth must be allowed")

	order, payment = base()
	payment.Currency = ""
	assert.Error(t, validateCryptoOrderInput(order, payment), "a coin is required")

	order, payment = base()
	payment.Network = ""
	assert.Error(t, validateCryptoOrderInput(order, payment), "a network is required")
}
