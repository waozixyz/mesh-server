package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"sort"

	"mesh/internal/ledger"
	"mesh/internal/protocol"
	"mesh/internal/settings"
)

const bitcoinDepositColumns = `tx_id,output_index,account_id,amount_atomic,token_units,block_height,confirmations,status,first_seen_at,confirmed_at,credited_at,receipt_id,rate_atomic_amount,rate_token_units,generation`

type bitcoinScanner interface{ Scan(...any) error }

func bitcoinScanDeposit(row bitcoinScanner) (protocol.BitcoinDeposit, error) {
	var d protocol.BitcoinDeposit
	err := row.Scan(&d.TxID, &d.OutputIndex, &d.AccountID, &d.AmountAtomic, &d.TokenUnits, &d.BlockHeight, &d.Confirmations, &d.Status, &d.FirstSeenAt, &d.ConfirmedAt, &d.CreditedAt, &d.ReceiptID, &d.RateAtomic, &d.RateTokenUnits, &d.Generation)
	return d, err
}

func bitcoinBindWallet(ctx context.Context, tx *sql.Tx, identity string) error {
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO bitcoin_wallet_identity(id,identity) VALUES(1,?1)", identity); err != nil {
		return err
	}
	var stored string
	if err := tx.QueryRowContext(ctx, "SELECT identity FROM bitcoin_wallet_identity WHERE id=1").Scan(&stored); err != nil {
		return err
	}
	if stored != identity {
		return errors.New("bitcoin wallet identity changed; refusing address/receipt reassignment")
	}
	return nil
}

