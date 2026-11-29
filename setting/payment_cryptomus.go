package setting

import "strings"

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
	CryptoMinTopUp = 10
	CryptoMaxTopUp = 100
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
