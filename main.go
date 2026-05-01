package main

import (
	"os"

	"github.com/johnweldon/nats-portal/cmd"
)

func main() {
	os.Exit(cmd.Execute(os.Args[1:]))
}
