package ledger

import (
	"errors"

	"mesh/internal/protocol"
)

func TokenShopTitle(action string) string {
	return tokenShopRulesTitle(action)
}

func TokenShopValidate(request protocol.TokenSpendRequest) error {
	problem := tokenShopRulesValidate(request.AppID, request.Action, request.IdempotencyKey, request.Amount, request.Metadata)
	if problem != "" {
		return errors.New(problem)
	}
	return nil
}
