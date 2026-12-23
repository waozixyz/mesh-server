# Dew with PayPal

Signed-in accounts can buy 100 to 5000 Dew with PayPal. It is off until the
node has the keys of a PayPal app.

## Turn it on

1. PayPal lists virtual in-game currencies among the sales that need its
   approval first. Ask PayPal before you sell Dew, or it may lock the account.
2. Create a Live app at https://developer.paypal.com/dashboard/applications/live
   with a PayPal business account.
3. Run `python3 scripts/configure-paypal.py --host root@NODE` in a terminal and
   enter the Client ID and the Secret. The script checks them, adds the webhook,
   stores everything in `/etc/mesh/paypal.json` and restarts the node.

`--off` turns PayPal off again and deletes the keys. The node reads the file
named by `MESH_PAYPAL_CREDENTIALS_FILE`:
`{"client_id": "…", "secret": "…", "webhook_id": "…"}`. It also needs
`MESH_TOKEN_DIRECT_PURCHASES_ENABLED`, the token issuer's private key and the
Monero rate.

## Price

Dew costs the same as with Monero: the configured Monero rate times the node's
public XMR/USD rate, rounded up to a cent. The buyer pays the price they saw if
it is within two percent of the current one. PayPal's fee comes out of the
seller's side. Without a fresh rate nothing is sold.

## API

All paths start with `/api/v1/tokens/purchases/paypal`.

| Request | Answer |
| --- | --- |
| `GET` with the account's bearer token | `{available, minimum_dew, maximum_dew, orders}`, with the latest three payments as `{id, status, dew, usd_cents, created_at}`. It also checks payments still under way. |
| `POST` `{dew, usd_cents, language}` with the bearer token | 201 `{id, dew, usd_cents, pay_url}`. 409 when the price changed, 429 above 10000 Dew a day or 20 tries an hour, 502 when PayPal does not answer. |
| `POST /webhook` from PayPal | 200 when settled or not about Dew, 401 for a false signature, 503 so that PayPal sends it again. |

A payment is `pending` while PayPal reviews it, then `credited`, `refunded` or
`failed`.

## Settlement

The order keeps the account, the Dew and the price before the buyer sees the
payment page. PayPal gets only a random order number, never the account.
After the buyer approves, the node compares the number, currency and amount,
collects the payment once and credits it in one transaction with the order.
The app, the webhook and a check every minute all lead there, so closing the
page or losing a webhook does not lose a payment.

A refund takes back the same share of the Dew, a reversed payment all of it.
This can leave a debt when the Dew is already spent. After a dispute that ends
in the seller's favor, give the Dew back by hand. Like Telegram Stars, Bitcoin
and Walt Pay, PayPal purchases give the inviter no commission.

## Test

`make test TEST_PACKAGES=./internal/server TEST_FLAGS='-run TestPayPal'` runs
against a fake PayPal. No test talks to PayPal or moves money.
