package main

import "strings"

func meshPolicyIncludesData(policy *NodeSyncPolicy, dataType string) bool {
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

func meshPolicyInverse(policy NodeSyncPolicy) NodeSyncPolicy {
	inverse := policy
	direction := configValuesSyncDirection(policy.Direction)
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

func meshPolicyValidInbound(policy NodeSyncPolicy) bool {
	for _, account := range policy.Accounts {
		if !identityValidUserID(account) {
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

func meshPolicyAllowsPull(policy *NodeSyncPolicy) bool {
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
		var value_0 = &allowed
		value_1 := strings.ToLower(strings.TrimSpace(value))
		value_3 := true
		if (*value_0) == nil {
			(*value_0) = make(map[string]bool)
		}
		(*value_0)[value_1] = value_3
	}
	for _, value := range requested {
		if !allowed[strings.ToLower(strings.TrimSpace(value))] {
			return false
		}
	}
	return true
}

func meshPolicyAllowsOperation(approved NodeSyncPolicy, requested NodeSyncPolicy, operation string) bool {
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

func meshPolicyAllowsRecord(policy NodeSyncPolicy, matchers []CollectionMatcher, collection string) bool {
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

func meshPolicyAllowsAccount(policy NodeSyncPolicy, account string) bool {
	if !identityValidUserID(account) {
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
