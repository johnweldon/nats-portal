package cmd

import (
	"flag"
	"fmt"
	"os"
)

func runInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	force := fs.Bool("force", false, "overwrite non-empty target directory")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	target := "./content"
	if fs.NArg() > 0 {
		target = fs.Arg(0)
	}
	_ = force
	_ = target
	fmt.Fprintln(os.Stderr, "init: not yet implemented")
	return exitRuntime
}
