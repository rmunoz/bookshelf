// Command bookshelf is a catalog of the books you own.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/rmunoz/bookshelf/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := cli.Execute(ctx)
	stop()
	if err != nil {
		os.Exit(1)
	}
}
