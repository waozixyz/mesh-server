package main

import (
	"strconv"
	"strings"
)

type GrantScope struct {
	Collection  string `json:"collection"`
	Visibility  string `json:"visibility"`
	Read        bool   `json:"read"`
	Write       bool   `json:"write"`
	KeyID       string `json:"key_id"`
	KeyEnvelope string `json:"key_envelope"`
}

type Grant struct {
	Version       int          `json:"version"`
	AccountID     string       `json:"account_id"`
	GrantID       string       `json:"grant_id"`
	RequestID     string       `json:"request_id"`
	AppID         string       `json:"app_id"`
	ClientID      string       `json:"client_id"`
	NodeID        string       `json:"node_id"`
	Audience      string       `json:"audience"`
	SigningKey    string       `json:"signing_key"`
	EncryptionKey string       `json:"encryption_key"`
	IssuedAt      int64        `json:"issued_at"`
	NotBefore     int64        `json:"not_before"`
	ExpiresAt     int64        `json:"expires_at"`
	Nonce         string       `json:"nonce"`
	BotID         int64        `json:"bot_id"`
	TelegramID    int64        `json:"telegram_id"`
	TelegramStars bool         `json:"telegram_stars,omitempty"`
	Scopes        []GrantScope `json:"scopes"`
	Signature     string       `json:"signature"`
}

type AuthorizedGrantResult struct {
	Value          Grant
	Authentication AuthenticationResult
}

func authorizationClientKey(value string, now int64) bool {
	return codecClientKeyHex(value, now) && authorizationHexID(value, int64(len(value)))

}

func authorizationHexID(value string, length int64) bool {
	if int64(len(value)) != length {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
	}
	return true
}

func authorizationSafeCollection(appID string, collection string) bool {
	return collection == wireTextTrimSpace(collection) && (appID != "inbe" || !strings.HasPrefix(collection, "private.inbe.v1."))

}

func authorizationGrantMessageWithDomain(domain string, grant Grant) string {
	fields := []string{domain, "1", grant.AccountID, grant.GrantID, grant.RequestID, grant.AppID, grant.ClientID, grant.NodeID, grant.Audience, grant.SigningKey, grant.EncryptionKey, strconv.FormatInt(int64(grant.IssuedAt), 10), strconv.FormatInt(int64(grant.NotBefore), 10), strconv.FormatInt(int64(grant.ExpiresAt), 10), grant.Nonce, strconv.FormatInt(int64(grant.BotID), 10), strconv.FormatInt(int64(grant.TelegramID), 10), strconv.FormatInt(int64(len(grant.Scopes)), 10), ""}
	message := strings.Join(fields, "\n")
	for _, scope := range grant.Scopes {
		var value_8 [7]string
		value_8[0] = scope.Collection
		value_8[1] = scope.Visibility
		value_9 := ""
		if scope.Read {
			value_9 = "read"
		} else {
			value_9 = ""
		}
		value_8[2] = value_9
		value_10 := ""
		if scope.Write {
			value_10 = "write"
		} else {
			value_10 = ""
		}
		value_8[3] = value_10
		value_8[4] = scope.KeyID
		value_8[5] = signingSHA256Hex([]byte(scope.KeyEnvelope))
		value_8[6] = ""
		fields := value_8
		parts := []string{message, strings.Join(fields[:7:7], "\n")}
		message = strings.Join(parts, "")
	}
	if grant.TelegramStars {
		fields := []string{message, "telegram-stars-purchases\n"}
		message = strings.Join(fields, "")
	}
	return message
}

func authorizationGrantMessage(grant Grant) string {
	return authorizationGrantMessageWithDomain("mesh-authorization-v1", grant)
}

func authorizationValidGrant(grant Grant, nodeID string, audience string, now int64) bool {
	if grant.Version != 1 || !identityValidUserID(grant.AccountID) || !authorizationHexID(grant.GrantID, 32) || !authorizationHexID(grant.RequestID, 32) || !identityValidNamespace(grant.AppID) || !authorizationHexID(grant.ClientID, 64) || !authorizationHexID(grant.NodeID, 64) || grant.NodeID != nodeID || grant.Audience != audience || len(audience) == 0 || !authorizationClientKey(grant.SigningKey, now) || !authorizationHexID(grant.EncryptionKey, 2368) || grant.SigningKey == grant.EncryptionKey || !authorizationHexID(grant.Nonce, 32) || grant.IssuedAt < now-300 || grant.IssuedAt > now || grant.NotBefore < grant.IssuedAt || grant.NotBefore > now || grant.ExpiresAt <= now || grant.ExpiresAt-grant.IssuedAt > 2592000 || len(grant.Scopes) < 1 || len(grant.Scopes) > 16 || grant.BotID < 0 || grant.TelegramID < 0 || (grant.BotID == 0) != (grant.TelegramID == 0) || (grant.TelegramStars && grant.BotID == 0) {
		return false
	}
	previous := ""
	for _, scope := range grant.Scopes {
		if !identityValidEncryptedHierarchyCollection(scope.Collection) || len(scope.Collection) > 64 || strings.HasPrefix(scope.Collection, "account.") || !authorizationSafeCollection(grant.AppID, scope.Collection) || strings.Compare(scope.Collection, previous) <= 0 || (!scope.Read && !scope.Write) || (scope.Visibility != "private" && scope.Visibility != "shared" && scope.Visibility != "friends" && scope.Visibility != "public") || !identityValidClientID(scope.KeyID) || len(scope.KeyEnvelope) < 1 || len(scope.KeyEnvelope) > 16384 {
			return false
		}
		previous = scope.Collection
	}
	return true
}

