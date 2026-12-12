package protocol

func NameRulesValid(name string) bool {
	if len(name) == 0 || len(name) > 63 {
		return false
	}
	for index := int64(0); index < int64(len(name)); index++ {
		octet := name[index]
		if (octet >= 97 && octet <= 122) || (octet >= 48 && octet <= 57) {
			continue
		}
		if octet != 45 || index == 0 || index == int64(len(name))-1 {
			return false
		}
	}
	return true
}
