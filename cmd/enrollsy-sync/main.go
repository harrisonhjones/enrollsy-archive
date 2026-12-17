// Command enrollsy-sync is the headless build: plain Go, no GUI, so it
// cross-compiles with go build for scheduled runs on any OS.
package main

import (
	"os"

	"enrollsy-archive/internal/cli"
)

func main() { os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr)) }
