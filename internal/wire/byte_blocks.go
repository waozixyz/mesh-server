package wire

func ziAllZeroU8x16(a [16]uint8) bool {
	var x uint8
	for _, v := range a {
		x |= v
	}
	return x == 0
}

func ziEqU8x16(a [16]uint8, b [16]uint8) [16]uint8 {
	var r [16]uint8
	for j := range r {
		r[j] = ziGoMaskU8(a[j] == b[j])
	}
	return r
}

func ziLoadStringU8x16(m string, i int64) (v [16]uint8) {
	copy(v[:16], m[i:i+16])
	return v
}

func ziLtU8x16(a [16]uint8, b [16]uint8) [16]uint8 {
	var r [16]uint8
	for j := range r {
		r[j] = ziGoMaskU8(a[j] < b[j])
	}
	return r
}

func ziNotU8x16(a [16]uint8) [16]uint8 {
	var r [16]uint8
	for j := range r {
		r[j] = ^a[j]
	}
	return r
}

func ziOrU8x16(a [16]uint8, b [16]uint8) [16]uint8 {
	var r [16]uint8
	for j := range r {
		r[j] = a[j] | b[j]
	}
	return r
}

func ziSplatU8x16(l uint8) [16]uint8 {
	var r [16]uint8
	for j := range r {
		r[j] = l
	}
	return r
}

func ziGoMaskU8(yes bool) uint8 {
	if yes {
		return ^uint8(0)
	}
	return 0
}
