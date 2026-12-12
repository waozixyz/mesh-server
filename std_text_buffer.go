package main

func textBufferTextUntilNul(buffer []byte) string {
	var index int64 = 0
	for index < int64(len(buffer)) {
		if buffer[index] == 0 {
			return string(buffer[0:index:index])
		}
		index++
	}
	return ""
}
