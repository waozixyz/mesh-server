package main

type LocalDateTime struct {
	Year      int32
	Month     int32
	Day       int32
	DayOfYear int32
	Hour      int32
	Minute    int32
	Second    int32
	Valid     bool
}

type ZoneOffset struct {
	Seconds int32
	Valid   bool
}
