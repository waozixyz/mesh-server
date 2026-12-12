// Payment boundary from f851e0f, retained as an independent regression oracle.
package server

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/ledger"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

func (s *Server) baselinePaymentTokenIssuerStatus() string {
	if len(s.Cfg.WaoziIssuerPrivateKey) == ed25519.PrivateKeySize {
		return "ok"
	}
	if len(s.Cfg.WaoziIssuerPublicKey) == ed25519.PublicKeySize {
		return "read_only"
	}
	return "disabled"
}

func (s *Server) baselinePaymentRequireTokenIssuer() (ed25519.PrivateKey, error) {
	if len(s.Cfg.WaoziIssuerPrivateKey) != ed25519.PrivateKeySize {
		return nil, ledger.ErrTokenIssuerReadOnly
	}
	return s.Cfg.WaoziIssuerPrivateKey, nil
}

func (s *Server) baselinePaymentHandleTokenAssets(w http.ResponseWriter, r *http.Request) {
	assetsResult := ledger.TokenAssetsList(s.Store.Database, r.Context())
	assets, err := assetsResult.Value, assetsResult.Error
	if err != nil {
		slog.Error("list token assets", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "token assets failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, protocol.TokenAssetsResponse{Assets: assets})
}

func (s *Server) baselinePaymentHandleTokenProducts(w http.ResponseWriter, r *http.Request) {
	products := make([]protocol.TokenProduct, 0, len(s.Cfg.TokenProducts))
	for _, product := range s.Cfg.TokenProducts {
		if !s.Cfg.TokenDirectPurchasesEnabled {
			product.MoneroAtomicAmount = 0
		}
		products = append(products, product)
	}
	sort.Slice(products, func(i, j int) bool {
		return products[i].ProductID < products[j].ProductID
	})
	transport.WriteJSON(w, http.StatusOK, protocol.TokenProductsResponse{Products: products})
}

func (s *Server) baselinePaymentHandleTokenIssuer(w http.ResponseWriter, r *http.Request) {
	transport.WriteJSON(w, http.StatusOK, protocol.TokenIssuerResponse{
		IssuerID:  IssuerID,
		PublicKey: hex.EncodeToString(s.Cfg.WaoziIssuerPublicKey),
		Algorithm: "Ed25519",
		Status:    s.baselinePaymentTokenIssuerStatus(),
	})
}

func (s *Server) baselinePaymentHandleTokenBalance(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	appID, appScoped, err := baselinePaymentTokenAppFilter(r)
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	var balance int64
	if appScoped {
		appBalanceResult := tokenLedgerAppBalance(s.Store.Database, r.Context(), userID, AssetID, appID)
		balance, err = appBalanceResult.Value, appBalanceResult.Error
	} else {
		balanceResult := tokenLedgerBalance(s.Store.Database, r.Context(), userID, AssetID)
		balance, err = balanceResult.Value, balanceResult.Error
	}
	if err != nil {
		slog.Error("token balance", "user", transport.LogText(userID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "token balance failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, protocol.TokenBalanceResponse{
		AccountID: userID,
		AssetID:   AssetID,
		AppID:     appID,
		Balance:   balance,
	})
}

func (s *Server) baselinePaymentHandleTokenLedger(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	since, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("since")), 10, 64)
	appID, appScoped, err := baselinePaymentTokenAppFilter(r)
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	var events []protocol.TokenReceipt
	if appScoped {
		appLedgerResult := tokenLedgerAppList(s.Store.Database, r.Context(), userID, AssetID, appID, since)
		events, err = appLedgerResult.Value, appLedgerResult.Error
	} else {
		ledgerResult := tokenLedgerList(s.Store.Database, r.Context(), userID, AssetID, since)
		events, err = ledgerResult.Value, ledgerResult.Error
	}
	if err != nil {
		slog.Error("token ledger", "user", transport.LogText(userID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "token ledger failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, protocol.TokenLedgerResponse{Events: events})
}

func (s *Server) baselinePaymentHandleTokenReceipt(w http.ResponseWriter, r *http.Request) {
	receiptID := strings.TrimPrefix(r.URL.Path, "/api/v1/tokens/receipts/")
	if !wire.ValidResourceID(receiptID) {
		transport.WriteError(w, http.StatusBadRequest, "invalid receipt_id")
		return
	}
	// Receipt IDs are 128-bit capabilities; rate-limit probing by IP.
	if !s.allowRequest(r, "token-receipt:"+netutil.ClientAddressFromRequest(r), 60, time.Minute) {
		transport.WriteError(w, http.StatusTooManyRequests, "too many receipt requests")
		return
	}
	receiptResult := tokenLedgerByID(s.Store.Database, r.Context(), receiptID)
	receipt, found, err := receiptResult.Value, receiptResult.Found, receiptResult.Error
	if err != nil {
		slog.Error("token receipt", "receipt", transport.LogText(receiptID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "token receipt failed")
		return
	}
	if !found {
		transport.WriteError(w, http.StatusNotFound, "receipt not found")
		return
	}
	transport.WriteJSON(w, http.StatusOK, receipt)
}

func (s *Server) baselinePaymentHandleTokenSpend(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	req, body, err := baselinePaymentReadTokenSpendRequest(w, r, s.Cfg.MaxBodyBytes)
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	signer, err := s.baselinePaymentRequireTokenIssuer()
	if err != nil {
		transport.WriteError(w, http.StatusServiceUnavailable, "token issuer unavailable")
		return
	}
	if req.AssetID != AssetID {
		transport.WriteError(w, http.StatusBadRequest, "unsupported asset_id")
		return
	}
	existence := appStoreExists(s.Store.Database, r.Context(), req.AppID)
	if exists, err := existence.Value, existence.Error; err != nil {
		slog.Error("token spend app lookup", "app", transport.LogText(req.AppID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "token spend failed")
		return
	} else if !exists {
		transport.WriteError(w, http.StatusBadRequest, "unknown app_id")
		return
	}
	signedTx, hasSignedTx, err := s.baselinePaymentAuthorizeTokenApp(r.Context(), r, body, userID, req.AppID, req.AssetID, "spend")
	if err != nil {
		if hasSignedTx {
			signedTxForget(s.Store.Database, r.Context(), signedTx)
		}
		s.baselineWriteAuthError(w, err)
		return
	}
	completed := false
	defer func() {
		if hasSignedTx && !completed {
			signedTxForget(s.Store.Database, r.Context(), signedTx)
		}
	}()
	sourceRef := req.Action + ":" + req.IdempotencyKey
	if req.Metadata != "" {
		sourceRef += ":" + baselinePaymentShortHash(req.Metadata)
	}
	spendResult := tokenLedgerSpend(s.Store.Database, r.Context(), signer, ledger.TokenEventInput{
		AccountID:   userID,
		AppID:       req.AppID,
		EventType:   "debit",
		AmountDelta: -req.Amount,
		SourceType:  "spend",
		SourceRef:   sourceRef,
	}, req.IdempotencyKey, ledger.ErrTokenIssuerReadOnly)
	receipt, balance, _, err := spendResult.Value, spendResult.Balance, spendResult.Created, spendResult.Error
	if err != nil {
		if strings.Contains(err.Error(), "insufficient balance") {
			transport.WriteError(w, http.StatusConflict, "insufficient balance")
			return
		}
		if strings.Contains(err.Error(), "idempotency key reused") {
			transport.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("token spend", "user", transport.LogText(userID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "token spend failed")
		return
	}
	completed = true
	transport.WriteJSON(w, http.StatusOK, protocol.TokenSpendResponse{Status: "ok", Balance: balance, Receipt: receipt})
}

func (s *Server) baselinePaymentHandleTokenCheckpointLatest(w http.ResponseWriter, r *http.Request) {
	checkpointResult := ledger.TokenCheckpointLatest(s.Store.Database, r.Context())
	checkpoint, found, err := checkpointResult.Value, checkpointResult.Found, checkpointResult.Error
	if err != nil {
		slog.Error("token checkpoint", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "token checkpoint failed")
		return
	}
	if !found {
		transport.WriteError(w, http.StatusNotFound, "checkpoint not found")
		return
	}
	transport.WriteJSON(w, http.StatusOK, checkpoint)
}

func (s *Server) baselinePaymentHandleAdminManualCredit(w http.ResponseWriter, r *http.Request) {
	if !authn.RequireAdmin(w, r, s.Cfg.AdminToken) {
		return
	}
	var req struct {
		AccountID string `json:"account_id"`
		AppID     string `json:"app_id"`
		Amount    int64  `json:"amount"`
		SourceRef string `json:"source_ref"`
	}
	bodyResult := transport.ReadJSON(w, r, s.Cfg.MaxBodyBytes)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := json.Unmarshal(body, &req); err != nil {
		transport.WriteError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.AccountID = strings.ToLower(strings.TrimSpace(req.AccountID))
	req.AppID = strings.TrimSpace(req.AppID)
	req.SourceRef = strings.TrimSpace(req.SourceRef)
	signer, err := s.baselinePaymentRequireTokenIssuer()
	if err != nil {
		transport.WriteError(w, http.StatusServiceUnavailable, "token issuer unavailable")
		return
	}
	if req.SourceRef == "" {
		req.SourceRef = "manual:" + time.Now().UTC().Format(time.RFC3339Nano)
	}
	paymentResult := tokenLedgerCreditPayment(s.Store.Database, r.Context(), signer, "admin", req.SourceRef, ledger.TokenEventInput{
		AccountID:   req.AccountID,
		AppID:       req.AppID,
		EventType:   "credit",
		AmountDelta: req.Amount,
		SourceType:  "admin",
		SourceRef:   req.SourceRef,
	}, ledger.ErrTokenIssuerReadOnly)
	receipt, _, err := paymentResult.Value, paymentResult.Created, paymentResult.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	balanceResult := tokenLedgerBalance(s.Store.Database, r.Context(), req.AccountID, AssetID)
	balance, err := balanceResult.Value, balanceResult.Error
	if err != nil {
		transport.WriteError(w, http.StatusInternalServerError, "token balance failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, protocol.TokenPurchaseResponse{Status: "ok", Balance: balance, Receipt: receipt})
}

func (s *Server) baselinePaymentHandleAdminTokenCheckpoint(w http.ResponseWriter, r *http.Request) {
	if !authn.RequireAdmin(w, r, s.Cfg.AdminToken) {
		return
	}
	signer, err := s.baselinePaymentRequireTokenIssuer()
	if err != nil {
		transport.WriteError(w, http.StatusServiceUnavailable, "token issuer unavailable")
		return
	}
	checkpointResult := ledger.TokenCheckpointCreate(s.Store.Database, r.Context(), signer, ledger.ErrTokenIssuerReadOnly)
	checkpoint, err := checkpointResult.Value, checkpointResult.Error
	if err != nil {
		slog.Error("create token checkpoint", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "token checkpoint failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, checkpoint)
}

func baselinePaymentReadTokenSpendRequest(w http.ResponseWriter, r *http.Request, maxBody int64) (protocol.TokenSpendRequest, []byte, error) {
	var req protocol.TokenSpendRequest
	bodyResult := transport.ReadJSON(w, r, maxBody)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		return req, nil, err
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return req, nil, errors.New("invalid json")
	}
	req.AppID = strings.TrimSpace(req.AppID)
	req.AssetID = strings.TrimSpace(req.AssetID)
	req.Action = strings.TrimSpace(req.Action)
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	req.Metadata = strings.TrimSpace(req.Metadata)
	if !wire.ValidNamespace(req.AppID) {
		return req, nil, errors.New("invalid app_id")
	}
	if req.AssetID == "" {
		req.AssetID = AssetID
	}
	if req.Amount <= 0 {
		return req, nil, errors.New("amount required")
	}
	if !wire.ValidNamespace(req.Action) {
		return req, nil, errors.New("invalid action")
	}
	if !wire.ValidClientID(req.IdempotencyKey) {
		return req, nil, errors.New("invalid idempotency_key")
	}
	return req, body, nil
}

func baselinePaymentReadGooglePurchaseVerifyRequest(w http.ResponseWriter, r *http.Request, maxBody int64) (protocol.GooglePurchaseVerifyRequest, []byte, error) {
	var req protocol.GooglePurchaseVerifyRequest
	bodyResult := transport.ReadJSON(w, r, maxBody)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		return req, nil, err
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return req, nil, errors.New("invalid json")
	}
	req.AppID = strings.TrimSpace(req.AppID)
	req.PackageName = strings.TrimSpace(req.PackageName)
	req.ProductID = strings.TrimSpace(req.ProductID)
	req.PurchaseToken = strings.TrimSpace(req.PurchaseToken)
	if !wire.ValidNamespace(req.AppID) {
		return req, nil, errors.New("invalid app_id")
	}
	if req.PackageName == "" || req.ProductID == "" || req.PurchaseToken == "" {
		return req, nil, errors.New("purchase fields required")
	}
	return req, body, nil
}

func baselinePaymentReadMoneroInvoiceRequest(w http.ResponseWriter, r *http.Request, maxBody int64) (protocol.MoneroInvoiceRequest, []byte, error) {
	var req protocol.MoneroInvoiceRequest
	bodyResult := transport.ReadJSON(w, r, maxBody)
	body, err := bodyResult.Value, bodyResult.Error
	if err != nil {
		return req, nil, err
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return req, nil, errors.New("invalid json")
	}
	req.AppID = strings.TrimSpace(req.AppID)
	req.ProductID = strings.TrimSpace(req.ProductID)
	if !wire.ValidNamespace(req.AppID) {
		return req, nil, errors.New("invalid app_id")
	}
	if req.ProductID == "" {
		return req, nil, errors.New("product_id required")
	}
	return req, body, nil
}

func baselinePaymentTokenAppFilter(r *http.Request) (string, bool, error) {
	appID := strings.TrimSpace(r.URL.Query().Get("app_id"))
	if appID == "" {
		return "", false, nil
	}
	if !wire.ValidNamespace(appID) {
		return "", false, errors.New("invalid app_id")
	}
	return appID, true, nil
}

func (s *Server) baselinePaymentAuthorizeTokenApp(ctx context.Context, r *http.Request, body []byte, accountID, appID, assetID, permission string) (protocol.SignedTxEnvelope, bool, error) {
	hasSignedTx := strings.TrimSpace(r.Header.Get("X-Mesh-Tx")) != ""
	var signedTx protocol.SignedTxEnvelope
	if hasSignedTx {
		header := signedTxReadHeader(r)
		tx, err := header.Value, baselineAuthenticationError(header.Authentication)
		if err != nil {
			return signedTx, false, err
		}
		if err := baselineAuthenticationError(signedTxVerify(s.Store.Database, ctx, r, body, tx, accountID, appID, s.Verifier.Verify, errSignedTxReplay)); err != nil {
			return signedTx, false, err
		}
		signedTx = tx
	}
	if !protocol.ScopeValidTokenPolicyPermission(permission) {
		return signedTx, hasSignedTx, authError{status: http.StatusBadRequest, message: "invalid token permission"}
	}
	policyExists := appStoreHasPolicy(s.Store.Database, ctx, appID)
	hasPolicy, err := policyExists.Value, policyExists.Error
	if err != nil {
		return signedTx, hasSignedTx, err
	}
	if !hasPolicy {
		return signedTx, hasSignedTx, nil
	}
	policyResult := appStorePermission(s.Store.Database, ctx, appID, assetID, permission)
	policy, ok, err := policyResult.Value, policyResult.Found, policyResult.Error
	if err != nil {
		return signedTx, hasSignedTx, err
	}
	if !ok {
		return signedTx, hasSignedTx, authError{status: http.StatusForbidden, message: "app token permission denied"}
	}
	if !hasSignedTx && (policy.LegacyUnsignedUntil == 0 || time.Now().Unix() > policy.LegacyUnsignedUntil) {
		return signedTx, false, authError{status: http.StatusUnauthorized, message: "signed transaction required"}
	}
	return signedTx, hasSignedTx, nil
}

func baselinePaymentShortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:8])
}
