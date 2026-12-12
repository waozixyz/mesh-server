package server

import (
	"strings"

	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/wire"
)

func meshPolicyIncludesData(policy *protocol.NodeSyncPolicy, dataType string) bool {
	if policy == nil || len(policy.Data) == 0 {
		return true
	}
	for _, item := range policy.Data {
		if strings.EqualFold(strings.TrimSpace(item),
			dataType) {
			return true
		}
	}
	return false
}

func meshPolicyInverse(policy protocol.NodeSyncPolicy) protocol.NodeSyncPolicy {
	inverse := policy
	direction := settings.SyncDirection(policy.Direction)
	switch direction {
	case "pull":
		inverse.Direction = "push"
	case "push":
		inverse.Direction = "pull"
	default:
		inverse.Direction = direction
	}
	return inverse
}

func meshPolicyValidInbound(policy protocol.NodeSyncPolicy) bool {
	for _, account := range policy.Accounts {
		if !wire.ValidUserID(account) {
			return false
		}
	}
	if len(policy.Data) == 0 {
		return false
	}
	hasRecords := meshPolicyIncludesData(&policy, "encrypted_records") && (len(policy.Apps) > 0 || len(policy.Collections) > 0)
	hasNames := meshPolicyIncludesData(&policy, "names") && len(policy.Spaces) > 0
	hasAppRegistry := meshPolicyIncludesData(&policy, "app_registry") && len(policy.Apps) > 0
	return hasRecords || hasNames || hasAppRegistry
}

func meshPolicyAllowsPull(policy *protocol.NodeSyncPolicy) bool {
	if policy == nil {
		return false
	}
	direction := strings.ToLower(strings.TrimSpace(policy.Direction))
	if direction != "pull" && direction != "bidirectional" {
		return false
	}
	return meshPolicyIncludesData(policy, "encrypted_records") || meshPolicyIncludesData(policy, "names") || meshPolicyIncludesData(policy, "app_registry")
}

func meshPolicyContains(approved []string, requested []string) bool {
	if len(requested) == 0 {
		return true
	}
	var allowed map[string]bool
	for _, value := range approved {
		if allowed == nil {
			allowed = make(map[string]bool)
		}
		allowed[strings.ToLower(strings.TrimSpace(value))] = true
	}
	for _, value := range requested {
		if !allowed[strings.ToLower(strings.TrimSpace(value))] {
			return false
		}
	}
	return true
}

func meshPolicyAllowsOperation(approved protocol.NodeSyncPolicy, requested protocol.NodeSyncPolicy, operation string) bool {
	if operation != "export" && operation != "import" {
		return false
	}
	direction := strings.ToLower(strings.TrimSpace(approved.Direction))
	if operation == "export" && direction != "push" && direction != "bidirectional" {
		return false
	}
	if operation == "import" && direction != "pull" && direction != "bidirectional" {
		return false
	}
	if len(approved.Accounts) > 0 && len(requested.Accounts) == 0 {
		return false
	}
	if !meshPolicyContains(approved.Accounts, requested.Accounts) && len(approved.Accounts) > 0 {
		return false
	}
	if len(approved.Apps) > 0 && len(requested.Apps) == 0 {
		return false
	}
	if len(approved.Collections) > 0 && len(requested.Collections) == 0 {
		return false
	}
	if len(approved.Spaces) > 0 && len(requested.Spaces) == 0 {
		return false
	}
	if len(approved.Data) > 0 && len(requested.Data) == 0 {
		return false
	}
	return meshPolicyContains(approved.Apps, requested.Apps) && meshPolicyContains(approved.Collections, requested.Collections) && meshPolicyContains(approved.Spaces, requested.Spaces) && meshPolicyContains(approved.Data, requested.Data)
}

func meshPolicyCollectionAllowed(allowed []string, collection string) bool {
	for _, pattern := range allowed {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		if strings.HasSuffix(pattern, ".*") {
			if strings.HasPrefix(collection, strings.TrimSuffix(pattern, "*")) {
				return true
			}
			continue
		}
		if collection == pattern {
			return true
		}
	}
	return false
}

func meshPolicyAllowsRecord(policy protocol.NodeSyncPolicy, matchers []CollectionMatcher, collection string) bool {
	if len(policy.Collections) > 0 && !meshPolicyCollectionAllowed(policy.Collections, collection) {
		return false
	}
	if len(policy.Apps) == 0 {
		return true
	}
	matcher := collectionScopeBest(collection, matchers)
	if matcher == nil {
		return false
	}
	for _, app := range policy.Apps {
		if strings.EqualFold(strings.TrimSpace(app),
			matcher.AppID) {
			return true
		}
	}
	return false
}

func meshPolicyAllowsAccount(policy protocol.NodeSyncPolicy, account string) bool {
	if !wire.ValidUserID(account) {
		return false
	}
	if len(policy.Accounts) == 0 {
		return true
	}
	for _, allowed := range policy.Accounts {
		if allowed == account {
			return true
		}
	}
	return false
}
