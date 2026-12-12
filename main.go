package main

import (
	"fmt"
	"log"
	"os"
)

func main() {
	args := os.Args
	if len(args) > 1 {
		switch args[1] {
		case "help", "-h", "--help":
			fmt.Println("usage: mesh [serve | inspect | reward-dew | rescale-dew | dew-ratio | version]")
			return
		case "version", "--version":
			fmt.Println("mesh", BuildVersion)
			return
		case "serve":
			if len(args) != 2 {
				fmt.Fprintln(os.Stderr, "usage: mesh serve")
				os.Exit(1)
			}
		case "inspect":
			if len(args) == 3 && (args[2] == "-h" || args[2] == "--help") {
				fmt.Println("usage: mesh inspect [--db PATH] [--full] [summary | users | user ID | doctor ID]")
				return
			}
			if err := inspectRun(contextBackground(), args[2:], InspectOptions{}); err != nil {
				log.Fatalf("inspect: %v", err)
			}
			return
		case "reward-dew", "rescale-dew", "dew-ratio":
			startupRunPrepared(configForCommand(false), args, mlDsa44New, mlDsa44Sign)
			return
		default:
			fmt.Fprintln(os.Stderr, "unknown Mesh command", args[1])
			os.Exit(1)
		}
	}
	startupMain(mlDsa44New, mlDsa44Sign)
}
