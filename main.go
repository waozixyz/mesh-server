// Command mesh runs the node server and its administration commands.
package main

import "mesh/internal/server"

// BuildVersion is set by the release linker flag -X main.BuildVersion.
var BuildVersion = "dev"

func main() {
	server.BuildVersion = BuildVersion
	server.Run()
}
