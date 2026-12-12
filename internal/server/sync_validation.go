package server

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"mesh/internal/protocol"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

func syncValidationValidate(database *sql.DB, ctx context.Context, request SyncRequest) error {
	if request.AppID != "" {
		if !wire.ValidNamespace(request.AppID) {
			return errors.New("invalid app_id")
		}
		selected := appStoreByID(database, ctx, request.AppID)
		if selected.Error != nil {
			return selected.Error
		}
		if !selected.Found {
			return errors.New("unknown app_id")
		}
		if selected.Value.Status != "active" {
			return errors.New("app_id inactive")
		}
		if request.ProtocolVersion >= 6 && selected.Value.ManifestExpiresAt > 0 && time.Now().Unix() > selected.Value.ManifestExpiresAt {
			return errors.New("app manifest expired")
		}
		if request.ProtocolVersion < 6 {
			legacy := appStoreAllowsLegacyProtocol(database, ctx, request.AppID, request.ProtocolVersion)
			if legacy.Error != nil {
				return legacy.Error
			}
			if !legacy.Value {
				return errors.New("legacy protocol not allowed for app_id")
			}
		}
	}
	if request.ProtocolVersion >= 6 && request.AppID == "" {
		return errors.New("app_id required")
	}
	requestApp := request.AppID
	if requestApp == "" {
		requestApp = "inbe"
	}
	for _, record := range request.EncryptedRecords {
		if !protocol.RecordValidationValidForProtocol(record, request.ProtocolVersion) {
			return errors.New("invalid encrypted record")
		}
		owner := protocol.ScopeCollectionOwnerApp(record.Collection)
		if owner == "entity" {
			if request.ProtocolVersion < 6 {
				return errors.New("entity records need a signed request")
			}
			continue
		}
		if owner != "" && owner != requestApp {
			return errors.New("encrypted record collection belongs to another app")
		}
		if request.AppID != "" {
			ownership := appStoreOwnsCollection(database, ctx, request.AppID, record.Collection)
			if ownership.Error != nil {
				return ownership.Error
			}
			if !ownership.Value {
				if request.ProtocolVersion >= 6 {
					return errors.New("encrypted record collection is not registered for app_id")
				}
				slog.Warn("sync request used unregistered app collection", "app_id", transport.LogText(request.AppID), "collection", transport.LogText(record.Collection), "mode", "compat")
			}
		}
	}
	return nil
}
