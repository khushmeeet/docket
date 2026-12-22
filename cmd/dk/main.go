// Command dk works with Docket's projects, tasks and notes from a terminal. It is
// mainly for coding agents. It talks to a Docket server over HTTP.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/khushmeeet/docket/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], cli.Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv})
	stop()
	os.Exit(code)
}
