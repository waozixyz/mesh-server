package date

func formatDigits(output []byte, start int64, width int64, value int64) {
	remaining := value
	index := start + width
	for index > start {
		index--
		output[index] = uint8((48 + (remaining % 10)))
		remaining /= 10
	}
}

func formatUTC(value TimestampValue, output []byte) int64 {
	if !value.Valid || value.Nanoseconds < 0 || value.Nanoseconds >= 1000000000 {
		return 0
	}
	day := (value.Seconds / 86400) + valueDaysBeforeYear(1970)
	hourSeconds := value.Seconds % 86400
	if hourSeconds < 0 {
		hourSeconds += 86400
		day--
	}
	if day < -365 || day >= valueDaysBeforeYear(10001) {
		return 0
	}
	year := day / 365
	for valueDaysBeforeYear(year) > day {
		year--
	}
	for valueDaysBeforeYear(year+1) <= day {
		year++
	}
	remaining := day - valueDaysBeforeYear(year)
	calendarYear := int32(((((year % 400) + 400) % 400) + 2000))
	var month int32 = 1
	daysInMonth := int64(calendarDaysInMonth(calendarYear, month))
	for remaining >= daysInMonth {
		remaining -= daysInMonth
		month++
		daysInMonth = int64(calendarDaysInMonth(calendarYear, month))
	}
	var yearWidth int64
	if year < 0 || year > 9999 {
		yearWidth = 5
	} else {
		yearWidth = 4
	}
	suffix := "-00-00T00:00:00.000000000Z"
	length := yearWidth + int64(len(suffix))
	if int64(len(output)) < length {
		return 0
	}
	if year < 0 {
		output[0] = 45
		formatDigits(output, 1, 4, 0-year)
	} else {
		formatDigits(output, 0, yearWidth, year)
	}
	for index := int64(0); index < int64(len(suffix)); index++ {
		octet := suffix[index]
		output[(yearWidth + index)] = octet
	}
	formatDigits(output, yearWidth+1, 2, int64(month))
	formatDigits(output, yearWidth+4, 2, remaining+1)
	formatDigits(output, yearWidth+7, 2, hourSeconds/3600)
	formatDigits(output, yearWidth+10, 2, (hourSeconds/60)%60)
	formatDigits(output, yearWidth+13, 2, hourSeconds%60)
	formatDigits(output, yearWidth+16, 9, int64(value.Nanoseconds))
	return length
}
