package main

func timestampFormatDigits(output []byte, start int64, width int64, value int64) {
	remaining := value
	index := start + width
	for index > start {
		index--
		output[index] = uint8((48 + (remaining % 10)))
		remaining /= 10
	}
}

func timestampFormatUTC(value TimestampValue, output []byte) int64 {
	if !value.Valid || value.Nanoseconds < 0 || value.Nanoseconds >= 1000000000 {
		return 0
	}
	day := (value.Seconds / 86400) + timestampValueDaysBeforeYear(1970)
	hourSeconds := value.Seconds % 86400
	if hourSeconds < 0 {
		hourSeconds += 86400
		day--
	}
	if day < -365 || day >= timestampValueDaysBeforeYear(10001) {
		return 0
	}
	year := day / 365
	for timestampValueDaysBeforeYear(year) > day {
		year--
	}
	for timestampValueDaysBeforeYear(year+1) <= day {
		year++
	}
	remaining := day - timestampValueDaysBeforeYear(year)
	calendarYear := int32(((((year % 400) + 400) % 400) + 2000))
	var month int32 = 1
	daysInMonth := int64(calendarDaysInMonth(calendarYear, month))
	for remaining >= daysInMonth {
		remaining -= daysInMonth
		month++
		daysInMonth = int64(calendarDaysInMonth(calendarYear, month))
	}
	var value_4 int64
	if year < 0 || year > 9999 {
		value_4 = 5
	} else {
		value_4 = 4
	}
	yearWidth := value_4
	suffix := "-00-00T00:00:00.000000000Z"
	length := yearWidth + int64(len(suffix))
	if int64(len(output)) < length {
		return 0
	}
	if year < 0 {
		output[0] = 45
		timestampFormatDigits(output, 1, 4, 0-year)
	} else {
		timestampFormatDigits(output, 0, yearWidth, year)
	}
	for index := int64(0); index < int64(len(suffix)); index++ {
		octet := suffix[index]
		output[(yearWidth + index)] = octet
	}
	timestampFormatDigits(output, yearWidth+1, 2, int64(month))
	timestampFormatDigits(output, yearWidth+4, 2, remaining+1)
	timestampFormatDigits(output, yearWidth+7, 2, hourSeconds/3600)
	timestampFormatDigits(output, yearWidth+10, 2, (hourSeconds/60)%60)
	timestampFormatDigits(output, yearWidth+13, 2, hourSeconds%60)
	timestampFormatDigits(output, yearWidth+16, 9, int64(value.Nanoseconds))
	return length
}
