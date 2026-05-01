package cmd

import (
	"flag"
	"fmt"
	"os"
)

const (
	exitOK      = 0
	exitRuntime = 1
	exitConfig  = 2
	exitUsage   = 64
)

// Execute dispatches to the correct subcommand based on argv.
// Returns the process exit code.
func Execute(args []string) int {
	if len(args) > 0 && args[0] == "init" {
		return runInit(args[1:])
	}
	return runServe(args)
}

func runServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	var (
		creds      = fs.String("creds", "", "path to NATS user .creds file")
		server     = fs.String("server", "", "NATS server URL (else NATS_URL or context default)")
		context    = fs.String("context", "", "NATS context name (creds + URL together)")
		port       = fs.Int("port", 0, "TCP port; 0 = ephemeral (OS picks)")
		contentDir = fs.String("content-dir", "", "override content directory (default: ./content if present)")
		verbose    = fs.Bool("v", false, "verbose: slog at DEBUG (default INFO)")
	)
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	_ = creds
	_ = server
	_ = context
	_ = port
	_ = contentDir
	_ = verbose
	fmt.Fprintln(os.Stderr, "serve: not yet implemented")
	return exitRuntime
}
