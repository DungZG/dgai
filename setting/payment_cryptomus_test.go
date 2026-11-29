package setting

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
)

// The network list is what a customer may pick; a value outside it must be
// refused so an unknown chain never reaches the provider.
func TestCryptoNetworkOptionsAndValidation(t *testing.T) {
	previousNetworks, previousNetwork := CryptoNetworks, CryptoNetwork
	t.Cleanup(func() { CryptoNetworks, CryptoNetwork = previousNetworks, previousNetwork })

	CryptoNetworks, CryptoNetwork = nil, "tron"
	assert.Equal(t, []string{"TRON"}, CryptoNetworkOptions(), "legacy single network still works")
	assert.True(t, IsSupportedCryptoNetwork("tron"))
	assert.False(t, IsSupportedCryptoNetwork("btc"))

	CryptoNetworks = SplitCryptoNetworks(" TRON, bsc ,, eth ,TRON ")
	assert.Equal(t, []string{"TRON", "BSC", "ETH"}, CryptoNetworks, "trimmed, upper-cased and de-duplicated")
	assert.True(t, IsSupportedCryptoNetwork("bsc"))
	assert.False(t, IsSupportedCryptoNetwork(""))
	assert.False(t, IsSupportedCryptoNetwork("SOL"), "not on the allow list")

	CryptoNetworks = nil
	CryptoNetwork = ""
	assert.Empty(t, CryptoNetworkOptions())
}

func TestNormalizeCryptoCurrency(t *testing.T) {
	assert.Equal(t, "USDT", NormalizeCryptoCurrency(""))
	assert.Equal(t, "USDT", NormalizeCryptoCurrency(" usdt "))
	assert.Equal(t, "ETH", NormalizeCryptoCurrency("eth"))
}

// BNB lives on BSC; a coin/network pair outside the allow list must be refused
// so an unlisted combination never reaches the provider.
func TestCryptoCurrenciesPairs(t *testing.T) {
	previousNetworks, previousCurrency := CryptoNetworks, CryptoCurrency
	previousMap := common.OptionMap
	t.Cleanup(func() {
		CryptoNetworks, CryptoCurrency = previousNetworks, previousCurrency
		common.OptionMap = previousMap
	})

	CryptoNetworks = SplitCryptoNetworks("TRON,BSC")
	CryptoCurrency = "USDT"
	common.OptionMap = map[string]string{}

	pairs := CryptoCurrencies()
	assert.Equal(t, []CryptoCurrencyOption{
		{Currency: "USDT", Network: "TRON"},
		{Currency: "USDT", Network: "BSC"},
	}, pairs, "no explicit list means the single coin on every network")

	common.OptionMap = map[string]string{
		CryptoCurrenciesOptionKey: "USDT:TRON, BNB:BSC ,USDT:BSC,ETH:BSC,BAD:XYZ",
	}
	pairs = CryptoCurrencies()
	assert.Contains(t, pairs, CryptoCurrencyOption{Currency: "BNB", Network: "BSC"})
	assert.Contains(t, pairs, CryptoCurrencyOption{Currency: "USDT", Network: "BSC"})
	assert.NotContains(t, pairs, CryptoCurrencyOption{Currency: "BAD", Network: "XYZ"},
		"a network outside the allow list is dropped")

	assert.True(t, IsSupportedCryptoPair("bnb", "bsc"))
	assert.True(t, IsSupportedCryptoPair(" USDT ", " bsc "))
	assert.False(t, IsSupportedCryptoPair("BNB", "TRON"), "BNB is not on TRON")
	assert.False(t, IsSupportedCryptoPair("BTC", "BSC"))
}