func bitcoinStoredAddress(ctx context.Context, db *sql.DB, account, identity string) (string, error) {
	var address, stored, disabled string
	err := db.QueryRowContext(ctx, "SELECT address,wallet_identity,disabled_at FROM bitcoin_account_addresses WHERE account_id=?1", account).Scan(&address, &stored, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if stored != identity || disabled != "" {
		return "", errors.New("bitcoin address is unavailable for this account/wallet")
	}
	if !bitcoinAddressValid(address) {
		return "", errors.New("invalid stored Bitcoin address")
	}
	return address, nil
}

func bitcoinSaveAddress(ctx context.Context, db *sql.DB, account, identity, address, allocation string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := bitcoinBindWallet(ctx, tx, identity); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO bitcoin_account_addresses(account_id,address,wallet_identity,allocation_id)
 SELECT ?1,?2,?3,?4 WHERE EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)
 AND NOT EXISTS(SELECT 1 FROM server_account_tombstones WHERE user_id_hash=?1)`, account, address, identity, allocation)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("bitcoin receiving account no longer exists")
	}
	return tx.Commit()
}

func bitcoinListDeposits(ctx context.Context, db *sql.DB, account string) ([]protocol.BitcoinDeposit, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+bitcoinDepositColumns+" FROM bitcoin_deposits WHERE account_id=?1 ORDER BY first_seen_at DESC,tx_id,output_index LIMIT 100", account)
	if err != nil {
		return nil, err
	}
	deposits := make([]protocol.BitcoinDeposit, 0)
	for rows.Next() {
		d, err := bitcoinScanDeposit(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		deposits = append(deposits, d)
	}
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil {
		return nil, err
	}
	for i := range deposits {
		if deposits[i].ReceiptID == "" {
			continue
		}
		receipt := tokenLedgerByID(db, ctx, deposits[i].ReceiptID)
		if receipt.Error != nil {
			return nil, receipt.Error
		}
		if !receipt.Found {
			return nil, errors.New("bitcoin deposit receipt missing")
		}
		deposits[i].Receipt = &receipt.Value
	}
	return deposits, nil
}

func bitcoinOutpoint(txid string, index int64) string { return fmt.Sprintf("%s:%d", txid, index) }

// One synchronized wallet snapshot and all associated signed ledger mutations
// commit together. Persisted rates never change when a pending receipt is polled.
func bitcoinApplySnapshot(ctx context.Context, db *sql.DB, cfg settings.Config, identity string, height int64, coins map[string]bitcoinCoin, rate protocol.BitcoinRate) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := bitcoinBindWallet(ctx, tx, identity); err != nil {
		return err
	}
	owners := make(map[string]string)
	active := make(map[string]bool)
	rows, err := tx.QueryContext(ctx, `SELECT b.address,b.account_id,(b.disabled_at='' AND u.user_id_hash IS NOT NULL) FROM bitcoin_account_addresses b LEFT JOIN server_users u ON u.user_id_hash=b.account_id
 WHERE b.wallet_identity=?1`, identity)
	if err != nil {
		return err
	}
	for rows.Next() {
		var address, account string
		var enabled bool
		if err := rows.Scan(&address, &account, &enabled); err != nil {
			_ = rows.Close()
			return err
		}
		owners[address] = account
		active[address] = enabled
	}
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil {
		return err
	}
	deposits := make(map[string]protocol.BitcoinDeposit)
	rows, err = tx.QueryContext(ctx, "SELECT "+bitcoinDepositColumns+" FROM bitcoin_deposits")
	if err != nil {
		return err
	}
	for rows.Next() {
		d, err := bitcoinScanDeposit(rows)
		if err != nil {
			_ = rows.Close()
			return err
		}
		deposits[bitcoinOutpoint(d.TxID, d.OutputIndex)] = d
	}
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil {
		return err
	}
	for key, coin := range coins {
		if _, exists := deposits[key]; exists || !active[coin.Address] {
			continue
		}
		deposits[key] = protocol.BitcoinDeposit{TxID: coin.TxID, OutputIndex: coin.Index, AccountID: owners[coin.Address], AmountAtomic: coin.Amount}
	}
	keys := make([]string, 0, len(deposits))
	for key := range deposits {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	issuer := tokenPolicyIssuer(cfg, ledger.ErrTokenIssuerReadOnly)
	// Mark every affected credit before processing any reversal/credit. A held
	// account cannot spend a still-unreversed credit after a partial reorg sweep.
	for _, key := range keys {
		d := deposits[key]
		coin, found := coins[key]
		valid := found && owners[coin.Address] == d.AccountID && coin.Amount == d.AmountAtomic && coin.Confirmed && coin.Confirmations >= cfg.BitcoinConfirmationsRequired
		if d.ReceiptID != "" && !valid {
			if _, err := tx.ExecContext(ctx, "UPDATE bitcoin_deposits SET status='reorg_hold' WHERE tx_id=?1 AND output_index=?2", d.TxID, d.OutputIndex); err != nil {
				return err
			}
		}
	}
	// Authoritative reorg holds must survive a temporarily unavailable signing
	// key. No balance mutation proceeds until the configured issuer is usable.
	if issuer.Error != nil {
		if err := tx.Commit(); err != nil {
			return err
		}
		return issuer.Error
	}
	for _, key := range keys {
		d := deposits[key]
		coin, found := coins[key]
		matches := found && owners[coin.Address] == d.AccountID && coin.Amount == d.AmountAtomic
		confirmed := matches && coin.Confirmed && coin.Confirmations >= cfg.BitcoinConfirmationsRequired
		d.Confirmations = 0
		d.BlockHeight = 0
		if matches {
			d.Confirmations = coin.Confirmations
			if coin.Confirmed {
				d.BlockHeight = height - coin.Confirmations + 1
			}
		}
		if d.ReceiptID != "" {
			if confirmed {
				d.Status = "credited"
			} else {
				d.Status = "reorg_hold"
				reversed, err := bitcoinReverseDeposit(ctx, tx, issuer.Value, d)
				if err != nil {
					return err
				}
				if reversed {
					d.Status = "reversed"
					d.ReceiptID = ""
					d.Generation++
				}
			}
		} else {
			d.Status = "confirming"
			if !matches {
				d.Status = "missing"
			}
			if d.RateAtomic == 0 && rate.AtomicAmount > 0 && rate.TokenUnits > 0 {
				d.RateAtomic = rate.AtomicAmount
				d.RateTokenUnits = rate.TokenUnits
				d.TokenUnits, err = bitcoinTokenUnits(d.AmountAtomic, rate)
				if err != nil {
					return err
				}
			}
			if matches && (d.AmountAtomic < cfg.BitcoinMinimumAtomicAmount || d.RateAtomic > 0 && d.TokenUnits == 0) {
				d.Status = "below_minimum"
			} else if confirmed && active[coin.Address] {
				d.Status = "awaiting_rate"
				if d.RateAtomic > 0 {
					event := ledger.TokenEventInput{AccountID: d.AccountID, EventType: "credit", AmountDelta: d.TokenUnits, SourceType: "bitcoin_account", SourceRef: fmt.Sprintf("%s:%d", key, d.Generation)}
					credited := tokenLedgerCreditPaymentTx(tx, ctx, issuer.Value, "bitcoin_account", event.SourceRef, event, ledger.ErrTokenIssuerReadOnly)
					if credited.Error != nil {
						return credited.Error
					}
					d.ReceiptID = credited.Value.ReceiptID
					d.Status = "credited"
				}
			}
		}
		if err := bitcoinWriteDeposit(ctx, tx, d); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func bitcoinReverseDeposit(ctx context.Context, tx *sql.Tx, signer ed25519.PrivateKey, d protocol.BitcoinDeposit) (bool, error) {
	available := tokenLedgerAvailableTx(tx, ctx, d.AccountID, "", "bitcoin_reorg", "")
	if available.Error != nil {
		return false, available.Error
	}
	if available.Value < d.TokenUnits {
		return false, nil
	}
	key := fmt.Sprintf("bitcoin_reorg:%s:%d:%d", d.TxID, d.OutputIndex, d.Generation)
	event := ledger.TokenEventInput{AccountID: d.AccountID, EventType: "debit", AmountDelta: -d.TokenUnits, SourceType: "bitcoin_reorg", SourceRef: key}
	spent := tokenLedgerSpendTx(tx, ctx, signer, event, key, ledger.ErrTokenIssuerReadOnly)
	return spent.Error == nil, spent.Error
}

func bitcoinWriteDeposit(ctx context.Context, tx *sql.Tx, d protocol.BitcoinDeposit) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO bitcoin_deposits(tx_id,output_index,account_id,amount_atomic,token_units,block_height,confirmations,status,receipt_id,rate_atomic_amount,rate_token_units,generation,confirmed_at,credited_at)
 VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,CASE WHEN ?9<>'' THEN CURRENT_TIMESTAMP ELSE '' END,CASE WHEN ?9<>'' THEN CURRENT_TIMESTAMP ELSE '' END)
 ON CONFLICT(tx_id,output_index) DO UPDATE SET token_units=excluded.token_units,block_height=excluded.block_height,confirmations=excluded.confirmations,status=excluded.status,receipt_id=excluded.receipt_id,rate_atomic_amount=excluded.rate_atomic_amount,rate_token_units=excluded.rate_token_units,generation=excluded.generation,
 confirmed_at=CASE WHEN bitcoin_deposits.confirmed_at='' THEN excluded.confirmed_at ELSE bitcoin_deposits.confirmed_at END,
 credited_at=CASE WHEN bitcoin_deposits.credited_at='' THEN excluded.credited_at ELSE bitcoin_deposits.credited_at END,updated_at=CURRENT_TIMESTAMP`, d.TxID, d.OutputIndex, d.AccountID, d.AmountAtomic, d.TokenUnits, d.BlockHeight, d.Confirmations, d.Status, d.ReceiptID, d.RateAtomic, d.RateTokenUnits, d.Generation)
	return err
}
