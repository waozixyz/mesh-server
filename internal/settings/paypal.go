package settings

import (
	"encoding/json"
	"log/slog"
)

// PayPal is the merchant app this node sells Dew with. Without all three
// values PayPal purchases stay off.
type PayPal struct {
	ClientID  string `json:"client_id"`
	Secret    string `json:"secret"`
	WebhookID string `json:"webhook_id"`
}

// Configured reports whether the node can create and verify payments.
func (merchant PayPal) Configured() bool {
	return merchant.ClientID != "" && merchant.Secret != "" && merchant.WebhookID != ""
}

func payPalEnvironment() PayPal {
	raw := EnvStringOrFile("MESH_PAYPAL_CREDENTIALS", "MESH_PAYPAL_CREDENTIALS_FILE", "")
	if raw == "" {
		return PayPal{}
	}
	var merchant PayPal
	if json.Unmarshal([]byte(raw), &merchant) != nil || !merchant.Configured() {
		// The parse error could quote a part of the secret.
		slog.Warn("PayPal credentials are incomplete, PayPal purchases stay off")
		return PayPal{}
	}
	return merchant
}
