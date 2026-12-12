package settings

import (
	"strconv"
	"strings"

	"mesh/internal/protocol"
)

type cutResult struct {
	Before string
	After  string
	Found  bool
}

type integerResult struct {
	Value int64
	Error error
}

func cut(value string, separator string) cutResult {
	var result cutResult
	result.Before, result.After, result.Found = strings.Cut(value, separator)
	return result
}

func configValuesParseInt(value string, base int, bits int) integerResult {
	var result integerResult
	result.Value, result.Error = strconv.ParseInt(value, base, bits)
	return result
}

func Bool(value string, fallback bool) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "" {
		return fallback
	}
	return normalized == "1" || normalized == "true" || normalized == "yes" || normalized == "on"
}

func SyncDirection(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == "pull" || normalized == "receive" || normalized == "from_peer" || normalized == "from-peer" {
		return "pull"
	}
	if normalized == "push" || normalized == "send" || normalized == "to_peer" || normalized == "to-peer" {
		return "push"
	}
	if normalized == "bidirectional" || normalized == "both" || normalized == "mirror" || normalized == "readwrite" || normalized == "read-write" {
		return "bidirectional"
	}
	if normalized == "none" || normalized == "off" || normalized == "disabled" || normalized == "false" || normalized == "0" || normalized == "no" {
		return "none"
	}
	return normalized
}

func syncList(value string) []string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(value, "|", "+"), " ", "+")
	var seen map[string]bool
	var result []string
	items := strings.Split(normalized, "+")
	for _, item := range items {
		entry := strings.TrimSpace(item)
		if entry == "" || seen[entry] {
			continue
		}
		if seen == nil {
			seen = make(map[string]bool)
		}
		seen[entry] = true
		result = append(result, entry)
	}
	return result
}

func syncPolicy(fields []string) *protocol.NodeSyncPolicy {
	var policy protocol.NodeSyncPolicy
	for _, field := range fields {
		parts := cut(strings.TrimSpace(field), "=")
		if !parts.Found {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts.Before))
		value := strings.TrimSpace(parts.After)
		switch key {
		case "sync", "mode", "direction":
			policy.Direction = SyncDirection(value)
		case "app", "apps", "app_id", "app_ids":
			policy.Apps = syncList(value)
		case "collection", "collections":
			policy.Collections = syncList(value)
		case "space", "spaces", "space_id", "space_ids":
			policy.Spaces = syncList(value)
		case "data", "type", "types":
			policy.Data = syncList(value)
		case "enabled":
			if !Bool(value, true) {
				policy.Direction = "none"
			}
		}
	}
	if policy.Direction == "" && len(policy.Apps) == 0 && len(policy.Collections) == 0 && len(policy.Spaces) == 0 && len(policy.Data) == 0 {
		return nil
	}
	if policy.Direction == "" {
		policy.Direction = "bidirectional"
	}
	result := new(protocol.NodeSyncPolicy)
	*(result) = policy
	return result
}

func Peers(raw string) []protocol.NodePeer {
	normalized := strings.TrimSpace(raw)
	var result []protocol.NodePeer
	if normalized == "" {
		return result
	}
	var seen map[string]bool
	items := strings.Split(normalized, ",")
	for _, rawItem := range items {
		item := strings.TrimSpace(rawItem)
		if item == "" {
			continue
		}
		name := ""
		url := item
		var policyFields []string
		fields := strings.Split(item, ";")
		if len(fields) > 1 {
			url = strings.TrimSpace(fields[0])
			policyFields = fields[1:int64(len(fields)):int64(len(fields))]
		}
		named := cut(url, "=")
		if !named.Found {
			named = cut(url, "|")
		}
		if named.Found {
			name = strings.TrimSpace(named.Before)
			url = named.After
		}
		url = strings.TrimRight(strings.TrimSpace(url), "/")
		if url == "" || seen[url] {
			continue
		}
		if seen == nil {
			seen = make(map[string]bool)
		}
		seen[url] = true
		var peer protocol.NodePeer
		peer.Name = name
		peer.URL = url
		peer.Sync = syncPolicy(policyFields)
		result = append(result, peer)
	}
	return result
}

func Products(raw string) map[string]protocol.TokenProduct {
	result := make(map[string]protocol.TokenProduct)
	items := strings.Split(raw, ",")
	for _, item := range items {
		parts := strings.Split(strings.TrimSpace(item), ":")
		if len(parts) < 2 || len(parts) > 3 || parts[0] == "" {
			continue
		}
		units := configValuesParseInt(parts[1], 10, 64)
		if units.Error != nil || units.Value <= 0 {
			continue
		}
		var product protocol.TokenProduct
		product.ProductID = parts[0]
		product.TokenUnits = units.Value
		if len(parts) == 3 {
			atomic := configValuesParseInt(parts[2], 10, 64)
			if atomic.Error == nil && atomic.Value > 0 {
				product.MoneroAtomicAmount = atomic.Value
			}
		}
		result[product.ProductID] = product
	}
	return result
}

func StarsPrices(raw string) map[string]protocol.TelegramStarsPrice {
	result := make(map[string]protocol.TelegramStarsPrice)
	for _, item := range strings.Split(raw, ",") {
		pair := strings.Split(strings.TrimSpace(item), ":")
		if len(pair) != 2 || pair[0] == "" {
			continue
		}
		product := pair[0]
		stars, err := strconv.ParseInt(pair[1], 10, 64)
		if err != nil || stars <= 0 || stars > 9007199254740991 || result[product].Amount != 0 {
			// Conflicting entries must keep the product unavailable.
			stars = -1
		}
		result[product] = protocol.TelegramStarsPrice{Amount: stars}
	}
	return result
}
