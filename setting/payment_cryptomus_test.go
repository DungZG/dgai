package setting

import (
	"testing"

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
