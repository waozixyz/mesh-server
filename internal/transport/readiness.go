package transport

import "mesh/internal/wire"

type ReadinessInputs struct {
	DatabaseAvailable      bool
	PersistentTokenSecret  bool
	VerifierAvailable      bool
	IssuerStatus           string
	DirectPurchasesEnabled bool
	MoneroRateOrProduct    bool
	MoneroWalletConfigured bool
}

type Readiness struct {
	Status          int32
	State           string
	Database        string
	TokenSecret     string
	Verifier        string
	Issuer          string
	DirectPurchases string
}

var HealthBody = "{\"status\":\"ok\"}\n"

func ReadinessEvaluate(input ReadinessInputs) Readiness {
	checks := Readiness{Status: 200, State: "ok", Database: "ok", TokenSecret: "ok", Verifier: "ok", Issuer: input.IssuerStatus}
	if !input.DatabaseAvailable {
		checks.Database = "unavailable"
	}
	if !input.PersistentTokenSecret {
		checks.TokenSecret = "ephemeral"
	}
	if !input.VerifierAvailable {
		checks.Verifier = "missing"
	}
	if input.DirectPurchasesEnabled {
		if checks.Issuer != "ok" {
			checks.DirectPurchases = "issuer_private_key_missing"
		} else if !input.MoneroRateOrProduct {
			checks.DirectPurchases = "monero_rate_or_product_missing"
		} else if !input.MoneroWalletConfigured {
			checks.DirectPurchases = "monero_wallet_rpc_missing"
		} else {
			checks.DirectPurchases = "ok"
		}
	}
	if checks.Database != "ok" || checks.TokenSecret != "ok" || checks.Verifier != "ok" || (input.DirectPurchasesEnabled && checks.DirectPurchases != "ok") {
		checks.Status = 503
		checks.State = "not_ready"
	}
	return checks
}

func ReadinessBody(checks Readiness) wire.Buffer {
	var output wire.Buffer
	if !output.AppendText("{\"checks\":{\"database\":") || !wire.AppendQuotedJSON(&output, checks.Database, false) {
		return wire.Buffer{}
	}
	if checks.DirectPurchases != "" && (!output.AppendText(",\"token_direct_purchases\":") || !wire.AppendQuotedJSON(&output, checks.DirectPurchases, false)) {
		return wire.Buffer{}
	}
	if !output.AppendText(",\"token_issuer\":") || !wire.AppendQuotedJSON(&output, checks.Issuer, false) || !output.AppendText(",\"token_secret\":") || !wire.AppendQuotedJSON(&output, checks.TokenSecret, false) || !output.AppendText(",\"verifier\":") || !wire.AppendQuotedJSON(&output, checks.Verifier, false) || !output.AppendText("},\"status\":") || !wire.AppendQuotedJSON(&output, checks.State, false) || !output.AppendText("}\n") {
		return wire.Buffer{}
	}
	return output
}
