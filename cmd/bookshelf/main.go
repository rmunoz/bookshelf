// Command bookshelf is a catalog of the books you own.
package main

import (
	"context"
	"os"

	"github.com/rmunoz/bookshelf/internal/cli"
)

func main() {
	if err := cli.Execute(context.Background()); err != nil {
		os.Exit(1)
	}
}
