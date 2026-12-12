package main

func appGrantRulesValid(source string, target string, prefix string, permission string) bool {
	return identityValidNamespace(source) && identityValidNamespace(target) && scopeValidCollectionPrefix(prefix) && permission == "read"
}
