package server

import (
	"net/http"
	"time"

	"mesh/internal/authn"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type StorageOffer struct {
	Size                  string `json:"size"`
	LimitBytes            int64  `json:"limit_bytes"`
	MonthlyUnits          int64  `json:"monthly_units"`
	YearlyUnits           int64  `json:"yearly_units"`
	MonthlyXmrAtomicUnits int64  `json:"monthly_xmr_atomic_units"`
	YearlyXmrAtomicUnits  int64  `json:"yearly_xmr_atomic_units"`
}

type StorageStatus struct {
	AccountId             string         `json:"account_id"`
	AssetId               string         `json:"asset_id"`
	Enabled               bool           `json:"enabled"`
	Plan                  Plan           `json:"plan"`
	UsedBytes             int64          `json:"used_bytes"`
	FreeBytes             int64          `json:"free_bytes"`
	MonthlyUnits          int64          `json:"monthly_units"`
	YearlyUnits           int64          `json:"yearly_units"`
	UnitsPerDew           int64          `json:"units_per_dew"`
	MonthlyXmrAtomicUnits int64          `json:"monthly_xmr_atomic_units"`
	YearlyXmrAtomicUnits  int64          `json:"yearly_xmr_atomic_units"`
	Plans                 []StorageOffer `json:"plans"`
}

type StorageUpgrade struct {
	Period    string `json:"period"`
	Size      string `json:"size"`
	RequestId string `json:"request_id"`
}

func storagePlanHTTPOffers(atomic int64, units int64) []StorageOffer {
	result := make([]StorageOffer, 0)
	for _, size := range Sizes[:2:2] {
		var offer StorageOffer
		offer.Size = size
		offer.LimitBytes = storagePlanSizeBytes(size)
		offer.MonthlyUnits = storagePlanPrice(size, "monthly")
		offer.YearlyUnits = storagePlanPrice(size, "yearly")
		monthly := storagePlanMoneroPrice(size, "monthly", atomic, units)
		yearly := storagePlanMoneroPrice(size, "yearly", atomic, units)
		if monthly.Error == nil && yearly.Error == nil {
			offer.MonthlyXmrAtomicUnits = monthly.Value
			offer.YearlyXmrAtomicUnits = yearly.Value
		}
		result = append(result, offer)
	}
	return result
}

func storagePlanHTTPHandle(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, user.Authentication)
		return
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	atomic := accounts.Configuration.MoneroRateAtomicAmount
	units := accounts.Configuration.MoneroRateTokenUnits
	available := accounts.Configuration.StoragePlansEnabled && storagePlanPriced(atomic, units) && tokenPolicyIssuerStatus(*(accounts.Configuration)) == "ok"
	if request.Method == "POST" {
		if !available {
			transport.WriteError(writer, 503, "storage upgrades unavailable")
			return
		}
		read := transport.ReadJSON(writer, request, 1024)
		var command StorageUpgrade
		decoded := read.Error == nil && (wire.DecodeStrictJSON(read.Value, &command) == nil)
		if decoded && command.Size == "" {
			command.Size = "1gb"
		}
		if !decoded || storagePlanPrice(command.Size, command.Period) == 0 || !wire.ValidClientID(command.RequestId) {
			transport.WriteError(writer, 400, "invalid storage upgrade")
			return
		}
		purchased := storagePlanPurchase(accounts.Database, request.Context(), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, command.Size, command.Period, command.RequestId, time.Now().Unix(), accounts.Configuration.AccountStorageLimitBytes)
		if purchased.Error != nil {
			if purchased.Error.Error() == "insufficient balance" {
				transport.WriteError(writer, 402, "not enough Dew")
			} else if purchased.Error.Error() == "storage request id reused" {
				transport.WriteError(writer, 409, "storage request id reused")
			} else if purchased.Error.Error() == "storage expiry out of range" {
				transport.WriteError(writer, 400, "storage expiry out of range")
			} else {
				transport.WriteError(writer, 503, "storage upgrade unavailable")
			}
			return
		}
	}
	plan := storagePlanRead(accounts.Database, request.Context(), user.Value, time.Now().Unix(), accounts.Configuration.AccountStorageLimitBytes)
	usage := accountStorageUsed(accounts.Database, request.Context(), user.Value)
	if plan.Error != nil || usage.Error != nil {
		transport.WriteError(writer, 503, "storage balance unavailable")
		return
	}
	var value StorageStatus
	value.AccountId = user.Value
	value.AssetId = "waozi:token"
	value.Enabled = available
	value.Plan = plan
	value.UsedBytes = usage.Value
	value.FreeBytes = accounts.Configuration.AccountStorageLimitBytes
	value.UnitsPerDew = 1000000
	value.Plans = storagePlanHTTPOffers(atomic, units)
	standard := value.Plans[0]
	value.MonthlyUnits = standard.MonthlyUnits
	value.YearlyUnits = standard.YearlyUnits
	value.MonthlyXmrAtomicUnits = standard.MonthlyXmrAtomicUnits
	value.YearlyXmrAtomicUnits = standard.YearlyXmrAtomicUnits
	transport.WriteJSON(writer, 200, value)
}
