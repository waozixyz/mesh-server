package main

import _ "github.com/mattn/go-sqlite3"

func sqliteDriverInitializeRaw() {
	// Native Go imports initialize the package before this package starts.
}

func sqliteDriverInitialize() {
	sqliteDriverInitializeRaw()
}
