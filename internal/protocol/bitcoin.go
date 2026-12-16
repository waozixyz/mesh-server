package protocol

type BitcoinRate struct {
	AtomicAmount int64 `json:"btc_atomic_units"`
	TokenUnits   int64 `json:"token_units"`
}

type BitcoinAddressResponse struct {
	AccountID             string      `json:"account_id"`
	AssetID               string      `json:"asset_id"`
	Network               string      `json:"network"`
	Address               string      `json:"address"`
	URI                   string      `json:"uri"`
	Rate                  BitcoinRate `json:"rate"`
	ConfirmationsRequired int64       `json:"confirmations_required"`
	MinimumAtomicAmount   int64       `json:"minimum_atomic_amount"`
}

type BitcoinDeposit struct {
	TxID           string        `json:"tx_id"`
	OutputIndex    int64         `json:"output_index"`
	AccountID      string        `json:"account_id,omitempty"`
	AmountAtomic   int64         `json:"amount_atomic"`
	TokenUnits     int64         `json:"token_units,omitempty"`
	BlockHeight    int64         `json:"block_height,omitempty"`
	Confirmations  int64         `json:"confirmations"`
	Status         string        `json:"status"`
	FirstSeenAt    string        `json:"first_seen_at"`
	ConfirmedAt    string        `json:"confirmed_at,omitempty"`
	CreditedAt     string        `json:"credited_at,omitempty"`
	Receipt        *TokenReceipt `json:"receipt,omitempty"`
	RateAtomic     int64         `json:"-"`
	RateTokenUnits int64         `json:"-"`
	ReceiptID      string        `json:"-"`
	Generation     int64         `json:"-"`
}

type BitcoinDepositsResponse struct {
	Deposits []BitcoinDeposit `json:"deposits"`
}
