package settings

// WaltPay contains issuer-only merchant configuration. Nothing enables itself.
type WaltPay struct {
	Store    string
	Key      string
	Eligible bool
	BotReady bool
	Apps     map[string]bool
	Prices   map[string]int64
}

func waltPayEnvironment() WaltPay {
	prices := make(map[string]int64)
	for product, price := range StarsPrices(EnvString("MESH_WALT_PRICES_SATS", "")) {
		prices[product] = price.Amount
	}
	return WaltPay{
		Store:    EnvString("MESH_WALT_STORE_ID", ""),
		Key:      EnvStringOrFile("MESH_WALT_API_KEY", "MESH_WALT_API_KEY_FILE", ""),
		Eligible: EnvString("MESH_WALT_DEW_ELIGIBLE", "") == "true",
		BotReady: EnvString("MESH_WALT_BOT_READY", "") == "true",
		Apps:     SetsFromEnvironment(EnvString("MESH_WALT_APPS", "")),
		Prices:   prices,
	}
}
