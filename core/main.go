package main

import (
	"core/cli"
	"core/logging"
)

func main() {
	// Before anything logs, including the goose migrations that run during boot.
	logging.Init()
	cli.Execute()
}
