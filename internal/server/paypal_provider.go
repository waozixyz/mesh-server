package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/settings"
)

const paypalProviderURL = "https://api-m.paypal.com"
const paypalReturnURL = "https://dew.waozi.xyz/?paypal="

var errPayPalMissing = errors.New("PayPal order not found")
var errPayPalRejected = errors.New("PayPal rejected the request")

// Tests replace the transport. Credentials never follow a redirect.
var paypalHTTPClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type paypalAccessToken struct {
	mutex    sync.Mutex
	merchant settings.PayPal
	value    string
	expires  time.Time
}

var paypalAccess paypalAccessToken

type paypalMoney struct {
	Currency string `json:"currency_code"`
	Value    string `json:"value"`
}

type paypalLink struct {
	Href string `json:"href"`
	Rel  string `json:"rel"`
}

type paypalPayment struct {
	ID     string      `json:"id"`
	Status string      `json:"status"`
	Amount paypalMoney `json:"amount"`
}

type paypalUnit struct {
	CustomID string      `json:"custom_id"`
	Amount   paypalMoney `json:"amount"`
	Payments struct {
		Captures []paypalPayment `json:"captures"`
		Refunds  []paypalPayment `json:"refunds"`
	} `json:"payments"`
}

type paypalRemoteOrder struct {
	ID     string       `json:"id"`
	Status string       `json:"status"`
	Units  []paypalUnit `json:"purchase_units"`
	Links  []paypalLink `json:"links"`
}

func paypalUSD(cents int64) paypalMoney {
	return paypalMoney{Currency: "USD", Value: fmt.Sprintf("%d.%02d", cents/100, cents%100)}
}

// paypalCents reads an exact dollar amount without floating point.
func paypalCents(money paypalMoney) (int64, error) {
	whole, fraction, _ := strings.Cut(money.Value, ".")
	for len(fraction) < 2 {
		fraction += "0"
	}
	if money.Currency != "USD" || whole == "" || len(whole) > 9 || len(fraction) != 2 {
		return 0, errors.New("unexpected PayPal amount")
	}
	for _, digit := range whole + fraction {
		if digit < '0' || digit > '9' {
			return 0, errors.New("unexpected PayPal amount")
		}
	}
	return strconv.ParseInt(whole+fraction, 10, 64)
}

func paypalSend(request *http.Request, output any) error {
	response, err := paypalHTTPClient.Do(request)
	if err != nil {
		return errors.New("PayPal unavailable")
	}
	defer dbutil.IgnoreCleanupError(response.Body.Close)
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1048577))
	if err != nil || len(raw) > 1048576 {
		return errors.New("PayPal answer unreadable")
	}
	if response.StatusCode == http.StatusNotFound {
		return errPayPalMissing
	}
	if response.StatusCode == http.StatusUnprocessableEntity {
		return errPayPalRejected
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("PayPal answered with status %d", response.StatusCode)
	}
	if json.Unmarshal(raw, output) != nil {
		return errors.New("PayPal answer invalid")
	}
	return nil
}

func paypalToken(ctx context.Context, merchant settings.PayPal) (string, error) {
	paypalAccess.mutex.Lock()
	defer paypalAccess.mutex.Unlock()
	if paypalAccess.merchant == merchant && time.Now().Before(paypalAccess.expires) {
		return paypalAccess.value, nil
	}
	form := strings.NewReader("grant_type=client_credentials")
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, paypalProviderURL+"/v1/oauth2/token", form)
	if err != nil {
		return "", err
	}
	request.SetBasicAuth(merchant.ClientID, merchant.Secret)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	var answer struct {
		Token   string `json:"access_token"`
		Seconds int64  `json:"expires_in"`
	}
	err = paypalSend(request, &answer)
	if err != nil {
		return "", err
	}
	if answer.Token == "" || answer.Seconds <= 0 {
		return "", errors.New("PayPal access token missing")
	}
	paypalAccess.merchant = merchant
	paypalAccess.value = answer.Token
	paypalAccess.expires = time.Now().Add(time.Duration(answer.Seconds)*time.Second - time.Minute)
	return answer.Token, nil
}

func paypalCall(ctx context.Context, merchant settings.PayPal, method string, path string, requestID string, body []byte, output any) error {
	token, err := paypalToken(ctx, merchant)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, method, paypalProviderURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if requestID != "" {
		// PayPal answers a repeated request ID with the first result.
		request.Header.Set("PayPal-Request-Id", requestID)
	}
	return paypalSend(request, output)
}

func paypalLocale(language string) string {
	switch language {
	case "de":
		return "de-DE"
	case "es":
		return "es-ES"
	}
	return "en-US"
}

