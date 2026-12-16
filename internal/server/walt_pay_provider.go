package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mesh/internal/dbutil"
)

const waltProviderURL = "https://pay.walt.io"
const waltRoot = "/api/v1/tokens/purchases/walt"

// Tests replace transport with non-charging fixtures. Credentials cannot follow redirects.
var waltHTTPClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type waltMoney struct {
	Amount   string `json:"amount"`
	Currency string `json:"currencyCode"`
}

type waltCreateRequest struct {
	Amount      waltMoney `json:"amount"`
	ExternalID  string    `json:"externalId"`
	Description string    `json:"description"`
	Timeout     int64     `json:"timeoutSeconds"`
	Buyer       int64     `json:"customerTelegramUserId"`
}

type waltPreview struct {
	ID     string    `json:"id"`
	Status string    `json:"status"`
	Amount waltMoney `json:"amount"`
	Link   string    `json:"directPayLink"`
}

type waltReconciled struct {
	ID         int64     `json:"id"`
	Status     string    `json:"status"`
	ExternalID string    `json:"externalId"`
	Buyer      int64     `json:"customerTelegramUserId"`
	Amount     waltMoney `json:"amount"`
}

type waltEvent struct {
	ID      int64  `json:"eventId"`
	Type    string `json:"type"`
	Payload struct {
		ID         int64     `json:"id"`
		ExternalID string    `json:"externalId"`
		Amount     waltMoney `json:"orderAmount"`
	} `json:"payload"`
}

func waltBTC(atoms int64) string {
	return fmt.Sprintf("%d.%08d", atoms/100000000, atoms%100000000)
}

// Parse without floats, exponent notation, rounding or precision loss.
func waltAtoms(money waltMoney) (int64, error) {
	if money.Currency != "BTC" {
		return 0, errors.New("unexpected currency")
	}
	pieces := strings.Split(money.Amount, ".")
	if len(pieces) > 2 || len(pieces[0]) == 0 {
		return 0, errors.New("invalid amount")
	}
	fraction := ""
	if len(pieces) == 2 {
		fraction = pieces[1]
		if len(fraction) == 0 || len(fraction) > 8 {
			return 0, errors.New("invalid precision")
		}
	}
	for _, digit := range pieces[0] + fraction {
		if digit < '0' || digit > '9' {
			return 0, errors.New("invalid decimal")
		}
	}
	if len(pieces[0]) > 8 {
		return 0, errors.New("amount overflow")
	}
	value, err := strconv.ParseInt(pieces[0]+fraction+strings.Repeat("0", 8-len(fraction)), 10, 64)
	if err != nil || value <= 0 || value > 2100000000000000 {
		return 0, errors.New("amount out of range")
	}
	return value, nil
}

func waltSignature(key, method, path, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(method + "." + path + "." + timestamp + "." + base64.StdEncoding.EncodeToString(body)))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func waltCall(ctx context.Context, key, method, path string, input, output any) error {
	var body []byte
	var err error
	if input != nil {
		body, err = json.Marshal(input)
		if err != nil {
			return err
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, waltProviderURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Wpay-Store-Api-Key", key)
	request.Header.Set("Content-Type", "application/json")
	response, err := waltHTTPClient.Do(request)
	if err != nil {
		return errors.New("provider unavailable")
	}
	defer dbutil.IgnoreCleanupError(response.Body.Close)
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1048577))
	if err != nil || len(raw) > 1048576 || response.StatusCode != 200 {
		return errors.New("provider rejected request")
	}
	if json.Unmarshal(raw, output) != nil {
		return errors.New("invalid Walt response")
	}
	return nil
}

func waltPayLinkValid(link string) bool {
	parsed, err := url.Parse(link)
	return err == nil && parsed.Scheme == "https" && parsed.Host == "t.me" && parsed.User == nil && parsed.Fragment == "" && parsed.Path == "/walt/start" && len(parsed.Query()["startapp"]) == 1 && strings.HasPrefix(parsed.Query().Get("startapp"), "wpay_order-")
}
