package main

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

func storagePlanHttpOffers(atomic int64, units int64) []StorageOffer {
	result := make([]StorageOffer, 0)
	{
		loop_view_1 := Sizes[:2:2]
		loop_count_1 := int64(len(loop_view_1))
		var loop_cursor_1 int64 = 0
		for loop_cursor_1 < loop_count_1 {
			loop_index_1 := loop_cursor_1
			size := loop_view_1[loop_index_1]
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
			loop_cursor_1++
		}
	}
	return result
}

func storagePlanHttpHandle(accounts Accounts, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, user.Authentication)
		return
	}
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	atomic := accounts.Configuration.MoneroRateAtomicAmount
	units := accounts.Configuration.MoneroRateTokenUnits
	available := accounts.Configuration.StoragePlansEnabled && storagePlanPriced(atomic, units) && tokenPolicyIssuerStatus(*(accounts.Configuration)) == "ok"
	if httpMethod(request) == "POST" {
		if !available {
			responseError(writer, 503, "storage upgrades unavailable")
			return
		}
		read := httpBodyReadJSON(writer, request, 1024)
		var command StorageUpgrade
		decoded := read.Error == nil && (strictJsonDecode(read.Value, &command) ==
			nil)
		if decoded && command.Size == "" {
			command.Size = "1gb"
		}
		if !decoded || storagePlanPrice(command.Size, command.Period) == 0 || !identityValidClientID(command.RequestId) {
			responseError(writer, 400, "invalid storage upgrade")
			return
		}
		purchased := storagePlanPurchase(accounts.Database, httpContext(request), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, command.Size, command.Period, command.RequestId, timeUnix(timeNow()), accounts.Configuration.AccountStorageLimitBytes)
		if purchased.Error != nil {
			if errorsMessage(purchased.Error) == "insufficient balance" {
				responseError(writer, 402, "not enough Dew")
			} else if errorsMessage(purchased.Error) == "storage request id reused" {
				responseError(writer, 409, "storage request id reused")
			} else if errorsMessage(purchased.Error) == "storage expiry out of range" {
				responseError(writer, 400, "storage expiry out of range")
			} else {
				responseError(writer, 503, "storage upgrade unavailable")
			}
			return
		}
	}
	plan := storagePlanRead(accounts.Database, httpContext(request), user.Value, timeUnix(timeNow()), accounts.Configuration.AccountStorageLimitBytes)
	usage := accountStorageUsed(accounts.Database, httpContext(request), user.Value)
	if plan.Error != nil || usage.Error != nil {
		responseError(writer, 503, "storage balance unavailable")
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
	value.Plans = storagePlanHttpOffers(atomic, units)
	standard := value.Plans[0]
	value.MonthlyUnits = standard.MonthlyUnits
	value.YearlyUnits = standard.YearlyUnits
	value.MonthlyXmrAtomicUnits = standard.MonthlyXmrAtomicUnits
	value.YearlyXmrAtomicUnits = standard.YearlyXmrAtomicUnits
	responseJSON(writer, 200, value)
}
