package setting

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
)

var (
	CryptoEnabled          = false
	CryptomusMerchantID    = ""
	CryptomusPaymentAPIKey = ""
	CryptoNetwork          = ""
	// CryptoNetworks is the list of networks a customer may choose. Empty means
	// CryptoNetwork alone is offered, so a single-network deployment keeps
	// working without touching the new option.
	CryptoNetworks []string = nil
	// CryptoCurrency is the coin bought through Cryptomus. USDT is the default
	// because its fee is the lowest on the chains Cryptomus settles.
	CryptoCurrency = "USDT"
	// CryptoCurrenciesOptionKey holds "COIN:NETWORK" pairs the customer may buy,
	// e.g. "USDT:TRON,BNB:BSC,USDT:BSC". Empty means CryptoCurrency on every
	// allowed network.
	CryptoCurrenciesOptionKey = "CryptoCurrencies"
	CryptoMinTopUp            = 10
	CryptoMaxTopUp            = 100
)

// splitCryptoNetworks parses the comma-separated network list an administrator
// types, dropping blanks so a trailing comma is harmless.
func SplitCryptoNetworks(value string) []string {
	parts := strings.Split(value, ",")
	networks := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		network := strings.ToUpper(strings.TrimSpace(part))
		if network == "" {
			continue
		}
		if _, duplicate := seen[network]; duplicate {
			continue
		}
		seen[network] = struct{}{}
		networks = append(networks, network)
	}
	return networks
}

// normalizeCryptoCurrency keeps the configured coin in the upper-case form
// Cryptomus expects.
func NormalizeCryptoCurrency(value string) string {
	currency := strings.ToUpper(strings.TrimSpace(value))
	if currency == "" {
		return "USDT"
	}
	return currency
}

// CryptoNetworkOptions returns the networks a customer may pick, falling back to
// the single legacy network so an existing deployment needs no new option.
func CryptoNetworkOptions() []string {
	if len(CryptoNetworks) > 0 {
		return CryptoNetworks
	}
	if single := strings.ToUpper(strings.TrimSpace(CryptoNetwork)); single != "" {
		return []string{single}
	}
	return nil
}

// IsSupportedCryptoNetwork reports whether a customer-chosen network is on the
// allow list; anything else must be refused rather than forwarded upstream.
func IsSupportedCryptoNetwork(network string) bool {
	network = strings.ToUpper(strings.TrimSpace(network))
	if network == "" {
		return false
	}
	for _, allowed := range CryptoNetworkOptions() {
		if allowed == network {
			return true
		}
	}
	return false
}

// CryptoCurrencyOption is one coin a customer may buy on a given chain. The
// coin and the network are separate fields because a chain can settle several
// coins (BSC carries BNB, USDT, ETH...) and one coin lives on several chains.
type CryptoCurrencyOption struct {
	Currency string `json:"currency"`
	Network  string `json:"network"`
}

// CryptoCurrencies parses the "COIN:NETWORK" option list. Empty falls back to
// CryptoCurrency on every allowed network, which is the USDT-only behaviour of
// earlier releases.
func CryptoCurrencies() []CryptoCurrencyOption {
	raw := strings.TrimSpace(common.OptionMap[CryptoCurrenciesOptionKey])
	networks := CryptoNetworkOptions()
	options := make([]CryptoCurrencyOption, 0, len(networks))
	seen := make(map[string]struct{}, len(networks))
	if raw == "" {
		currency := NormalizeCryptoCurrency(CryptoCurrency)
		for _, network := range networks {
			key := currency + ":" + network
			seen[key] = struct{}{}
			options = append(options, CryptoCurrencyOption{Currency: currency, Network: network})
		}
		return options
	}
	for _, entry := range strings.Split(raw, ",") {
		parts := strings.Split(strings.TrimSpace(entry), ":")
		if len(parts) != 2 {
			continue
		}
		currency := strings.ToUpper(strings.TrimSpace(parts[0]))
		network := strings.ToUpper(strings.TrimSpace(parts[1]))
		if currency == "" || network == "" || !IsSupportedCryptoNetwork(network) {
			continue
		}
		key := currency + ":" + network
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		options = append(options, CryptoCurrencyOption{Currency: currency, Network: network})
	}
	return options
}

// IsSupportedCryptoPair reports whether a customer-chosen coin/network pair is
// on the allow list; anything else must be refused before reaching Cryptomus.
func IsSupportedCryptoPair(currency, network string) bool {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	network = strings.ToUpper(strings.TrimSpace(network))
	for _, option := range CryptoCurrencies() {
		if option.Currency == currency && option.Network == network {
			return true
		}
	}
	return false
}
