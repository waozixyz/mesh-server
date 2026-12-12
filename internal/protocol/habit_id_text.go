package protocol

import "mesh/internal/wire"

func HabitIdTextIsCanonical(id string) bool {
	return len(id) == 36 && id[8] == 45 && id[13] == 45 && id[18] == 45 && id[23] == 45 && wire.BinaryCodecIsHex(id[:8]) && wire.BinaryCodecIsHex(id[9:13]) && wire.BinaryCodecIsHex(id[14:18]) && wire.BinaryCodecIsHex(id[19:23]) && wire.BinaryCodecIsHex(id[24:])
}

func HabitIdTextVersion4(entropy [16]uint8) [36]uint8 {
	bytes := entropy
	bytes[6] = (bytes[6] & 15) | 64
	bytes[8] = (bytes[8] & 63) | 128
	alphabet := "0123456789abcdef"
	var output [36]uint8
	var offset int64 = 0
	for index := int64(0); index <= 15; index++ {
		if index == 4 || index == 6 || index == 8 || index == 10 {
			output[offset] = 45
			offset++
		}
		octet := bytes[index]
		output[offset] = alphabet[(octet >> 4)]
		output[(offset + 1)] = alphabet[(octet & 15)]
		offset += 2
	}
	return output
}
