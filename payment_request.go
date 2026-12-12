package main

import "strings"

type SpendRequestResult struct {
	Value TokenSpendRequest
	Body  []byte
	Error Error
}

type GoogleRequestResult struct {
	Value GooglePurchaseVerifyRequest
	Body  []byte
	Error Error
}

type InvoiceRequestResult struct {
	Value MoneroInvoiceRequest
	Body  []byte
	Error Error
}

type AppFilterResult struct {
	Value  string
	Scoped bool
	Error  Error
}

func paymentRequestReadSpend(writer ResponseWriter, request *Request, limit int64) SpendRequestResult {
	var result SpendRequestResult
	read := httpBodyReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if jsonUnmarshal(read.Value, &result.Value) !=
		nil {
		result.Error = errorsNew("invalid json")
		return result
	}
	result.Value.AppID = strings.TrimSpace(result.Value.AppID)
	result.Value.AssetID = strings.TrimSpace(result.Value.AssetID)
	result.Value.Action = strings.TrimSpace(result.Value.Action)
	result.Value.IdempotencyKey = strings.TrimSpace(result.Value.IdempotencyKey)
	result.Value.Metadata = strings.TrimSpace(result.Value.Metadata)
	if !identityValidNamespace(result.Value.AppID) {
		result.Error = errorsNew("invalid app_id")
		return result
	}
	if result.Value.AssetID == "" {
		result.Value.AssetID = "waozi:token"
	}
	if result.Value.Amount <= 0 {
		result.Error = errorsNew("amount required")
		return result
	}
	if !identityValidNamespace(result.Value.Action) {
		result.Error = errorsNew("invalid action")
		return result
	}
	if !identityValidClientID(result.Value.IdempotencyKey) {
		result.Error = errorsNew("invalid idempotency_key")
		return result
	}
	result.Body = read.Value
	return result
}

func paymentRequestReadGoogle(writer ResponseWriter, request *Request, limit int64) GoogleRequestResult {
	var result GoogleRequestResult
	read := httpBodyReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if jsonUnmarshal(read.Value, &result.Value) !=
		nil {
		result.Error = errorsNew("invalid json")
		return result
	}
	result.Value.AppID = strings.TrimSpace(result.Value.AppID)
	result.Value.PackageName = strings.TrimSpace(result.Value.PackageName)
	result.Value.ProductID = strings.TrimSpace(result.Value.ProductID)
	result.Value.PurchaseToken = strings.TrimSpace(result.Value.PurchaseToken)
	if !identityValidNamespace(result.Value.AppID) {
		result.Error = errorsNew("invalid app_id")
		return result
	}
	if result.Value.PackageName == "" || result.Value.ProductID == "" || result.Value.PurchaseToken == "" {
		result.Error = errorsNew("purchase fields required")
		return result
	}
	result.Body = read.Value
	return result
}

func paymentRequestReadInvoice(writer ResponseWriter, request *Request, limit int64) InvoiceRequestResult {
	var result InvoiceRequestResult
	read := httpBodyReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if jsonUnmarshal(read.Value, &result.Value) !=
		nil {
		result.Error = errorsNew("invalid json")
		return result
	}
	result.Value.AppID = strings.TrimSpace(result.Value.AppID)
	result.Value.ProductID = strings.TrimSpace(result.Value.ProductID)
	if !identityValidNamespace(result.Value.AppID) {
		result.Error = errorsNew("invalid app_id")
		return result
	}
	if result.Value.ProductID == "" {
		result.Error = errorsNew("product_id required")
		return result
	}
	result.Body = read.Value
	return result
}

func paymentRequestAppFilter(request *Request) AppFilterResult {
	var result AppFilterResult
	result.Value = strings.TrimSpace(urlValue(urlQuery(httpRequestURL(request)), "app_id"))
	if result.Value == "" {
		return result
	}
	if !identityValidNamespace(result.Value) {
		result.Value = ""
		result.Error = errorsNew("invalid app_id")
		return result
	}
	result.Scoped = true
	return result
}
