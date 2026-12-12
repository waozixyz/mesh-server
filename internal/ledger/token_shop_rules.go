package ledger

import (
	"mesh/internal/authn"
	"mesh/internal/wire"
)

type ShopProduct struct {
	App   string
	Key   string
	Units int64
}

func tokenShopRulesTitle(action string) string {
	product := tokenShopRulesProduct(action)
	if product.App != "" {
		return product.App
	}
	if action == "wurm.coins" {
		return "wurm"
	}
	if action == "shovey.coins" {
		return "shovey"
	}
	return ""
}

func tokenShopRulesProduct(action string) ShopProduct {
	var p ShopProduct
	switch action {
	case "wurm.mint":
		p = ShopProduct{App: "wurm", Key: "skin-wurm-mint-v2", Units: 10000000}
	case "wurm.berry":
		p = ShopProduct{App: "wurm", Key: "skin-wurm-berry-v2", Units: 20000000}
	case "wurm.rose":
		p = ShopProduct{App: "wurm", Key: "skin-wurm-rose-v2", Units: 30000000}
	case "wurm.lunar-dragon":
		p = ShopProduct{App: "wurm", Key: "skin-wurm-lunar-dragon-v1", Units: 50000000}
	case "wurm.mountains":
		p = ShopProduct{App: "wurm", Key: "stage-wurm-mountains-v1", Units: 20000000}
	case "choano.pearl":
		p = ShopProduct{App: "choano", Key: "decoration-choano-pearl-v1", Units: 10000000}
	case "choano.flower":
		p = ShopProduct{App: "choano", Key: "decoration-choano-flower-v1", Units: 20000000}
	case "choano.wizard":
		p = ShopProduct{App: "choano", Key: "decoration-choano-wizard-v1", Units: 30000000}
	case "shovey.night":
		p = ShopProduct{App: "shovey", Key: "skin-shovey-night-v1", Units: 10000000}
	case "shovey.crystal":
		p = ShopProduct{App: "shovey", Key: "skin-shovey-crystal-v1", Units: 30000000}
	}
	return p
}

func tokenShopRulesValidate(app string, action string, key string, amount int64, metadata string) string {
	product := tokenShopRulesProduct(action)
	if action == "wurm.coins" || action == "shovey.coins" {
		prefix := wire.Cut(key, 45)
		title := wire.Cut(prefix.After, 45)
		pack := wire.Cut(title.After, 45)
		serial := wire.Cut(pack.After, 45)
		if prefix.Before != "coins" || !serial.Found || serial.After != "v1" {
			return "invalid shop coin key"
		}
		destination := &product.App
		appName := ""
		if action == "wurm.coins" {
			appName = "wurm"
		} else {
			appName = "shovey"
		}
		(*destination) = appName
		if title.Before != product.App {
			return "shop title mismatch"
		}
		switch pack.Before {
		case "1":
			product.Units = 2000000
		case "2":
			product.Units = 5000000
		case "3":
			product.Units = 10000000
		default:
			return "unknown shop coin pack"
		}
		if product.App == "shovey" {
			product.Units *= 5
		}
		sequence := authn.TokenPayloadParseInteger(serial.Before)
		if !sequence.IsOk || sequence.Value <= 0 || serial.Before[0] < 49 || serial.Before[0] > 57 {
			return "invalid shop coin sequence"
		}
		product.Key = key
	}
	if product.App == "" {
		if int64(len(wire.TrimPrefix(action, "wurm."))) != int64(len(action)) || (int64(len(wire.TrimPrefix(action, "shovey."))) != int64(len(action))) || (int64(len(wire.TrimPrefix(action, "choano."))) != int64(len(action))) {
			return "unknown shop product"
		}
		return ""
	}
	if app != product.App || amount != product.Units || key != product.Key || metadata != "" {
		return "shop product title, price or key mismatch"
	}
	return ""
}
