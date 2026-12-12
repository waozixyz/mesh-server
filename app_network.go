package main

type appNetworkRowsResult struct {
	Value *Rows
	Error Error
}

func appNetworkQuery(Database *Database, Context Context, Query string) appNetworkRowsResult {
	var result appNetworkRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query)
	return result
}

func appNetworkAllowed(scope NetworkScope, value AppManifest) bool {
	if !value.LANOnly {
		return len(value.LANNetworks) == 0
	}
	if !scope.LANOnly || !networkScopeValidNetworks(value.LANNetworks) || !networkScopeValidNetworks(scope.Networks) {
		return false
	}
	for _, allowed := range scope.Networks {
		child := networkScopeParseCIDR(allowed)
		found := false
		for _, declared := range value.LANNetworks {
			parent := networkScopeParseCIDR(declared)
			if networkScopeContains(parent.Network, networkScopeNetworkIP(child.Network)) && networkScopeNarrower(child.Network, parent.Network) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func appNetworkStoredAllowed(scope NetworkScope, database *Database, context Context) Error {
	queried := appNetworkQuery(database, context, "SELECT manifest_json FROM server_app_manifests")
	if queried.Error != nil {
		return queried.Error
	}
	defer ignoreCleanupError(queried.Value.Close)
	for sqlNext(queried.Value) {
		encoded := ""
		err := queried.Value.Scan(&encoded)
		if err != nil {
			return err
		}
		var value AppManifest
		err = jsonUnmarshal([]byte(encoded), &value)
		if err != nil {
			return err
		}
		if !appNetworkAllowed(scope, value) {
			return errorsNew("stored app manifest forbids this node network scope")
		}
	}
	return sqlRowsError(queried.Value)
}
