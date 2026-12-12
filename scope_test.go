package main

import (
	"testing"
)

type PrefixCase struct {
	Prefix string
	Valid  bool
}

type OwnerCase struct {
	AppID      string
	Prefix     string
	Visibility string
	Owns       bool
}

type MatchCase struct {
	Collection string
	Prefix     string
	Matches    bool
}

func scopeTestCollectionScopeContracts(test *Test) {
	prefixes := [16]PrefixCase{PrefixCase{Prefix: "inbe.habits", Valid: true}, PrefixCase{Prefix: "inbe.habit_days", Valid: true}, PrefixCase{Prefix: "inbe.sessions", Valid: true}, PrefixCase{Prefix: "account.v1.*", Valid: true}, PrefixCase{Prefix: "account.v1.profile", Valid: true}, PrefixCase{Prefix: "private.ukuvota.v1.records.*", Valid: true}, PrefixCase{Prefix: "friends.ukuvota.v9999.records", Valid: true}, PrefixCase{Prefix: " public.ukuvota.v1.records.* ", Valid: true}, PrefixCase{Prefix: "private.ukuvota.v1.*", Valid: true}, PrefixCase{Prefix: "", Valid: false}, PrefixCase{Prefix: "account.v0.*", Valid: false}, PrefixCase{Prefix: "account.v1.profile.*", Valid: false}, PrefixCase{Prefix: "private.ukuvota.v10000.*", Valid: false}, PrefixCase{Prefix: "private.ukuvota.v1..*", Valid: false}, PrefixCase{Prefix: "private.ukuvota.*", Valid: false}, PrefixCase{Prefix: "private.ukuvota.v1.records*", Valid: false}}
	for _, item := range prefixes {
		actual := scopeValidCollectionPrefix(item.Prefix)
		if actual != item.Valid {
			arguments := [3]any{item.Prefix, actual, item.Valid}
			testingTestFatalf(test, "prefix %q: got %v, want %v", arguments[:3:3])
		}
	}
	var value_2 [6]OwnerCase
	value_2[0] = OwnerCase{AppID: "ukuvota", Prefix: "private.ukuvota.v1.records.*", Visibility: "private", Owns: true}
	value_2[1] = OwnerCase{AppID: "ukuvota", Prefix: "private.other.v1.records.*", Visibility: "private", Owns: false}
	value_2[2] = OwnerCase{AppID: "ukuvota", Prefix: "public.ukuvota.v1.records.*", Visibility: "private", Owns: false}
	value_2[3] = OwnerCase{AppID: "inbe", Prefix: "inbe.habits", Visibility: "private", Owns: true}
	value_2[4] = OwnerCase{AppID: "inbe", Prefix: "inbe.habits", Visibility: "public", Owns: false}
	value_2[5] = OwnerCase{AppID: "ukuvota", Prefix: "inbe.habits", Visibility: "private", Owns: false}
	owners := value_2
	for _, item := range owners {
		collection := AppCollection{CollectionPrefix: item.Prefix, Visibility: item.Visibility}
		actual := scopeAppOwnsDeclaredScope(item.AppID, collection)
		if actual != item.Owns {
			arguments := [4]any{item.AppID, collection, actual, item.Owns}
			testingTestFatalf(test, "app %q scope %#v: got %v, want %v", arguments[:4:4])
		}
	}
}

func TestContractCollectionScopeContracts(export_arg_0 *testing.T) {
	scopeTestCollectionScopeContracts(export_arg_0)
}

func scopeTestCollectionPrefixesKeepBoundariesAndSQLEscapes(test *Test) {
	var value_0 [5]MatchCase
	value_0[0] = MatchCase{Collection: "private.app.v1.records", Prefix: "private.app.v1.records", Matches: true}
	value_0[1] = MatchCase{Collection: "private.app.v1.records.one", Prefix: "private.app.v1.records.*", Matches: true}
	value_0[2] = MatchCase{Collection: "private.app.v1.records", Prefix: "private.app.v1.records.*", Matches: false}
	value_0[3] = MatchCase{Collection: "private.app.v1.records_extra.one", Prefix: "private.app.v1.records.*", Matches: false}
	value_0[4] = MatchCase{Collection: "private.other.v1.records.one", Prefix: "private.app.v1.records.*", Matches: false}
	matches := value_0
	for _, item := range matches {
		actual := scopeCollectionMatchesPrefix(item.Collection, item.Prefix)
		if actual != item.Matches {
			arguments := [4]any{item.Collection, item.Prefix, actual, item.Matches}
			testingTestFatalf(test, "collection %q prefix %q: got %v, want %v", arguments[:4:4])
		}
	}
	pattern := scopeLikePatternForCollectionPrefix("private.app_name.v1.rec%\\ords.*")
	escaped := string(pattern.Data[0:pattern.Count])
	if escaped != "private.app\\_name.v1.rec\\%\\\\ords.%" {
		arguments := [1]any{escaped}
		testingTestFatalf(test, "SQL wildcard escaping = %q", arguments[:1:1])
	}
	collections := [1]AppCollection{AppCollection{CollectionPrefix: "private.app.v1.records.*"}}
	var empty []AppCollection
	if !scopeDeclaresCollection(collections[:1:1], (collections[0]).CollectionPrefix) || scopeDeclaresCollection(empty, (collections[0]).CollectionPrefix) || scopeDeclaresCollection(collections[:1:1], "private.other.v1.records.*") {
		testingTestFatal(test, "declared collection matching changed")
	}
}

func TestContractCollectionPrefixesKeepBoundariesAndSQLEscapes(export_arg_0 *testing.T) {
	scopeTestCollectionPrefixesKeepBoundariesAndSQLEscapes(export_arg_0)
}
