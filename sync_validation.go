package main

import "log/slog"

func syncValidationValidate(database *Database, context Context, request SyncRequest) Error {
	if request.AppID != "" {
		if !identityValidNamespace(request.AppID) {
			return errorsNew("invalid app_id")
		}
		selected := appStoreByID(database, context, request.AppID)
		if selected.Error != nil {
			return selected.Error
		}
		if !selected.Found {
			return errorsNew("unknown app_id")
		}
		if selected.Value.Status != "active" {
			return errorsNew("app_id inactive")
		}
		if request.ProtocolVersion >= 6 && selected.Value.ManifestExpiresAt > 0 && timeUnix(timeNow()) > selected.Value.ManifestExpiresAt {
			return errorsNew("app manifest expired")
		}
		if request.ProtocolVersion < 6 {
			legacy := appStoreAllowsLegacyProtocol(database, context, request.AppID, request.ProtocolVersion)
			if legacy.Error != nil {
				return legacy.Error
			}
			if !legacy.Value {
				return errorsNew("legacy protocol not allowed for app_id")
			}
		}
	}
	if request.ProtocolVersion >= 6 && request.AppID == "" {
		return errorsNew("app_id required")
	}
	requestApp := request.AppID
	if requestApp == "" {
		requestApp = "inbe"
	}
	for _, record := range request.EncryptedRecords {
		if !recordValidationValidForProtocol(record, request.ProtocolVersion) {
			return errorsNew("invalid encrypted record")
		}
		owner := scopeCollectionOwnerApp(record.Collection)
		if owner == "entity" {
			if request.ProtocolVersion < 6 {
				return errorsNew("entity records need a signed request")
			}
			continue
		}
		if owner != "" && owner != requestApp {
			return errorsNew("encrypted record collection belongs to another app")
		}
		if request.AppID != "" {
			ownership := appStoreOwnsCollection(database, context, request.AppID, record.Collection)
			if ownership.Error != nil {
				return ownership.Error
			}
			if !ownership.Value {
				if request.ProtocolVersion >= 6 {
					return errorsNew("encrypted record collection is not registered for app_id")
				}
				slog.Warn("sync request used unregistered app collection", "app_id", logSafetyLogText(request.AppID), "collection", logSafetyLogText(record.Collection), "mode", "compat")
			}
		}
	}
	return nil
}
