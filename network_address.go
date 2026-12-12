package main

type AddressClass int32

const (
	AddressClassOther     = 0
	AddressClassLoopback  = 1
	AddressClassPrivate   = 2
	AddressClassLinkLocal = 3
)

type LocalPrefix struct {
	Classification AddressClass
	Bits           int64
}

func networkAddressHasZeros(bytes []byte) bool {
	for _, octet := range bytes {
		if octet != 0 {
			return false
		}
	}
	return true
}

func networkAddressDescribe(address []byte) LocalPrefix {
	if len(address) == 4 {
		first := address[0]
		second := address[1]
		if first == 127 {
			return LocalPrefix{Classification: AddressClassLoopback, Bits: 8}
		}
		if first == 10 {
			return LocalPrefix{Classification: AddressClassPrivate, Bits: 8}
		}
		if first == 172 && second >= 16 && second <= 31 {
			return LocalPrefix{Classification: AddressClassPrivate, Bits: 12}
		}
		if first == 192 && second == 168 {
			return LocalPrefix{Classification: AddressClassPrivate, Bits: 16}
		}
		if first == 169 && second == 254 {
			return LocalPrefix{Classification: AddressClassLinkLocal, Bits: 16}
		}
	} else if len(address) == 16 {
		if address[15] == 1 && networkAddressHasZeros(address[:15:15]) {
			return LocalPrefix{Classification: AddressClassLoopback, Bits: 128}
		}
		if (address[0] & 254) == 252 {
			return LocalPrefix{Classification: AddressClassPrivate, Bits: 7}
		}
		if address[0] == 254 && (address[1]&192) == 128 {
			return LocalPrefix{Classification: AddressClassLinkLocal, Bits: 10}
		}
	}
	return LocalPrefix{}
}

func networkAddressClassify(address []byte) AddressClass {
	if len(address) == 16 && address[10] == 255 && address[11] == 255 && networkAddressHasZeros(address[:10:10]) {
		return AddressClass(networkAddressDescribe(address[12:int64(len(address)):int64(len(address))]).
			Classification)
	}
	return AddressClass(networkAddressDescribe(address).
		Classification)
}

func networkAddressIsLocalRange(network []byte, mask []byte) bool {
	required := networkAddressDescribe(network).
		Bits
	if required == 0 || int64(len(network)) != int64(len(mask)) {
		return false
	}
	whole := required / 8
	var index int64 = 0
	for index < whole {
		if mask[index] != 255 {
			return false
		}
		index++
	}
	rest := required % 8
	if rest == 0 {
		return true
	}
	partial := uint8((uint32(255) << shiftCount(uint64(uint32((8-rest))), 32)))
	return (mask[whole] & partial) == partial
}

func networkAddressMaskContains(parent []byte, child []byte) bool {
	if int64(len(parent)) != int64(len(child)) {
		return false
	}
	for index := int64(0); index < int64(len(parent)); index++ {
		octet := parent[index]
		if (child[index] & octet) != octet {
			return false
		}
	}
	return true
}
