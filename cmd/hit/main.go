// Command hit is a highly available, drop-in replacement for a Gitaly server.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

// version is set at link time, see the Makefile.
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("hit", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print the version and exit")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *showVersion {
		_, _ = fmt.Fprintln(stdout, "hit", version)
		return 0
	}

	flags.Usage()
	return 2
}
