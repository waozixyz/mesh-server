package main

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

func readinessEvaluate(input ReadinessInputs) Readiness {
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

func readinessBody(checks Readiness) byteBuffer {
	var output byteBuffer
	if !output.appendText("{\"checks\":{\"database\":") || !jsonQuoteJsonQuoteInto(&output, checks.Database, false) {
		var value_4 byteBuffer
		return value_4
	}
	if checks.DirectPurchases != "" && (!output.appendText(",\"token_direct_purchases\":") || !jsonQuoteJsonQuoteInto(&output, checks.DirectPurchases, false)) {
		var value_9 byteBuffer
		return value_9
	}
	if !output.appendText(",\"token_issuer\":") || !jsonQuoteJsonQuoteInto(&output, checks.Issuer, false) || !output.appendText(",\"token_secret\":") || !jsonQuoteJsonQuoteInto(&output, checks.TokenSecret, false) || !output.appendText(",\"verifier\":") || !jsonQuoteJsonQuoteInto(&output, checks.Verifier, false) || !output.appendText("},\"status\":") || !jsonQuoteJsonQuoteInto(&output, checks.State, false) || !output.appendText("}\n") {
		var value_27 byteBuffer
		return value_27
	}
	return output

}
