package ledger

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"mesh/internal/protocol"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type SpendRequestResult struct {
	Value protocol.TokenSpendRequest
	Body  []byte
	Error error
}

type GoogleRequestResult struct {
	Value protocol.GooglePurchaseVerifyRequest
	Body  []byte
	Error error
}

type InvoiceRequestResult struct {
	Value protocol.MoneroInvoiceRequest
	Body  []byte
	Error error
}

type AppFilterResult struct {
	Value  string
	Scoped bool
	Error  error
}

func PaymentRequestReadSpend(writer http.ResponseWriter, request *http.Request, limit int64) SpendRequestResult {
	var result SpendRequestResult
	read := transport.ReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if json.Unmarshal(read.Value, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Value.AppID = strings.TrimSpace(result.Value.AppID)
	result.Value.AssetID = strings.TrimSpace(result.Value.AssetID)
	result.Value.Action = strings.TrimSpace(result.Value.Action)
	result.Value.IdempotencyKey = strings.TrimSpace(result.Value.IdempotencyKey)
	result.Value.Metadata = strings.TrimSpace(result.Value.Metadata)
	if !wire.ValidNamespace(result.Value.AppID) {
		result.Error = errors.New("invalid app_id")
		return result
	}
	if result.Value.AssetID == "" {
		result.Value.AssetID = "waozi:token"
	}
	if result.Value.Amount <= 0 {
		result.Error = errors.New("amount required")
		return result
	}
	if !wire.ValidNamespace(result.Value.Action) {
		result.Error = errors.New("invalid action")
		return result
	}
	if !wire.ValidClientID(result.Value.IdempotencyKey) {
		result.Error = errors.New("invalid idempotency_key")
		return result
	}
	result.Body = read.Value
	return result
}

func PaymentRequestReadGoogle(writer http.ResponseWriter, request *http.Request, limit int64) GoogleRequestResult {
	var result GoogleRequestResult
	read := transport.ReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if json.Unmarshal(read.Value, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Value.AppID = strings.TrimSpace(result.Value.AppID)
	result.Value.PackageName = strings.TrimSpace(result.Value.PackageName)
	result.Value.ProductID = strings.TrimSpace(result.Value.ProductID)
	result.Value.PurchaseToken = strings.TrimSpace(result.Value.PurchaseToken)
	if !wire.ValidNamespace(result.Value.AppID) {
		result.Error = errors.New("invalid app_id")
		return result
	}
	if result.Value.PackageName == "" || result.Value.ProductID == "" || result.Value.PurchaseToken == "" {
		result.Error = errors.New("purchase fields required")
		return result
	}
	result.Body = read.Value
	return result
}

func PaymentRequestReadInvoice(writer http.ResponseWriter, request *http.Request, limit int64) InvoiceRequestResult {
	var result InvoiceRequestResult
	read := transport.ReadJSON(writer, request, limit)
	result.Error = read.Error
	if result.Error != nil {
		return result
	}
	if json.Unmarshal(read.Value, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Value.AppID = strings.TrimSpace(result.Value.AppID)
	result.Value.ProductID = strings.TrimSpace(result.Value.ProductID)
	if !wire.ValidNamespace(result.Value.AppID) {
		result.Error = errors.New("invalid app_id")
		return result
	}
	if result.Value.ProductID == "" {
		result.Error = errors.New("product_id required")
		return result
	}
	result.Body = read.Value
	return result
}

func PaymentRequestAppFilter(request *http.Request) AppFilterResult {
	var result AppFilterResult
	result.Value = strings.TrimSpace(request.URL.Query().Get("app_id"))
	if result.Value == "" {
		return result
	}
	if !wire.ValidNamespace(result.Value) {
		result.Value = ""
		result.Error = errors.New("invalid app_id")
		return result
	}
	result.Scoped = true
	return result
}
