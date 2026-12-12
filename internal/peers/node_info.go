package peers

import "mesh/internal/transport"

func NodeInfoCapabilities() []string {
	if transport.ZstdRequestsEnabled() {
		return append(Names[:25:25], "http-zstd-v1")
	}
	return Names[:25:25]
}