func paypalOrderBody(order paypalOrder, language string) ([]byte, error) {
	price := paypalUSD(order.Cents)
	name := strconv.FormatInt(order.Units/paypalDewUnits, 10) + " Dew"
	return json.Marshal(map[string]any{
		"intent": "CAPTURE",
		"purchase_units": []any{map[string]any{
			"custom_id":   order.ID,
			"invoice_id":  "dew-" + order.ID,
			"description": name,
			"amount": map[string]any{
				"currency_code": price.Currency,
				"value":         price.Value,
				"breakdown":     map[string]any{"item_total": price},
			},
			"items": []any{map[string]any{
				"name":        name,
				"quantity":    "1",
				"unit_amount": price,
				"category":    "DIGITAL_GOODS",
			}},
		}},
		"payment_source": map[string]any{"paypal": map[string]any{
			"experience_context": map[string]any{
				"brand_name":          "Dew",
				"locale":              paypalLocale(language),
				"shipping_preference": "NO_SHIPPING",
				"user_action":         "PAY_NOW",
				"return_url":          paypalReturnURL + "return",
				"cancel_url":          paypalReturnURL + "cancel",
			},
		}},
	})
}

// paypalCreate opens the order at PayPal and returns its ID and the page where
// the buyer pays.
func paypalCreate(ctx context.Context, merchant settings.PayPal, order paypalOrder, language string) (string, string, error) {
	body, err := paypalOrderBody(order, language)
	if err != nil {
		return "", "", err
	}
	var remote paypalRemoteOrder
	err = paypalCall(ctx, merchant, http.MethodPost, "/v2/checkout/orders", order.ID, body, &remote)
	if err != nil {
		return "", "", err
	}
	for _, link := range remote.Links {
		if link.Rel != "payer-action" && link.Rel != "approve" {
			continue
		}
		if paypalValidID(remote.ID) && paypalCheckoutLink(link.Href) {
			return remote.ID, link.Href, nil
		}
	}
	return "", "", errors.New("PayPal payment page missing")
}

func paypalValidID(id string) bool {
	if id == "" || len(id) > 36 {
		return false
	}
	for _, letter := range id {
		if (letter < 'A' || letter > 'Z') && (letter < '0' || letter > '9') {
			return false
		}
	}
	return true
}

func paypalCheckoutLink(link string) bool {
	parsed, err := url.Parse(link)
	return err == nil && parsed.Scheme == "https" && parsed.Host == "www.paypal.com" && parsed.User == nil
}

func paypalRead(ctx context.Context, merchant settings.PayPal, id string) (paypalRemoteOrder, error) {
	var remote paypalRemoteOrder
	err := paypalCall(ctx, merchant, http.MethodGet, "/v2/checkout/orders/"+id, "", nil, &remote)
	return remote, err
}

func paypalCapture(ctx context.Context, merchant settings.PayPal, order paypalOrder) error {
	var remote paypalRemoteOrder
	path := "/v2/checkout/orders/" + order.ProviderID + "/capture"
	err := paypalCall(ctx, merchant, http.MethodPost, path, order.ID+"-pay", []byte("{}"), &remote)
	if errors.Is(err, errPayPalRejected) {
		// A declined card or a finished order: the next read tells which.
		return nil
	}
	return err
}

// paypalVerifyEvent asks PayPal whether it sent this webhook. The event must
// reach PayPal byte for byte, so it is not encoded again.
func paypalVerifyEvent(ctx context.Context, merchant settings.PayPal, header http.Header, event []byte) error {
	fields, err := json.Marshal(map[string]string{
		"auth_algo":         header.Get("Paypal-Auth-Algo"),
		"cert_url":          header.Get("Paypal-Cert-Url"),
		"transmission_id":   header.Get("Paypal-Transmission-Id"),
		"transmission_sig":  header.Get("Paypal-Transmission-Sig"),
		"transmission_time": header.Get("Paypal-Transmission-Time"),
		"webhook_id":        merchant.WebhookID,
	})
	if err != nil {
		return err
	}
	var body bytes.Buffer
	body.Write(fields[:len(fields)-1])
	body.WriteString(`,"webhook_event":`)
	body.Write(event)
	body.WriteString("}")
	var answer struct {
		Status string `json:"verification_status"`
	}
	err = paypalCall(ctx, merchant, http.MethodPost, "/v1/notifications/verify-webhook-signature", "", body.Bytes(), &answer)
	if err != nil {
		return err
	}
	if answer.Status != "SUCCESS" {
		return errPayPalRejected
	}
	return nil
}
