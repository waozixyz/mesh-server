package main

func tokenShopTitle(action string) string {
	return tokenShopRulesTitle(action)
}

func tokenShopValidate(request TokenSpendRequest) Error {
	problem := tokenShopRulesValidate(request.AppID, request.Action, request.IdempotencyKey, request.Amount, request.Metadata)
	if problem != "" {
		return errorsNew(problem)
	}
	return nil
}
