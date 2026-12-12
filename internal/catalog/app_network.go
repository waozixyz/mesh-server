package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"mesh/internal/dbutil"
	"mesh/internal/netutil"
)

type appNetworkRowsResult struct {
	Value *sql.Rows
	Error error
}

func appNetworkQuery(database *sql.DB, ctx context.Context, query string) appNetworkRowsResult {
	var result appNetworkRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query)
	return result
}

func AppNetworkAllowed(scope netutil.NetworkScope, value AppManifest) bool {
	if !value.LANOnly {
		return len(value.LANNetworks) == 0
	}
	if !scope.LANOnly || !netutil.ValidNetworks(value.LANNetworks) || !netutil.ValidNetworks(scope.Networks) {
		return false
	}
	for _, allowed := range scope.Networks {
		child := netutil.ParseCIDR(allowed)
		found := false
		for _, declared := range value.LANNetworks {
			parent := netutil.ParseCIDR(declared)
			if netutil.Contains(parent.Network, netutil.NetworkIP(child.Network)) && netutil.Narrower(child.Network, parent.Network) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func AppNetworkStoredAllowed(scope netutil.NetworkScope, database *sql.DB, ctx context.Context) error {
	queried := appNetworkQuery(database, ctx, "SELECT manifest_json FROM server_app_manifests")
	if queried.Error != nil {
		return queried.Error
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	for queried.Value.Next() {
		encoded := ""
		err := queried.Value.Scan(&encoded)
		if err != nil {
			return err
		}
		var value AppManifest
		err = json.Unmarshal([]byte(encoded), &value)
		if err != nil {
			return err
		}
		if !AppNetworkAllowed(scope, value) {
			return errors.New("stored app manifest forbids this node network scope")
		}
	}
	return queried.Value.Err()
}
