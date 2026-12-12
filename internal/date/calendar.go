// Package date parses calendar dates and formats the timestamps stored by the
// server.
package date

type FormatBuffer struct {
	Bytes  []byte
	Used   int64
	Failed bool
}

func calendarLeapYear(year int32) bool {
	return year > 0 && year%4 == 0 && (year%100 != 0 || year%400 == 0)
}

func calendarDaysInMonth(year int32, month int32) int32 {
	if year < 1 || year > 9999 || month < 1 || month > 12 {
		return 0
	}
	if month == 2 {
		if calendarLeapYear(year) {
			return 29
		}
		return 28
	}
	if month == 4 || month == 6 || month == 9 || month == 11 {
		return 30
	}
	return 31
}

func calendarDayOfYear(year int32, month int32, day int32) int32 {
	days := calendarDaysInMonth(year, month)
	if day < 1 || day > days {
		return -1
	}
	result := day - 1
	var current int32 = 1
	for current < month {
		result = result + calendarDaysInMonth(year, current)
		current++
	}
	return result
}

var StdCalendarTable0 = [12]int32{0, 3, 2, 5, 0, 3, 5, 1, 4, 6, 2, 4}
