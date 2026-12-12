package main

func pathNameValid(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if octet == 0 || octet == 47 || octet == 92 {
			return false
		}
	}
	return true
}
