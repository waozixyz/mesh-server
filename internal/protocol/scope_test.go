package protocol

import "testing"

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

func scopeTestCollectionScopeContracts(test *testing.T) {
	prefixes := [16]PrefixCase{PrefixCase{Prefix: "inbe.habits", Valid: true}, PrefixCase{Prefix: "inbe.habit_days", Valid: true}, PrefixCase{Prefix: "inbe.sessions", Valid: true}, PrefixCase{Prefix: "account.v1.*", Valid: true}, PrefixCase{Prefix: "account.v1.profile", Valid: true}, PrefixCase{Prefix: "private.ukuvota.v1.records.*", Valid: true}, PrefixCase{Prefix: "friends.ukuvota.v9999.records", Valid: true}, PrefixCase{Prefix: " public.ukuvota.v1.records.* ", Valid: true}, PrefixCase{Prefix: "private.ukuvota.v1.*", Valid: true}, PrefixCase{Prefix: "", Valid: false}, PrefixCase{Prefix: "account.v0.*", Valid: false}, PrefixCase{Prefix: "account.v1.profile.*", Valid: false}, PrefixCase{Prefix: "private.ukuvota.v10000.*", Valid: false}, PrefixCase{Prefix: "private.ukuvota.v1..*", Valid: false}, PrefixCase{Prefix: "private.ukuvota.*", Valid: false}, PrefixCase{Prefix: "private.ukuvota.v1.records*", Valid: false}}
	for _, item := range prefixes {
		actual := ScopeValidCollectionPrefix(item.Prefix)
		if actual != item.Valid {
			arguments := [3]any{item.Prefix, actual, item.Valid}
			test.Fatalf("prefix %q: got %v, want %v", arguments[:3:3]...)
		}
	}
	var owners [6]OwnerCase
	owners[0] = OwnerCase{AppID: "ukuvota", Prefix: "private.ukuvota.v1.records.*", Visibility: "private", Owns: true}
	owners[1] = OwnerCase{AppID: "ukuvota", Prefix: "private.other.v1.records.*", Visibility: "private", Owns: false}
	owners[2] = OwnerCase{AppID: "ukuvota", Prefix: "public.ukuvota.v1.records.*", Visibility: "private", Owns: false}
	owners[3] = OwnerCase{AppID: "inbe", Prefix: "inbe.habits", Visibility: "private", Owns: true}
	owners[4] = OwnerCase{AppID: "inbe", Prefix: "inbe.habits", Visibility: "public", Owns: false}
	owners[5] = OwnerCase{AppID: "ukuvota", Prefix: "inbe.habits", Visibility: "private", Owns: false}
	for _, item := range owners {
		collection := AppCollection{CollectionPrefix: item.Prefix, Visibility: item.Visibility}
		actual := ScopeAppOwnsDeclaredScope(item.AppID, collection)
		if actual != item.Owns {
			arguments := [4]any{item.AppID, collection, actual, item.Owns}
			test.Fatalf("app %q scope %#v: got %v, want %v", arguments[:4:4]...)
		}
	}
}

func TestContractCollectionScopeContracts(t *testing.T) {
	scopeTestCollectionScopeContracts(t)
}

func scopeTestCollectionPrefixesKeepBoundariesAndSQLEscapes(test *testing.T) {
	var matches [5]MatchCase
	matches[0] = MatchCase{Collection: "private.app.v1.records", Prefix: "private.app.v1.records", Matches: true}
	matches[1] = MatchCase{Collection: "private.app.v1.records.one", Prefix: "private.app.v1.records.*", Matches: true}
	matches[2] = MatchCase{Collection: "private.app.v1.records", Prefix: "private.app.v1.records.*", Matches: false}
	matches[3] = MatchCase{Collection: "private.app.v1.records_extra.one", Prefix: "private.app.v1.records.*", Matches: false}
	matches[4] = MatchCase{Collection: "private.other.v1.records.one", Prefix: "private.app.v1.records.*", Matches: false}
	for _, item := range matches {
		actual := ScopeCollectionMatchesPrefix(item.Collection, item.Prefix)
		if actual != item.Matches {
			arguments := [4]any{item.Collection, item.Prefix, actual, item.Matches}
			test.Fatalf("collection %q prefix %q: got %v, want %v", arguments[:4:4]...)
		}
	}
	pattern := ScopeLikePatternForCollectionPrefix("private.app_name.v1.rec%\\ords.*")
	escaped := string(pattern.Data[0:pattern.Count])
	if escaped != "private.app\\_name.v1.rec\\%\\\\ords.%" {
		arguments := [1]any{escaped}
		test.Fatalf("SQL wildcard escaping = %q", arguments[:1:1]...)
	}
	collections := [1]AppCollection{AppCollection{CollectionPrefix: "private.app.v1.records.*"}}
	var empty []AppCollection
	if !ScopeDeclaresCollection(collections[:1:1], (collections[0]).CollectionPrefix) || ScopeDeclaresCollection(empty, (collections[0]).CollectionPrefix) || ScopeDeclaresCollection(collections[:1:1], "private.other.v1.records.*") {
		test.Fatal("declared collection matching changed")
	}
}

func TestContractCollectionPrefixesKeepBoundariesAndSQLEscapes(t *testing.T) {
	scopeTestCollectionPrefixesKeepBoundariesAndSQLEscapes(t)
}
