// Command ghk is an unofficial, read-only archiver for Geekhack threads.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/hightogether/geekhack-cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
