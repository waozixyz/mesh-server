package main

import (
	"strings"
)

type CollectionMatcher struct {
	AppID       string
	DisplayName string
	Prefix      string
	MatchPrefix string
	Wildcard    bool
	Specificity int
}

type MatchersResult struct {
	Value []CollectionMatcher
	Error Error
}

type collectionScopeRowsResult struct {
	Value *Rows
	Error Error
}

func collectionScopeQuery(Database importQueries, Context Context, Query string) collectionScopeRowsResult {
	var result collectionScopeRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query)
	return result
}

var MatchersSQL = `SELECT a.app_id,a.display_name,c.collection_prefix
FROM server_apps a
JOIN server_app_collections c ON c.app_id=a.app_id
ORDER BY a.app_id,c.collection_prefix
`

func collectionScopeLoad(database importQueries, context Context) MatchersResult {
	var result MatchersResult
	queried := collectionScopeQuery(database, context, `SELECT a.app_id,a.display_name,c.collection_prefix
FROM server_apps a
JOIN server_app_collections c ON c.app_id=a.app_id
ORDER BY a.app_id,c.collection_prefix
`)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	var values []CollectionMatcher
	for sqlNext(rows) {
		var matcher CollectionMatcher
		result.Error = rows.Scan(&matcher.AppID, &matcher.DisplayName, &matcher.Prefix)
		if result.Error != nil {
			return result
		}
		matcher.MatchPrefix = strings.TrimSuffix(matcher.Prefix, "*")
		matcher.Wildcard = matcher.MatchPrefix != matcher.Prefix
		matcher.Specificity = len(matcher.MatchPrefix)
		values = append(values, matcher)
	}
	result.Error = sqlRowsError(rows)
	if result.Error != nil {
		return result
	}
	result.Value = values
	return result
}

func collectionScopeBest(collection string, matchers []CollectionMatcher) *CollectionMatcher {
	var best *CollectionMatcher
	var index int64 = 0
	for index < int64(len(matchers)) {
		matcher := &(matchers[index])
		matches := collection == matcher.MatchPrefix
		if matcher.Wildcard {
			matches = strings.HasPrefix(collection, matcher.MatchPrefix)
		}
		if matches && (best == nil || matcher.Specificity > best.Specificity) {
			best = matcher
		}
		index++
	}
	return best
}
