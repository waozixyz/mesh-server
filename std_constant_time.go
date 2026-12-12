package main

func constantTimeConstantTimeEqual(left []byte, right []byte) bool {
	var value_0 uint8 = 0
	if int64(len(left)) != int64(len(right)) {
		value_0 = 1
	}
	difference := value_0
	var index int32 = 0
	for index < int32(int64(len(left))) && index < int32(int64(len(right))) {
		difference |= (left[index] ^ right[index])
		index++
	}
	return difference == 0
}

func constantTimeConstantTimeTextEqual(left string, right string) bool {
	var value_0 uint8 = 0
	if int64(len(left)) != int64(len(right)) {
		value_0 = 1
	}
	difference := value_0
	var index int64 = 0
	for index < int64(len(left)) && index < int64(len(right)) {
		difference |= (left[index] ^ right[index])
		index++
	}
	return difference == 0
}