func authorizationAllowed(grant Grant, collection string, write bool) bool {
	for _, scope := range grant.Scopes {
		if scope.Collection == collection {
			value_1 := false
			if write {
				value_1 = scope.Write
			} else {
				value_1 = scope.Read
			}
			return value_1
		}
	}
	return false
}

func authorizationVerifyGrant(database *Database, context Context, grant Grant, accountID string, nodeID string, audience string, verify VerifySignature) AuthenticationResult {
	if accountID != grant.AccountID || !authorizationValidGrant(grant,
		nodeID, audience, timeUnix(timeNow())) {
		return authenticationFailure(400, "invalid authorization grant")
	}
	owner := accountKeysPublicKey(database, context, accountID)
	if owner.Error != nil {
		return authenticationNativeFailure(owner.Error)
	}
	signature := codecDecodeBinaryField(grant.Signature)
	sigBytes := []byte(signature.Value)
	if !owner.Found || !authorizationHexID(grant.Signature, 4840) || signature.Error != "" || len(signature.Value) != 2420 || !verify(owner.Value, []byte(authorizationGrantMessage(grant)), sigBytes) && (timeUnix(timeNow()) > 1828655999 || !verify(owner.Value, []byte(authorizationGrantMessageWithDomain("daochi-authorization-v1", grant)), sigBytes)) {
		return authenticationFailure(401, "owner authorization rejected")
	}
	for _, scope := range grant.Scopes {
		owned := appStoreOwnsCollection(database, context, grant.AppID, scope.Collection)
		if owned.Error != nil {
			return authenticationNativeFailure(owned.Error)
		}
		if !owned.Value {
			return authenticationFailure(403, "collection is not registered for app")
		}
	}
	return authenticationNativeFailure(nil)
}

func authorizationActiveGrant(transaction *SQLTransaction, context Context, grantID string, nodeID string, audience string, now int64) AuthorizedGrantResult {
	var result AuthorizedGrantResult
	raw := ""
	destinations := [1]any{&raw}
	arguments := []any{grantID, nodeID, audience, now}
	row := sqlQueryRowTx(transaction, context, "SELECT g.grant_json FROM server_authorization_grants g JOIN server_apps a ON a.app_id=g.app_id WHERE g.grant_id=?1 AND g.node_id=?2 AND g.audience=?3 AND g.revoked_at=0 AND g.not_before<=?4 AND g.expires_at>?4 AND a.status='active' AND NOT EXISTS(SELECT 1 FROM server_app_manifests m WHERE m.app_id=a.app_id AND (m.status<>'active' OR (m.expires_at>0 AND m.expires_at<=?4)))", arguments)
	if sqlScanRow(row, destinations[:1:1]) !=
		nil || (jsonUnmarshal([]byte(raw), &result.Value) !=
		nil) {
		result.Authentication = authenticationFailure(401, "authorization inactive on this node")
		return result
	}
	var registered int64 = 0
	registration := [2]any{result.Value.AccountID, result.Value.ClientID}
	registrationDestination := [1]any{&registered}
	row = sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM server_clients WHERE user_id_hash=?1 AND client_id=?2 AND protocol_version=6", registration[:2:2])
	if sqlScanRow(row, registrationDestination[:1:1]) !=
		nil || registered != 1 {
		result.Authentication = authenticationFailure(401, "delegate client is not registered")
		return result
	}
	for _, scope := range result.Value.Scopes {
		arguments := [1]any{scope.Collection}
		app := ""
		visibility := ""
		var owners int64 = 0
		destinations := [3]any{&app, &visibility, &owners}
		row = sqlQueryRowTx(transaction, context, "WITH matches AS (SELECT app_id,visibility,length(rtrim(collection_prefix,'*')) AS specificity FROM server_app_collections WHERE collection_prefix=?1 OR (substr(collection_prefix,-1)='*' AND substr(?1,1,length(collection_prefix)-1)=substr(collection_prefix,1,length(collection_prefix)-1))), best AS (SELECT * FROM matches WHERE specificity=(SELECT MAX(specificity) FROM matches)) SELECT app_id,visibility,(SELECT COUNT(*) FROM best) FROM best LIMIT 1", arguments[:1:1])
		if sqlScanRow(row, destinations[:3:3]) !=
			nil || app != result.Value.AppID || owners != 1 || visibility != scope.Visibility {
			result.Authentication = authenticationFailure(403, "app collection visibility changed")
			return result
		}
	}
	if result.Value.TelegramID > 0 {
		arguments := [2]any{result.Value.AccountID, result.Value.TelegramID}
		var found int64 = 0
		destinations := [1]any{&found}
		row = sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM server_lumi_telegram WHERE account_id=?1 AND telegram_id=?2", arguments[:2:2])
		if sqlScanRow(row, destinations[:1:1]) !=
			nil || found != 1 {
			result.Authentication = authenticationFailure(401, "Telegram authorization disconnected")
			return result
		}
	}
	return result
}
