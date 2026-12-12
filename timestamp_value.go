package main

type TimestampValue struct {
	Seconds     int64
	Nanoseconds int32
	Valid       bool
}

func timestampValueReadDigits(value string, start int64, count int64) int32 {
	if start+count > int64(len(value)) {
		return -1
	}
	var number int32 = 0
	index := start
	for index < start+count {
		digit := int32(value[index]) - 48
		if digit < 0 || digit > 9 {
			return -1
		}
		number = (10 * number) + digit
		index++
	}
	return number
}

func timestampValueDaysBeforeYear(year int64) int64 {
	return (((year * 365) + ((year + 3) / 4)) - ((year + 99) / 100)) + ((year + 399) / 400)
}

func timestampValueParse(value string) TimestampValue {
	if len(value) < 18 || value[4] != 45 || value[7] != 45 {
		return TimestampValue{}
	}
	rfc3339 := value[10] == 84
	if !rfc3339 && value[10] != 32 {
		return TimestampValue{}
	}
	year := timestampValueReadDigits(value, 0, 4)
	month := timestampValueReadDigits(value, 5, 2)
	day := timestampValueReadDigits(value, 8, 2)
	if year < 0 {
		return TimestampValue{}
	}
	var value_0 int32
	if year == 0 {
		value_0 = int32(2000)
	} else {
		value_0 = year
	}
	calendarYear := value_0
	dayOfYear := calendarDayOfYear(calendarYear, month, day)
	if dayOfYear < 0 {
		return TimestampValue{}
	}
	var value_1 int64
	if value[12] == 58 {
		value_1 = 1
	} else {
		value_1 = 2
	}
	hourLength := value_1
	hour := timestampValueReadDigits(value, 11, hourLength)
	var minuteStart = 12 + hourLength
	secondStart := minuteStart + 3
	if int64(len(value)) < secondStart+2 || value[(minuteStart-1)] != 58 || value[(secondStart-1)] != 58 {
		return TimestampValue{}
	}
	minute := timestampValueReadDigits(value, minuteStart, 2)
	second := timestampValueReadDigits(value, secondStart, 2)
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 || second < 0 || second > 59 {
		return TimestampValue{}
	}
	index := secondStart + 2
	var nanos int32 = 0
	if index < int64(len(value)) && (value[index] == 46 || value[index] == 44) {
		index++
		fractionStart := index
		for index < int64(len(value)) {
			digit := int32(value[index]) - 48
			if digit < 0 || digit > 9 {
				break
			}
			if index-fractionStart < 9 {
				nanos = (10 * nanos) + digit
			}
			index++
		}
		digits := index - fractionStart
		if digits == 0 {
			return TimestampValue{}
		}
		for digits < 9 {
			nanos *= 10
			digits++
		}
	}
	var offset int32 = 0
	if !rfc3339 {
		if index != int64(len(value)) {
			return TimestampValue{}
		}
	} else if index+1 == int64(len(value)) && value[index] == 90 {
		offset = 0
	} else {
		if index+6 != int64(len(value)) || value[(index+3)] != 58 {
			return TimestampValue{}
		}
		negative := value[index] == 45
		if !negative && value[index] != 43 {
			return TimestampValue{}
		}
		offsetHour := timestampValueReadDigits(value, index+1, 2)
		offsetMinute := timestampValueReadDigits(value, index+4, 2)
		if offsetHour < 0 || offsetHour > 24 || offsetMinute < 0 || offsetMinute > 60 {
			return TimestampValue{}
		}
		offset = (offsetHour * 3600) + (offsetMinute * 60)
		if negative {
			offset = 0 - offset
		}
	}
	days := (timestampValueDaysBeforeYear(int64(year)) - timestampValueDaysBeforeYear(1970)) + int64(dayOfYear)
	seconds := (days * 86400) + int64(((((hour * 3600) + (minute * 60)) + second) - offset))
	return TimestampValue{Seconds: seconds, Nanoseconds: nanos, Valid: true}
}
