package authn

const LINK_ID_LENGTH = 32
const LINK_DATA_MAX = 16384
const LINK_ENTRIES_MAX = 4096

func DeviceLinkRulesIDValid(value string) bool {
	if len(value) != 32 {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		digit := octet >= 48 && octet <= 57
		letter := octet >= 97 && octet <= 102
		if !digit && !letter {
			return false
		}
	}
	return true
}

func DeviceLinkRulesSlotValid(slot string) bool {
	return slot == "request" || slot == "response"
}
