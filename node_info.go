package main

func nodeInfoCapabilities() []string {
	if contentCodingZstdRequestsEnabled() {
		return append(Names[:25:25], "http-zstd-v1")
	}
	return Names[:25:25]
}
