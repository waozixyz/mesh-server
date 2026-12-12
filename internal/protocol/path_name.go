package protocol

func pathNameValid(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if octet == 0 || octet == 47 || octet == 92 {
			return false
		}
	}
	return true
}
