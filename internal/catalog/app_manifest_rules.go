package catalog

var AppManifestContext = "mesh-app-manifest-v1"
var LegacyAppManifestContext = "daochi-app-manifest-v1"
var AppApprovalContext = "mesh-app-approval-v1"
var LegacyAppApprovalContext = "daochi-app-approval-v1"

func appManifestRulesValidDate(value string) bool {
	if len(value) != 10 || value[4] != 45 || value[7] != 45 {
		return false
	}
	var index int64 = 0
	for index < 10 {
		if index != 4 && index != 7 {
			if value[index] < 48 || value[index] > 57 {
				return false
			}
		}
		index++
	}
	var year int64 = 0
	index = 0
	for index < 4 {
		year = ((year * 10) + int64(value[index])) - 48
		index++
	}
	month := (((int64(value[5]) - 48) * 10) + int64(value[6])) - 48
	day := (((int64(value[8]) - 48) * 10) + int64(value[9])) - 48
	if month < 1 || month > 12 || day < 1 {
		return false
	}
	var days int64 = 31
	if month == 4 || month == 6 || month == 9 || month == 11 {
		days = 30
	}
	if month == 2 {
		days = 28
		if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
			days = 29
		}
	}
	return day <= days
}
